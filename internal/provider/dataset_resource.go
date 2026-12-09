// Copyright (c) 2025 Saviynt Inc.
// SPDX-License-Identifier: MPL-2.0

// saviynt_dataset_resource manages the metadata of a Saviynt DataSet (DB or
// Elasticsearch type). Row content is handled by the sibling resources
// saviynt_dataset_values_resource (DB CSV) and saviynt_dataset_json_resource
// (ES JSON). Immutable fields (datasetname, dataset_type, attribute_config)
// trigger resource replacement when changed.
package provider

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"terraform-provider-Saviynt/internal/client"
	"terraform-provider-Saviynt/util"
	"terraform-provider-Saviynt/util/datasetutil"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	openapi "github.com/saviynt/saviynt-api-go-client/dataset"
)

var _ resource.Resource = &DatasetResource{}
var _ resource.ResourceWithImportState = &DatasetResource{}
var _ resource.ResourceWithValidateConfig = &DatasetResource{}

type DatasetResource struct {
	client         client.SaviyntClientInterface
	token          string
	provider       client.SaviyntProviderInterface
	datasetFactory client.DatasetFactoryInterface
}

func NewDatasetResource() resource.Resource {
	return &DatasetResource{datasetFactory: &client.DefaultDatasetFactory{}}
}

func NewDatasetResourceWithFactory(factory client.DatasetFactoryInterface) resource.Resource {
	return &DatasetResource{datasetFactory: factory}
}

type DatasetResourceModel struct {
	ID              types.String `tfsdk:"id"`
	Datasetname     types.String `tfsdk:"datasetname"`
	DatasetType     types.String `tfsdk:"dataset_type"`
	AttributeConfig types.List   `tfsdk:"attribute_config"`
	Displayname     types.String `tfsdk:"displayname"`
	Description     types.String `tfsdk:"description"`
	DatasetOwner    types.String `tfsdk:"dataset_owner"`
	Datasetkey      types.Int64  `tfsdk:"datasetkey"`
}

// fromAPI copies the server-returned DatasetMetadata into the receiver.
// attribute_config comes back as a comma-separated string and is split;
// empty string (ES datasets) becomes an empty list.
func (m *DatasetResourceModel) fromAPI(ctx context.Context, md *openapi.DatasetMetadata) diag.Diagnostics {
	var diags diag.Diagnostics
	if md == nil {
		return diags
	}
	if md.Datasetname != nil {
		m.Datasetname = types.StringValue(*md.Datasetname)
		m.ID = types.StringValue(*md.Datasetname)
	}
	if md.Displayname != nil {
		m.Displayname = types.StringValue(*md.Displayname)
	}
	if md.Description != nil {
		m.Description = types.StringValue(*md.Description)
	} else {
		m.Description = types.StringNull()
	}
	if md.Datasetowner != nil {
		m.DatasetOwner = types.StringValue(*md.Datasetowner)
	} else {
		m.DatasetOwner = types.StringNull()
	}
	if md.Datasettype != nil {
		m.DatasetType = types.StringValue(*md.Datasettype)
	}
	if md.Datasetkey != nil {
		m.Datasetkey = types.Int64Value(*md.Datasetkey)
	}
	if md.AttributeConfig != nil && strings.TrimSpace(*md.AttributeConfig) != "" {
		m.AttributeConfig = datasetutil.StringSliceToList(ctx, datasetutil.SplitAttributeConfig(*md.AttributeConfig))
	} else {
		m.AttributeConfig = datasetutil.StringSliceToList(ctx, []string{})
	}
	return diags
}

func (r *DatasetResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_dataset_resource"
}

func (r *DatasetResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: util.DatasetDescription,
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Terraform identifier for the dataset (equal to `datasetname`).",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"datasetname": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Unique name of the dataset. Immutable — changing this forces resource replacement.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"dataset_type": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Dataset backend type: `DB` (default) or `ES` (Elasticsearch JSON-backed). Immutable.",
				Default:             stringdefault.StaticString(openapi.DatasetTypeDB),
				Validators:          []validator.String{stringvalidator.OneOf(openapi.DatasetTypeDB, openapi.DatasetTypeES)},
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"attribute_config": schema.ListAttribute{
				ElementType:         types.StringType,
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Ordered list of column names for DB datasets. Must be omitted for ES datasets. Immutable — changing the list (including order) forces resource replacement.",
				PlanModifiers:       []planmodifier.List{listplanmodifier.RequiresReplace(), listplanmodifier.UseStateForUnknown()},
			},
			"displayname": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Human-readable name shown in the Saviynt UI.",
			},
			"description": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Free-form description of the dataset.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"dataset_owner": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Saviynt username of the dataset owner.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"datasetkey": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "Numeric primary key of the dataset, assigned by Saviynt on create.",
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
		},
	}
}

// ValidateConfig enforces the DB-vs-ES mutual exclusion rule for
// attribute_config, which the backend rejects with HTTP 400 if violated.
func (r *DatasetResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var cfg DatasetResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	dsType := openapi.DatasetTypeDB
	if !cfg.DatasetType.IsNull() && !cfg.DatasetType.IsUnknown() {
		dsType = cfg.DatasetType.ValueString()
	}
	hasAttrs := !cfg.AttributeConfig.IsNull() && !cfg.AttributeConfig.IsUnknown() && len(cfg.AttributeConfig.Elements()) > 0
	switch dsType {
	case openapi.DatasetTypeDB:
		if !hasAttrs {
			resp.Diagnostics.AddAttributeError(
				path.Root("attribute_config"),
				"attribute_config required for DB datasets",
				"DB-type datasets must declare at least one column in attribute_config.",
			)
		}
	case openapi.DatasetTypeES:
		if hasAttrs {
			resp.Diagnostics.AddAttributeError(
				path.Root("attribute_config"),
				"attribute_config not allowed for ES datasets",
				"ES-type datasets are JSON-backed and must not declare attribute_config; omit the attribute.",
			)
		}
	}
}

func (r *DatasetResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *DatasetResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("datasetname"), req, resp)
}

// SetClient / SetToken / SetProvider / SetDatasetFactory are unit-test hooks
// that let tests inject mocks without going through the framework's
// Configure path. They are not used by production provider code.
func (r *DatasetResource) SetClient(c client.SaviyntClientInterface)          { r.client = c }
func (r *DatasetResource) SetToken(t string)                                  { r.token = t }
func (r *DatasetResource) SetProvider(p client.SaviyntProviderInterface)      { r.provider = p }
func (r *DatasetResource) SetDatasetFactory(f client.DatasetFactoryInterface) { r.datasetFactory = f }

func (r *DatasetResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan DatasetResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if _, err := r.InvokeCreateDataset(ctx, &plan); err != nil {
		resp.Diagnostics.AddError("Failed to create dataset", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// InvokeCreateDataset is the business logic of Create, exposed for unit
// tests. It issues the backend call via the provider's retry wrapper and
// mutates `plan` with the computed fields (ID, datasetkey, dataset_type,
// and the normalized attribute_config / description / dataset_owner nulls).
// Returns the raw API response alongside a Go error following the project's
// (apiResp, error) convention — see entitlement_type_resource.go.
func (r *DatasetResource) InvokeCreateDataset(ctx context.Context, plan *DatasetResourceModel) (*openapi.CreateDatasetResponse, error) {
	// Idempotency guard: if a dataset with this name already exists on the
	// server (e.g. a prior apply succeeded on the backend but failed to save
	// Terraform state), surface an actionable "use terraform import" message
	// instead of letting the backend return a bare 409 on createDataset.
	// Mirrors the pattern used by saviynt_entitlement_type_resource.
	{
		var existingResp *openapi.GetDatasetResponse
		var existingHTTP *http.Response
		idemErr := r.provider.AuthenticatedAPICallWithRetry(ctx, "dataset_create_idempotency", func(token string) error {
			ops := r.datasetFactory.CreateDatasetOperations(r.client.APIBaseURL(), token)
			var apiErr error
			existingResp, existingHTTP, apiErr = ops.GetDataset(ctx, openapi.GetDatasetRequest{Datasetname: plan.Datasetname.ValueString()})
			return apiErr
		})
		switch {
		case existingHTTP != nil && (existingHTTP.StatusCode == http.StatusNotFound || existingHTTP.StatusCode == http.StatusPreconditionFailed):
			// Saviynt's getDataset returns 412 "Dataset not found" for a
			// missing dataset (not 404). Both mean "safe to create".
			// Expected — dataset does not exist yet, safe to create.
		case existingResp != nil && existingResp.Dataset != nil:
			dsName := plan.Datasetname.ValueString()
			return nil, fmt.Errorf("dataset %q already exists on the server — run `terraform import saviynt_dataset_resource.<your_resource_name> %s` to adopt it into state, or delete it from the Saviynt UI before re-applying", dsName, dsName)
		case idemErr != nil:
			return nil, fmt.Errorf("failed to check whether dataset %q already exists: %w%s", plan.Datasetname.ValueString(), idemErr, datasetutil.HTTPStatusSuffix(existingHTTP))
		}
	}

	createReq := openapi.CreateDatasetRequest{
		Datasetname: plan.Datasetname.ValueString(),
		Displayname: plan.Displayname.ValueString(),
	}
	if !plan.Description.IsNull() && !plan.Description.IsUnknown() {
		v := plan.Description.ValueString()
		createReq.Description = &v
	}
	if !plan.DatasetOwner.IsNull() && !plan.DatasetOwner.IsUnknown() {
		v := plan.DatasetOwner.ValueString()
		createReq.Datasetowner = &v
	}
	dsType := openapi.DatasetTypeDB
	if !plan.DatasetType.IsNull() && !plan.DatasetType.IsUnknown() {
		dsType = plan.DatasetType.ValueString()
	}
	createReq.Datasettype = &dsType
	if dsType == openapi.DatasetTypeDB {
		attrs, d := datasetutil.ListToStringSlice(ctx, plan.AttributeConfig)
		if d.HasError() {
			return nil, fmt.Errorf("invalid attribute_config: %s", datasetutil.DiagsString(d))
		}
		joined := strings.Join(attrs, ",")
		createReq.AttributeConfig = &joined
	}

	var apiResp *openapi.CreateDatasetResponse
	var httpResp *http.Response
	err := r.provider.AuthenticatedAPICallWithRetry(ctx, "dataset_create", func(token string) error {
		ops := r.datasetFactory.CreateDatasetOperations(r.client.APIBaseURL(), token)
		var apiErr error
		apiResp, httpResp, apiErr = ops.CreateDataset(ctx, createReq)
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
		return nil, fmt.Errorf("createDataset returned business error: errorCode=%s msg=%s", *apiResp.ErrorCode, msg)
	}

	plan.ID = plan.Datasetname
	if apiResp != nil && apiResp.Datasetkey != nil {
		plan.Datasetkey = types.Int64Value(*apiResp.Datasetkey)
	}
	if apiResp != nil && apiResp.Datasettype != nil {
		plan.DatasetType = types.StringValue(*apiResp.Datasettype)
	} else {
		plan.DatasetType = types.StringValue(dsType)
	}
	// AttributeConfig is required-or-forbidden by type; ensure Computed is populated.
	if plan.AttributeConfig.IsUnknown() {
		if dsType == openapi.DatasetTypeES {
			empty, _ := types.ListValueFrom(ctx, types.StringType, []string{})
			plan.AttributeConfig = empty
		}
	}
	if plan.Description.IsUnknown() {
		plan.Description = types.StringNull()
	}
	if plan.DatasetOwner.IsUnknown() {
		plan.DatasetOwner = types.StringNull()
	}
	tflog.Debug(ctx, "Dataset created", map[string]interface{}{"datasetname": plan.Datasetname.ValueString(), "datasetkey": plan.Datasetkey.ValueInt64()})
	return apiResp, nil
}

func (r *DatasetResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state DatasetResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	getReq := openapi.GetDatasetRequest{Datasetname: state.Datasetname.ValueString()}
	var apiResp *openapi.GetDatasetResponse
	var httpResp *http.Response
	err := r.provider.AuthenticatedAPICallWithRetry(ctx, "dataset_read", func(token string) error {
		ops := r.datasetFactory.CreateDatasetOperations(r.client.APIBaseURL(), token)
		var apiErr error
		apiResp, httpResp, apiErr = ops.GetDataset(ctx, getReq)
		return apiErr
	})
	// Saviynt's getDataset returns 412 "Dataset not found" (rather than 404)
	// when the dataset is missing. Treat both the same — the resource is gone
	// and should be dropped from Terraform state.
	if httpResp != nil && (httpResp.StatusCode == http.StatusNotFound || httpResp.StatusCode == http.StatusPreconditionFailed) {
		tflog.Debug(ctx, "Dataset not found on server, removing from state", map[string]interface{}{
			"datasetname": state.Datasetname.ValueString(),
			"http_status": httpResp.StatusCode,
		})
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		datasetutil.AddAPIError(&resp.Diagnostics, "Failed to read dataset", err, httpResp, apiResp == nil)
		return
	}
	if apiResp == nil || apiResp.Dataset == nil {
		resp.Diagnostics.AddError("Empty response from getDataset", "Server returned 2xx but no dataset body")
		return
	}
	resp.Diagnostics.Append(state.fromAPI(ctx, apiResp.Dataset)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *DatasetResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state DatasetResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	updReq := openapi.UpdateDatasetRequest{Datasetname: plan.Datasetname.ValueString()}
	if !plan.Displayname.IsNull() && !plan.Displayname.IsUnknown() {
		v := plan.Displayname.ValueString()
		updReq.Displayname = &v
	}
	if !plan.Description.IsNull() && !plan.Description.IsUnknown() {
		v := plan.Description.ValueString()
		updReq.Description = &v
	}
	if !plan.DatasetOwner.IsNull() && !plan.DatasetOwner.IsUnknown() {
		v := plan.DatasetOwner.ValueString()
		updReq.Datasetowner = &v
	}

	var apiResp *openapi.UpdateDatasetResponse
	var httpResp *http.Response
	err := r.provider.AuthenticatedAPICallWithRetry(ctx, "dataset_update", func(token string) error {
		ops := r.datasetFactory.CreateDatasetOperations(r.client.APIBaseURL(), token)
		var apiErr error
		apiResp, httpResp, apiErr = ops.UpdateDataset(ctx, updReq)
		return apiErr
	})
	if err != nil {
		datasetutil.AddAPIError(&resp.Diagnostics, "Failed to update dataset", err, httpResp, apiResp == nil)
		return
	}
	if apiResp != nil && apiResp.ErrorCode != nil && *apiResp.ErrorCode != "0" {
		msg := ""
		if apiResp.Msg != nil {
			msg = *apiResp.Msg
		}
		resp.Diagnostics.AddError("updateDataset returned business error", fmt.Sprintf("errorCode=%s msg=%s", *apiResp.ErrorCode, msg))
		return
	}

	// Re-read to pick up any server-side normalization and keep state coherent.
	getReq := openapi.GetDatasetRequest{Datasetname: plan.Datasetname.ValueString()}
	var getResp *openapi.GetDatasetResponse
	err = r.provider.AuthenticatedAPICallWithRetry(ctx, "dataset_update_read", func(token string) error {
		ops := r.datasetFactory.CreateDatasetOperations(r.client.APIBaseURL(), token)
		var apiErr error
		getResp, _, apiErr = ops.GetDataset(ctx, getReq)
		return apiErr
	})
	if err == nil && getResp != nil && getResp.Dataset != nil {
		resp.Diagnostics.Append(plan.fromAPI(ctx, getResp.Dataset)...)
	}
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = plan.Datasetname
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *DatasetResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state DatasetResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if _, err := r.InvokeDeleteDataset(ctx, &state); err != nil {
		resp.Diagnostics.AddError("Failed to delete dataset", err.Error())
	}
}

// InvokeDeleteDataset is the business logic of Delete, exposed for unit tests.
// Treats 412/"Dataset not found" as idempotent success (returns nil error).
func (r *DatasetResource) InvokeDeleteDataset(ctx context.Context, state *DatasetResourceModel) (*openapi.DeleteDatasetResponse, error) {
	delReq := openapi.DeleteDatasetRequest{Datasetname: state.Datasetname.ValueString()}
	var apiResp *openapi.DeleteDatasetResponse
	var httpResp *http.Response
	err := r.provider.AuthenticatedAPICallWithRetry(ctx, "dataset_delete", func(token string) error {
		ops := r.datasetFactory.CreateDatasetOperations(r.client.APIBaseURL(), token)
		var apiErr error
		apiResp, httpResp, apiErr = ops.DeleteDataset(ctx, delReq)
		return apiErr
	})
	// Idempotent delete: treat 412/"Dataset not found" (both the HTTP code and
	// the in-body business error) as success so repeat destroys are safe.
	if httpResp != nil && httpResp.StatusCode == http.StatusPreconditionFailed {
		tflog.Debug(ctx, "Dataset already gone (412), treating delete as success")
		return apiResp, nil
	}
	if apiResp != nil && apiResp.Msg != nil && strings.Contains(strings.ToLower(*apiResp.Msg), "not found") {
		tflog.Debug(ctx, "Dataset reported not found by server, treating delete as success")
		return apiResp, nil
	}
	if err != nil {
		return nil, fmt.Errorf("API call failed: %w%s", err, datasetutil.HTTPStatusSuffix(httpResp))
	}
	if apiResp != nil && apiResp.ErrorCode != nil && *apiResp.ErrorCode != "0" {
		msg := ""
		if apiResp.Msg != nil {
			msg = *apiResp.Msg
		}
		return nil, fmt.Errorf("deleteDataset returned business error: errorCode=%s msg=%s", *apiResp.ErrorCode, msg)
	}
	return apiResp, nil
}
