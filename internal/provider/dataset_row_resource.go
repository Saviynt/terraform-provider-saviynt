// Copyright (c) 2025 Saviynt Inc.
// SPDX-License-Identifier: MPL-2.0

// saviynt_dataset_row_resource manages a single row in a DB-type Saviynt
// DataSet via the addRemoveDatasetValues and updateDatasetValues endpoints.
//
// Row identity: because the backend does not return a server-assigned
// dataset_valueskey on add, callers must declare a key_columns subset that
// uniquely identifies the row within the dataset. All CRUD operations use
// those columns for lookup/filter.
//
//   - Create → addRemoveDatasetValues(addValues=[columns])
//   - Read   → getDatasetValues(filterCriteria=key subset); expects 1 row
//   - Update → updateDatasetValues(filter=key subset, updateattributes=changed)
//     → if a key column changed, the resource is replaced instead
//   - Delete → addRemoveDatasetValues(removeValues=[key subset])
package provider

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"terraform-provider-Saviynt/internal/client"
	"terraform-provider-Saviynt/util"
	"terraform-provider-Saviynt/util/datasetutil"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	openapi "github.com/saviynt/saviynt-api-go-client/dataset"
)

var _ resource.Resource = &DatasetRowResource{}
var _ resource.ResourceWithImportState = &DatasetRowResource{}
var _ resource.ResourceWithValidateConfig = &DatasetRowResource{}
var _ resource.ResourceWithModifyPlan = &DatasetRowResource{}

type DatasetRowResource struct {
	client         client.SaviyntClientInterface
	token          string
	provider       client.SaviyntProviderInterface
	datasetFactory client.DatasetFactoryInterface
}

func NewDatasetRowResource() resource.Resource {
	return &DatasetRowResource{datasetFactory: &client.DefaultDatasetFactory{}}
}

func NewDatasetRowResourceWithFactory(factory client.DatasetFactoryInterface) resource.Resource {
	return &DatasetRowResource{datasetFactory: factory}
}

type DatasetRowResourceModel struct {
	ID          types.String `tfsdk:"id"`
	Datasetname types.String `tfsdk:"datasetname"`
	Columns     types.Map    `tfsdk:"columns"`
	KeyColumns  types.List   `tfsdk:"key_columns"`
}

func (r *DatasetRowResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_dataset_row_resource"
}

func (r *DatasetRowResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: util.DatasetRowDescription,
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Terraform identifier for the row, formed as `<datasetname>/<key1>=<val1>;<key2>=<val2>`.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"datasetname": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Name of the existing DB dataset. Immutable.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"columns": schema.MapAttribute{
				Required:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "Full map of column name → value for this row. Must include every column defined in the dataset's `attribute_config`. Non-key columns can be changed in place; key columns trigger row replacement.",
			},
			"key_columns": schema.ListAttribute{
				Required:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "Ordered list of column names that uniquely identify this row within the dataset. Used to find and update the row after create; the dataset must not contain more than one row matching these values. Changing this list, or the value of any listed column, forces row replacement.",
				PlanModifiers:       []planmodifier.List{listplanmodifier.RequiresReplace()},
			},
		},
	}
}

func (r *DatasetRowResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var cfg DatasetRowResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// Plan-time variants: if the map/list itself or any element is still
	// unknown (e.g. because this resource is inside a for_each over a
	// computed collection, or a column value references another resource's
	// computed attribute), skip validation and let Terraform re-run once
	// the values resolve.
	cols, colsKnown, diags := datasetutil.MapToStringMapIfKnown(ctx, cfg.Columns)
	resp.Diagnostics.Append(diags...)
	keys, keysKnown, diags := datasetutil.ListToStringSliceIfKnown(ctx, cfg.KeyColumns)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() || !colsKnown || !keysKnown {
		return
	}
	if len(keys) == 0 {
		resp.Diagnostics.AddAttributeError(path.Root("key_columns"), "key_columns must not be empty", "At least one column must be designated as part of the row identity.")
		return
	}
	for _, k := range keys {
		if _, ok := cols[k]; !ok {
			resp.Diagnostics.AddAttributeError(
				path.Root("key_columns"),
				"key column missing from columns",
				fmt.Sprintf("key_columns entry %q is not present in the columns map.", k),
			)
		}
	}
}

// ModifyPlan triggers a resource replacement when any key column's value
// changes. We cannot use RequiresReplace on the columns map because only a
// subset (the key columns) is identity-bearing.
func (r *DatasetRowResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	var state, plan DatasetRowResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// Plan-time: skip replacement detection if any element in the plan is
	// still unknown. A later run with concrete values will re-evaluate.
	// State is already resolved so use the strict variant for it.
	planCols, planKnown, diags := datasetutil.MapToStringMapIfKnown(ctx, plan.Columns)
	resp.Diagnostics.Append(diags...)
	keys, keysKnown, diags := datasetutil.ListToStringSliceIfKnown(ctx, plan.KeyColumns)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() || !planKnown || !keysKnown {
		return
	}
	stateCols, diags := datasetutil.MapToStringMap(ctx, state.Columns)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	for _, k := range keys {
		if stateCols[k] != planCols[k] {
			resp.RequiresReplace = append(resp.RequiresReplace, path.Root("columns"))
			return
		}
	}
}

func (r *DatasetRowResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	prov, ok := req.ProviderData.(*SaviyntProvider)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Provider Data", "Expected *SaviyntProvider")
		return
	}
	r.client = &client.SaviyntClientWrapper{Client: prov.client}
	r.token = prov.accessToken
	r.provider = &client.SaviyntProviderWrapper{Provider: prov}
}

// ImportState accepts `<datasetname>/<key1>=<val1>;<key2>=<val2>;...` and
// seeds datasetname plus columns (key values only). The subsequent Read fills
// in the remaining non-key columns. key_columns is inferred from the import ID.
func (r *DatasetRowResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	slash := strings.Index(req.ID, "/")
	if slash <= 0 || slash == len(req.ID)-1 {
		resp.Diagnostics.AddError("Invalid import ID", "Expected `<datasetname>/<key1>=<val1>;<key2>=<val2>;...`")
		return
	}
	datasetname := req.ID[:slash]
	rest := req.ID[slash+1:]
	keys := make([]string, 0)
	cols := make(map[string]string)
	for _, pair := range strings.Split(rest, ";") {
		if pair == "" {
			continue
		}
		eq := strings.Index(pair, "=")
		if eq <= 0 {
			resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("malformed key=value fragment %q", pair))
			return
		}
		k := pair[:eq]
		v := pair[eq+1:]
		keys = append(keys, k)
		cols[k] = v
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("datasetname"), datasetname)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("key_columns"), keys)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("columns"), cols)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
}

// SetClient / SetToken / SetProvider / SetDatasetFactory are unit-test hooks.
func (r *DatasetRowResource) SetClient(c client.SaviyntClientInterface)     { r.client = c }
func (r *DatasetRowResource) SetToken(t string)                             { r.token = t }
func (r *DatasetRowResource) SetProvider(p client.SaviyntProviderInterface) { r.provider = p }
func (r *DatasetRowResource) SetDatasetFactory(f client.DatasetFactoryInterface) {
	r.datasetFactory = f
}

func (r *DatasetRowResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan DatasetRowResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if _, err := r.InvokeCreateRow(ctx, &plan); err != nil {
		resp.Diagnostics.AddError("Failed to add dataset row", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// InvokeCreateRow adds the row via addRemoveDatasetValues and populates
// plan.ID. Exposed for unit tests. Follows the (apiResp, error) convention.
func (r *DatasetRowResource) InvokeCreateRow(ctx context.Context, plan *DatasetRowResourceModel) (*openapi.AddRemoveDatasetValuesResponse, error) {
	cols, d := datasetutil.MapToStringMap(ctx, plan.Columns)
	if d.HasError() {
		return nil, fmt.Errorf("invalid columns: %s", datasetutil.DiagsString(d))
	}

	addReq := openapi.AddRemoveDatasetValuesRequest{
		Datasetname: plan.Datasetname.ValueString(),
		AddValues:   []map[string]interface{}{datasetutil.ToInterfaceMap(cols)},
	}
	var apiResp *openapi.AddRemoveDatasetValuesResponse
	var httpResp *http.Response
	err := r.provider.AuthenticatedAPICallWithRetry(ctx, "dataset_row_create", func(token string) error {
		ops := r.datasetFactory.CreateDatasetOperations(r.client.APIBaseURL(), token)
		var apiErr error
		apiResp, httpResp, apiErr = ops.AddRemoveDatasetValues(ctx, addReq)
		return apiErr
	})
	if err != nil {
		return nil, fmt.Errorf("API call failed: %w%s", err, datasetutil.HTTPStatusSuffix(httpResp))
	}
	if apiResp != nil && apiResp.ErrorCode != nil && *apiResp.ErrorCode != "0" {
		msg := ""
		if apiResp.Msg != nil {
			msg = *apiResp.Msg
		}
		return nil, fmt.Errorf("addRemoveDatasetValues returned business error: errorCode=%s msg=%s", *apiResp.ErrorCode, msg)
	}
	if apiResp == nil || apiResp.RowsAdded == nil || *apiResp.RowsAdded != 1 {
		added := int64(-1)
		if apiResp != nil && apiResp.RowsAdded != nil {
			added = *apiResp.RowsAdded
		}
		return nil, fmt.Errorf("unexpected rowsAdded from add: expected 1, got %d — check that `columns` includes every attribute_config column with a non-empty value", added)
	}

	keys, _ := datasetutil.ListToStringSlice(ctx, plan.KeyColumns)
	plan.ID = types.StringValue(datasetutil.MakeRowID(plan.Datasetname.ValueString(), keys, cols))
	return apiResp, nil
}

func (r *DatasetRowResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state DatasetRowResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	removed, _, err := r.InvokeReadRow(ctx, &state)
	if err != nil {
		resp.Diagnostics.AddError("Failed to read dataset row", err.Error())
		return
	}
	if removed {
		resp.State.RemoveResource(ctx)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// InvokeReadRow queries the row via getDatasetValues using the key_columns
// filter and mutates state to reflect the server's current values. Returns
// removed=true when the server has no match (or returned 404) and the row
// should be dropped from Terraform state. Ambiguous matches surface as an
// error. Follows an extended (removed, apiResp, error) convention — the
// extra bool is required to distinguish "not found" (drop from state) from
// "found, no changes" cleanly.
func (r *DatasetRowResource) InvokeReadRow(ctx context.Context, state *DatasetRowResourceModel) (bool, *openapi.GetDatasetValuesResponse, error) {
	stateCols, d := datasetutil.MapToStringMap(ctx, state.Columns)
	if d.HasError() {
		return false, nil, fmt.Errorf("invalid columns in state: %s", datasetutil.DiagsString(d))
	}
	keys, d := datasetutil.ListToStringSlice(ctx, state.KeyColumns)
	if d.HasError() {
		return false, nil, fmt.Errorf("invalid key_columns in state: %s", datasetutil.DiagsString(d))
	}

	filter := make(map[string]interface{}, len(keys))
	for _, k := range keys {
		filter[k] = stateCols[k]
	}
	var apiResp *openapi.GetDatasetValuesResponse
	var httpResp *http.Response
	err := r.provider.AuthenticatedAPICallWithRetry(ctx, "dataset_row_read", func(token string) error {
		ops := r.datasetFactory.CreateDatasetOperations(r.client.APIBaseURL(), token)
		var apiErr error
		apiResp, httpResp, apiErr = ops.GetDatasetValues(ctx, openapi.GetDatasetValuesRequest{
			Datasetname:    state.Datasetname.ValueString(),
			FilterCriteria: filter,
		})
		return apiErr
	})
	if httpResp != nil && httpResp.StatusCode == http.StatusNotFound {
		return true, nil, nil
	}
	if err != nil {
		return false, nil, fmt.Errorf("API call failed: %w%s", err, datasetutil.HTTPStatusSuffix(httpResp))
	}
	if apiResp == nil || len(apiResp.DatasetValues) == 0 {
		tflog.Debug(ctx, "Dataset row not found via key columns, removing from state", map[string]interface{}{"datasetname": state.Datasetname.ValueString(), "filter": filter})
		return true, apiResp, nil
	}
	if len(apiResp.DatasetValues) > 1 {
		return false, apiResp, fmt.Errorf("ambiguous row match: key_columns matched %d rows in dataset %s. Add more columns to key_columns so the row is uniquely identified", len(apiResp.DatasetValues), state.Datasetname.ValueString())
	}
	// Refresh columns from the server, keeping only columns the user originally declared.
	server := apiResp.DatasetValues[0]
	for k := range stateCols {
		if v, ok := server[k]; ok {
			stateCols[k] = datasetutil.ToString(v)
		}
	}
	updated, d := types.MapValueFrom(ctx, types.StringType, stateCols)
	if d.HasError() {
		return false, apiResp, fmt.Errorf("failed to convert refreshed columns to Terraform map: %s", datasetutil.DiagsString(d))
	}
	state.Columns = updated
	state.ID = types.StringValue(datasetutil.MakeRowID(state.Datasetname.ValueString(), keys, stateCols))
	return false, apiResp, nil
}

func (r *DatasetRowResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state DatasetRowResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	planCols, diags := datasetutil.MapToStringMap(ctx, plan.Columns)
	resp.Diagnostics.Append(diags...)
	stateCols, diags := datasetutil.MapToStringMap(ctx, state.Columns)
	resp.Diagnostics.Append(diags...)
	keys, diags := datasetutil.ListToStringSlice(ctx, plan.KeyColumns)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Build the diff of non-key columns. Key column changes should have
	// been caught by ModifyPlan and triggered replacement.
	keySet := make(map[string]struct{}, len(keys))
	for _, k := range keys {
		keySet[k] = struct{}{}
	}
	changed := make(map[string]interface{})
	for k, v := range planCols {
		if _, isKey := keySet[k]; isKey {
			continue
		}
		if stateCols[k] != v {
			changed[k] = v
		}
	}
	if len(changed) == 0 {
		// Nothing of substance changed — just refresh the id.
		plan.ID = types.StringValue(datasetutil.MakeRowID(plan.Datasetname.ValueString(), keys, planCols))
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
		return
	}

	filter := make(map[string]interface{}, len(keys))
	for _, k := range keys {
		filter[k] = planCols[k]
	}
	updReq := openapi.UpdateDatasetValuesRequest{
		Datasetname:      plan.Datasetname.ValueString(),
		Filter:           filter,
		UpdateAttributes: changed,
	}
	var apiResp *openapi.UpdateDatasetValuesResponse
	var httpResp *http.Response
	err := r.provider.AuthenticatedAPICallWithRetry(ctx, "dataset_row_update", func(token string) error {
		ops := r.datasetFactory.CreateDatasetOperations(r.client.APIBaseURL(), token)
		var apiErr error
		apiResp, httpResp, apiErr = ops.UpdateDatasetValues(ctx, updReq)
		return apiErr
	})
	if err != nil {
		datasetutil.AddAPIError(&resp.Diagnostics, "Failed to update dataset row", err, httpResp, apiResp == nil)
		return
	}
	if apiResp != nil && apiResp.ErrorCode != nil && *apiResp.ErrorCode != "0" {
		msg := ""
		if apiResp.Msg != nil {
			msg = *apiResp.Msg
		}
		resp.Diagnostics.AddError("updateDatasetValues returned business error", fmt.Sprintf("errorCode=%s msg=%s", *apiResp.ErrorCode, msg))
		return
	}

	plan.ID = types.StringValue(datasetutil.MakeRowID(plan.Datasetname.ValueString(), keys, planCols))
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *DatasetRowResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state DatasetRowResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	cols, diags := datasetutil.MapToStringMap(ctx, state.Columns)
	resp.Diagnostics.Append(diags...)
	keys, diags := datasetutil.ListToStringSlice(ctx, state.KeyColumns)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	filter := make(map[string]interface{}, len(keys))
	for _, k := range keys {
		filter[k] = cols[k]
	}
	delReq := openapi.AddRemoveDatasetValuesRequest{
		Datasetname:  state.Datasetname.ValueString(),
		RemoveValues: []map[string]interface{}{filter},
	}
	var apiResp *openapi.AddRemoveDatasetValuesResponse
	var httpResp *http.Response
	err := r.provider.AuthenticatedAPICallWithRetry(ctx, "dataset_row_delete", func(token string) error {
		ops := r.datasetFactory.CreateDatasetOperations(r.client.APIBaseURL(), token)
		var apiErr error
		apiResp, httpResp, apiErr = ops.AddRemoveDatasetValues(ctx, delReq)
		return apiErr
	})
	if err != nil {
		datasetutil.AddAPIError(&resp.Diagnostics, "Failed to remove dataset row", err, httpResp, apiResp == nil)
		return
	}
	if apiResp != nil && apiResp.ErrorCode != nil && *apiResp.ErrorCode != "0" {
		msg := ""
		if apiResp.Msg != nil {
			msg = *apiResp.Msg
		}
		resp.Diagnostics.AddError("addRemoveDatasetValues returned business error on delete", fmt.Sprintf("errorCode=%s msg=%s", *apiResp.ErrorCode, msg))
		return
	}
	// A rowsRemoved of 0 means the row was already absent — treat as success.
	if apiResp != nil && apiResp.RowsRemoved != nil && *apiResp.RowsRemoved > 1 {
		resp.Diagnostics.AddWarning(
			"Delete removed more rows than expected",
			fmt.Sprintf("Expected 1 row to be removed, server removed %d. Review key_columns uniqueness.", *apiResp.RowsRemoved),
		)
	}
}
