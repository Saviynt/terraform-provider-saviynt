// Copyright (c) 2025 Saviynt Inc.
// SPDX-License-Identifier: MPL-2.0

// saviynt_dataset_values_update_resource is a thin wrapper over the
// `updateDatasetValues` endpoint. It is an *action-style* resource: Create
// invokes the API once, Read/Delete are no-ops, and any change to the
// configuration forces a replacement (= another invocation). Use the
// `triggers` map to force re-execution when the config itself has not
// changed.
//
// This resource intentionally mirrors the backend's bulk-update semantics:
//   - filter omitted             → updates every row in the dataset
//   - filter = {col: val, ...}   → updates every row matching the filter
//   - update_attributes          → the columns to set on matching rows
//
// Unlike saviynt_dataset_row_resource, this resource does NOT track
// individual rows. It represents the act of calling the update API, not an
// object that lives on the server. Destroy is a no-op (the previous update
// cannot be "undone" declaratively — write a compensating update_attributes
// if you need to revert).
package provider

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"sort"
	"terraform-provider-Saviynt/internal/client"
	"terraform-provider-Saviynt/util"
	"terraform-provider-Saviynt/util/datasetutil"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	openapi "github.com/saviynt/saviynt-api-go-client/dataset"
)

var _ resource.Resource = &DatasetValuesUpdateResource{}

type DatasetValuesUpdateResource struct {
	client         client.SaviyntClientInterface
	token          string
	provider       client.SaviyntProviderInterface
	datasetFactory client.DatasetFactoryInterface
}

func NewDatasetValuesUpdateResource() resource.Resource {
	return &DatasetValuesUpdateResource{datasetFactory: &client.DefaultDatasetFactory{}}
}

func NewDatasetValuesUpdateResourceWithFactory(factory client.DatasetFactoryInterface) resource.Resource {
	return &DatasetValuesUpdateResource{datasetFactory: factory}
}

type DatasetValuesUpdateResourceModel struct {
	ID               types.String `tfsdk:"id"`
	Datasetname      types.String `tfsdk:"datasetname"`
	Filter           types.Map    `tfsdk:"filter"`
	UpdateAttributes types.Map    `tfsdk:"update_attributes"`
	Triggers         types.Map    `tfsdk:"triggers"`
}

func (r *DatasetValuesUpdateResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_dataset_values_update_resource"
}

func (r *DatasetValuesUpdateResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	// Every config attribute forces replacement: this is an action, not
	// managed state, so any mutation re-runs the API call rather than
	// trying to reconcile a non-existent "updated row" object.
	forceReplaceString := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	forceReplaceMap := []planmodifier.Map{mapplanmodifier.RequiresReplace()}

	resp.Schema = schema.Schema{
		MarkdownDescription: util.DatasetValuesUpdateDescription,
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Deterministic identifier for this update invocation (sha256 of datasetname + filter + update_attributes + triggers).",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"datasetname": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Name of the DB dataset whose rows this invocation updates.",
				PlanModifiers:       forceReplaceString,
			},
			"filter": schema.MapAttribute{
				Optional:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "Optional flat map of column → value passed as top-level filter fields to `updateDatasetValues`. If omitted, **every row** in the dataset is updated. If set, only rows matching all filter attributes are updated.",
				PlanModifiers:       forceReplaceMap,
			},
			"update_attributes": schema.MapAttribute{
				Required:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "Map of column → new value sent as the `updateattributes` block to the API. Every matching row has these columns set.",
				PlanModifiers:       forceReplaceMap,
			},
			"triggers": schema.MapAttribute{
				Optional:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "Arbitrary map whose value changes force the resource to be replaced, re-invoking the update. Standard escape hatch for when you need to re-run without changing datasetname / filter / update_attributes — e.g. after an out-of-band data change.",
				PlanModifiers:       forceReplaceMap,
			},
		},
	}
}

func (r *DatasetValuesUpdateResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *DatasetValuesUpdateResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan DatasetValuesUpdateResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	filter, diags := datasetutil.MapToStringMap(ctx, plan.Filter)
	resp.Diagnostics.Append(diags...)
	updates, diags := datasetutil.MapToStringMap(ctx, plan.UpdateAttributes)
	resp.Diagnostics.Append(diags...)
	triggers, diags := datasetutil.MapToStringMap(ctx, plan.Triggers)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	if len(updates) == 0 {
		resp.Diagnostics.AddAttributeError(
			path.Root("update_attributes"),
			"update_attributes must not be empty",
			"At least one column → value entry is required.",
		)
		return
	}

	apiReq := openapi.UpdateDatasetValuesRequest{
		Datasetname:      plan.Datasetname.ValueString(),
		Filter:           datasetutil.ToInterfaceMap(filter),
		UpdateAttributes: datasetutil.ToInterfaceMap(updates),
	}
	var apiResp *openapi.UpdateDatasetValuesResponse
	var httpResp *http.Response
	err := r.provider.AuthenticatedAPICallWithRetry(ctx, "dataset_values_update", func(token string) error {
		ops := r.datasetFactory.CreateDatasetOperations(r.client.APIBaseURL(), token)
		var apiErr error
		apiResp, httpResp, apiErr = ops.UpdateDatasetValues(ctx, apiReq)
		return apiErr
	})
	if err != nil {
		datasetutil.AddAPIError(&resp.Diagnostics, "Failed to call updateDatasetValues", err, httpResp, apiResp == nil)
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

	plan.ID = types.StringValue(invocationID(plan.Datasetname.ValueString(), filter, updates, triggers))
	tflog.Debug(ctx, "updateDatasetValues invoked", map[string]interface{}{
		"datasetname": plan.Datasetname.ValueString(),
		"filter":      filter,
		"updates":     updates,
	})
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Read is a no-op: this resource represents an invocation, not a server-side
// object. There is nothing to refresh.
func (r *DatasetValuesUpdateResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state DatasetValuesUpdateResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Update is never called because every configurable attribute has
// RequiresReplace; the framework still requires the method to exist.
func (r *DatasetValuesUpdateResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.Diagnostics.AddError(
		"Unreachable Update called",
		"saviynt_dataset_values_update_resource marks every attribute RequiresReplace, so Update should never be invoked. Please file a bug.",
	)
}

// Delete is a no-op with a warning: the previous update cannot be undone
// declaratively. Users who need to revert must apply a compensating update.
func (r *DatasetValuesUpdateResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	resp.Diagnostics.AddWarning(
		"Destroy only removes the resource from state",
		"saviynt_dataset_values_update_resource represents a one-shot API call. "+
			"Destroying it does NOT revert the row updates on the server; it only removes the entry from Terraform state. "+
			"To revert, apply a new saviynt_dataset_values_update_resource with compensating update_attributes.",
	)
}

// invocationID produces a stable sha256 hex digest from the inputs so the ID
// is reproducible across refresh/import and changes whenever any input does.
func invocationID(datasetname string, filter, updates, triggers map[string]string) string {
	h := sha256.New()
	h.Write([]byte("datasetname=" + datasetname + "\n"))
	for _, section := range []struct {
		name string
		m    map[string]string
	}{{"filter", filter}, {"updates", updates}, {"triggers", triggers}} {
		keys := make([]string, 0, len(section.m))
		for k := range section.m {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		h.Write([]byte(section.name + ":\n"))
		for _, k := range keys {
			h.Write([]byte(k + "=" + section.m[k] + "\n"))
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}
