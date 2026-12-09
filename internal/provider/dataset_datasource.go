// Copyright (c) 2025 Saviynt Inc.
// SPDX-License-Identifier: MPL-2.0

// saviynt_dataset data source reads the metadata of an existing Saviynt
// DataSet by name. Row content is not returned — use the backend
// getDatasetValues / getDatasetJSON endpoints for that.
package provider

import (
	"context"
	"net/http"
	"terraform-provider-Saviynt/internal/client"
	"terraform-provider-Saviynt/util"
	"terraform-provider-Saviynt/util/datasetutil"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	openapi "github.com/saviynt/saviynt-api-go-client/dataset"
)

type datasetDataSource struct {
	client         client.SaviyntClientInterface
	token          string
	provider       client.SaviyntProviderInterface
	datasetFactory client.DatasetFactoryInterface
}

var _ datasource.DataSource = &datasetDataSource{}
var _ datasource.DataSourceWithConfigure = &datasetDataSource{}

func NewDatasetDataSource() datasource.DataSource {
	return &datasetDataSource{datasetFactory: &client.DefaultDatasetFactory{}}
}

func NewDatasetDataSourceWithFactory(factory client.DatasetFactoryInterface) datasource.DataSource {
	return &datasetDataSource{datasetFactory: factory}
}

type DatasetDataSourceModel struct {
	Datasetname     types.String `tfsdk:"datasetname"`
	DatasetType     types.String `tfsdk:"dataset_type"`
	AttributeConfig types.List   `tfsdk:"attribute_config"`
	Displayname     types.String `tfsdk:"displayname"`
	Description     types.String `tfsdk:"description"`
	DatasetOwner    types.String `tfsdk:"dataset_owner"`
	Datasetkey      types.Int64  `tfsdk:"datasetkey"`
}

func (d *datasetDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_dataset"
}

func (d *datasetDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: util.DatasetDataSourceDescription,
		Attributes: map[string]schema.Attribute{
			"datasetname": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Name of the dataset to look up.",
			},
			"dataset_type": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Backend type reported by the server: `DB` or `ES`.",
			},
			"attribute_config": schema.ListAttribute{
				ElementType:         types.StringType,
				Computed:            true,
				MarkdownDescription: "Ordered list of column names (empty for ES datasets).",
			},
			"displayname": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Human-readable display name.",
			},
			"description": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Free-form description.",
			},
			"dataset_owner": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Owner username.",
			},
			"datasetkey": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "Numeric primary key assigned by Saviynt.",
			},
		},
	}
}

func (d *datasetDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	prov, ok := req.ProviderData.(*SaviyntProvider)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Provider Data", "Expected *SaviyntProvider")
		return
	}
	d.client = &client.SaviyntClientWrapper{Client: prov.client}
	d.token = prov.accessToken
	d.provider = &client.SaviyntProviderWrapper{Provider: prov}
}

func (d *datasetDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg DatasetDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var apiResp *openapi.GetDatasetResponse
	var httpResp *http.Response
	err := d.provider.AuthenticatedAPICallWithRetry(ctx, "dataset_datasource_read", func(token string) error {
		ops := d.datasetFactory.CreateDatasetOperations(d.client.APIBaseURL(), token)
		var apiErr error
		apiResp, httpResp, apiErr = ops.GetDataset(ctx, openapi.GetDatasetRequest{Datasetname: cfg.Datasetname.ValueString()})
		return apiErr
	})
	if httpResp != nil && httpResp.StatusCode == http.StatusNotFound {
		resp.Diagnostics.AddError("Dataset not found", "No dataset named "+cfg.Datasetname.ValueString()+" exists.")
		return
	}
	if httpResp != nil && (httpResp.StatusCode == http.StatusForbidden || httpResp.StatusCode == http.StatusUnauthorized) {
		resp.Diagnostics.AddError(
			"Permission denied calling getDataset ("+httpResp.Status+")",
			"The authenticating user cannot call POST /ECM/api/v5/getDataset, which this data source requires. "+
				"Ask your Saviynt admin to grant the SAV role that enables dataset-read access. "+
				"Dataset: \""+cfg.Datasetname.ValueString()+"\".",
		)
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

	// Reuse the resource mapper by transcribing into a resource model and
	// copying across the fields the data source exposes.
	rm := &DatasetResourceModel{}
	resp.Diagnostics.Append(rm.fromAPI(ctx, apiResp.Dataset)...)
	if resp.Diagnostics.HasError() {
		return
	}
	cfg.Datasetname = rm.Datasetname
	cfg.DatasetType = rm.DatasetType
	cfg.AttributeConfig = rm.AttributeConfig
	cfg.Displayname = rm.Displayname
	cfg.Description = rm.Description
	cfg.DatasetOwner = rm.DatasetOwner
	cfg.Datasetkey = rm.Datasetkey

	tflog.Debug(ctx, "Dataset datasource read", map[string]interface{}{"datasetname": cfg.Datasetname.ValueString()})
	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}
