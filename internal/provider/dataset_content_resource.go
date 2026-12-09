// Copyright (c) 2025 Saviynt Inc.
// SPDX-License-Identifier: MPL-2.0

// saviynt_dataset_content_resource is the merged replacement for the split
// saviynt_dataset_values_resource (CSV) and saviynt_dataset_json_resource
// (ES JSON) resources. It accepts a single `source` path and routes to the
// correct backend endpoint based on the file's format:
//
//   - CSV  → POST /uploadDatasetCSV + hash via getDatasetValues canonical rows
//   - JSON → POST /uploadDatasetJSON + hash via getDatasetJSON canonical doc
//
// Format detection order (first match wins):
//  1. Explicit `format` attribute, if set ("csv" or "json")
//  2. File extension on `source`: .csv/.tsv → CSV, .json/.jsonl → JSON
//  3. Otherwise plan-time error asking the user to set `format` explicitly.
//
// Drift detection works the same as the legacy resources — the plan-time
// hash of the local file is compared with the post-apply/read server-side
// canonical hash of the same logical content; an update re-uploads whenever
// they diverge.
package provider

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"terraform-provider-Saviynt/internal/client"
	"terraform-provider-Saviynt/util"
	"terraform-provider-Saviynt/util/datasetutil"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	openapi "github.com/saviynt/saviynt-api-go-client/dataset"
)

const (
	contentFormatCSV  = "csv"
	contentFormatJSON = "json"
)

var _ resource.Resource = &DatasetContentResource{}
var _ resource.ResourceWithImportState = &DatasetContentResource{}
var _ resource.ResourceWithValidateConfig = &DatasetContentResource{}

type DatasetContentResource struct {
	client         client.SaviyntClientInterface
	token          string
	provider       client.SaviyntProviderInterface
	datasetFactory client.DatasetFactoryInterface
}

func NewDatasetContentResource() resource.Resource {
	return &DatasetContentResource{datasetFactory: &client.DefaultDatasetFactory{}}
}

func NewDatasetContentResourceWithFactory(factory client.DatasetFactoryInterface) resource.Resource {
	return &DatasetContentResource{datasetFactory: factory}
}

type DatasetContentResourceModel struct {
	ID          types.String `tfsdk:"id"`
	Datasetname types.String `tfsdk:"datasetname"`
	Source      types.String `tfsdk:"source"`
	Format      types.String `tfsdk:"format"`
	Replace     types.Bool   `tfsdk:"replace"`
	SourceHash  types.String `tfsdk:"source_hash"`
}

func (r *DatasetContentResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_dataset_content_resource"
}

func (r *DatasetContentResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: util.DatasetContentDescription,
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Terraform identifier (equal to `datasetname`).",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"datasetname": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Name of the existing dataset whose content this resource manages. Immutable.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"source": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Path to the content file on disk. Format is auto-detected from the extension (`.csv`/`.tsv` → CSV, `.json`/`.jsonl` → JSON); if the extension isn't recognized, the provider sniffs the file's first non-whitespace byte (`[`/`{` → JSON, otherwise CSV). Set `format` explicitly only for the edge case where both detection paths would guess wrong.",
			},
			"format": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Explicit content format. One of `csv` or `json`. When omitted, the provider auto-detects the format (extension first, then content sniff of the first non-whitespace byte) and records the result in state (`Computed`). Set this attribute only to override auto-detection in the rare case it would guess wrong.",
				Validators:          []validator.String{stringvalidator.OneOf(contentFormatCSV, contentFormatJSON)},
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"replace": schema.BoolAttribute{
				Optional:            true,
				MarkdownDescription: "CSV-only. Forwarded to `uploadDatasetCSV` as the `replace` form field: `true` replaces all rows, `false` appends. **Omit to defer to the backend's own default (currently `false` / append in the Saviynt backend).** Omitting or setting `false` means file edits will append to existing server rows rather than replacing them — rows can accumulate on the server across successive applies. Set `true` explicitly if you want overwrite-on-every-upload semantics. Must not be set when format is `json` (the JSON upload always replaces server-side).",
			},
			"source_hash": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Canonical sha256 of the LOCAL source file, computed identically at plan time and after apply. The server is never queried for content on refresh, so this attribute does NOT reflect server-side drift — out-of-band changes to rows made via the UI or another API caller are invisible to Terraform. File edits DO drive re-uploads: when the local file's hash differs from the state value, the resource plans an Update.",
				PlanModifiers:       []planmodifier.String{datasetContentHashModifier{}},
			},
		},
	}
}

// ValidateConfig rejects nonsensical attribute combinations (e.g. `replace`
// alongside JSON format) and surfaces format-detection failures at plan time.
func (r *DatasetContentResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var cfg DatasetContentResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if cfg.Source.IsNull() || cfg.Source.IsUnknown() {
		return
	}
	format, err := detectContentFormat(cfg.Source.ValueString(), cfg.Format)
	if err != nil {
		resp.Diagnostics.AddAttributeError(
			path.Root("format"),
			"Cannot determine content format",
			err.Error(),
		)
		return
	}
	if format == contentFormatJSON && !cfg.Replace.IsNull() && !cfg.Replace.IsUnknown() {
		resp.Diagnostics.AddAttributeError(
			path.Root("replace"),
			"`replace` not applicable to JSON uploads",
			"The `uploadDatasetJSON` endpoint always replaces existing content; the `replace` attribute is only valid when `format` is `csv`. Omit it or change `format`/`source`.",
		)
	}
}

func (r *DatasetContentResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *DatasetContentResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("datasetname"), req, resp)
}

func (r *DatasetContentResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan DatasetContentResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.uploadAndRefresh(ctx, &plan, &resp.Diagnostics, "dataset_content_create")
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = plan.Datasetname
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Read is intentionally a no-op. Drift detection is driven entirely by the
// local source file's hash (computed by the plan modifier at plan time) —
// the server is never queried for its current content. See the file-header
// comment for the full rationale. Keeping Read empty preserves whatever
// `source_hash` state was last written and lets the plan modifier decide
// whether a re-upload is needed on the next apply.
func (r *DatasetContentResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
}

func (r *DatasetContentResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan DatasetContentResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.uploadAndRefresh(ctx, &plan, &resp.Diagnostics, "dataset_content_update")
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = plan.Datasetname
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *DatasetContentResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state DatasetContentResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	format, err := detectContentFormat(state.Source.ValueString(), state.Format)
	if err != nil {
		resp.Diagnostics.AddError("Cannot determine content format for destroy", err.Error())
		return
	}

	// Build an empty-payload temp file matching the format, then upload it to
	// clear the dataset's content.
	tmp, err := os.CreateTemp("", "saviynt-dataset-empty-*")
	if err != nil {
		resp.Diagnostics.AddError("Failed to create temp file for destroy", err.Error())
		return
	}
	defer os.Remove(tmp.Name())

	switch format {
	case contentFormatCSV:
		header, hErr := readCSVHeader(state.Source.ValueString())
		if hErr != nil {
			// Fall back to parent dataset's attribute_config if the local CSV
			// is no longer readable.
			header, hErr = r.fetchAttributeConfigHeader(ctx, state.Datasetname.ValueString())
			if hErr != nil {
				tmp.Close()
				resp.Diagnostics.AddError("Failed to build empty CSV for destroy", hErr.Error())
				return
			}
		}
		if _, wErr := tmp.WriteString(header + "\n"); wErr != nil {
			tmp.Close()
			resp.Diagnostics.AddError("Failed to write temp CSV", wErr.Error())
			return
		}
	case contentFormatJSON:
		// Backend rejects an empty root array `[]` with HTTP 400. The
		// closest "effectively empty" payload it will accept is `[{}]` — a
		// single-element array containing an empty object. This replaces
		// whatever content the dataset had with a one-element placeholder.
		// Downstream consumers iterating over the array will see one empty
		// object instead of zero records.
		if _, wErr := tmp.WriteString("[{}]"); wErr != nil {
			tmp.Close()
			resp.Diagnostics.AddError("Failed to write temp JSON", wErr.Error())
			return
		}
	}

	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		tmp.Close()
		resp.Diagnostics.AddError("Failed to rewind temp file", err.Error())
		return
	}

	var httpResp *http.Response
	err = r.provider.AuthenticatedAPICallWithRetry(ctx, "dataset_content_delete", func(token string) error {
		ops := r.datasetFactory.CreateDatasetOperations(r.client.APIBaseURL(), token)
		var apiErr error
		switch format {
		case contentFormatCSV:
			forceReplace := true
			_, httpResp, apiErr = ops.UploadDatasetCSV(ctx, state.Datasetname.ValueString(), tmp, &forceReplace)
		case contentFormatJSON:
			_, httpResp, apiErr = ops.UploadDatasetJSON(ctx, state.Datasetname.ValueString(), tmp)
		}
		return apiErr
	})
	tmp.Close()
	if err != nil {
		datasetutil.AddAPIError(&resp.Diagnostics, "Failed to clear dataset content on destroy", err, httpResp, false)
	}
}

// uploadAndRefresh opens plan.Source, POSTs it via the format-appropriate
// upload endpoint, then calls the matching fetchServerHash to populate the
// canonical server hash in plan.SourceHash.
func (r *DatasetContentResource) uploadAndRefresh(ctx context.Context, plan *DatasetContentResourceModel, diags *diag.Diagnostics, op string) {
	format, err := detectContentFormat(plan.Source.ValueString(), plan.Format)
	if err != nil {
		diags.AddError("Cannot determine content format", err.Error())
		return
	}
	// Populate the computed `format` field in state so a subsequent plan can
	// read it without re-detecting.
	plan.Format = types.StringValue(format)

	file, err := os.Open(plan.Source.ValueString())
	if err != nil {
		diags.AddError("Failed to open source", err.Error())
		return
	}
	defer file.Close()

	var httpResp *http.Response
	err = r.provider.AuthenticatedAPICallWithRetry(ctx, op, func(token string) error {
		ops := r.datasetFactory.CreateDatasetOperations(r.client.APIBaseURL(), token)
		var apiErr error
		switch format {
		case contentFormatCSV:
			var replace *bool
			if !plan.Replace.IsNull() && !plan.Replace.IsUnknown() {
				b := plan.Replace.ValueBool()
				replace = &b
			}
			_, httpResp, apiErr = ops.UploadDatasetCSV(ctx, plan.Datasetname.ValueString(), file, replace)
		case contentFormatJSON:
			_, httpResp, apiErr = ops.UploadDatasetJSON(ctx, plan.Datasetname.ValueString(), file)
		}
		return apiErr
	})
	if err != nil {
		datasetutil.AddAPIError(diags, "Failed to upload content", err, httpResp, false)
		return
	}

	// Compute the hash from the LOCAL source (same bytes/canonicalization as
	// the plan modifier used). This keeps plan and apply hashes consistent
	// regardless of whether the backend ends up appending vs replacing —
	// Terraform's "produced inconsistent result" check only compares plan to
	// apply, both of which now derive from the same local input.
	hash, hErr := hashLocalSource(plan.Source.ValueString(), format)
	if hErr != nil {
		diags.AddError("Failed to hash local source after upload", hErr.Error())
		return
	}
	plan.SourceHash = types.StringValue(hash)
	tflog.Debug(ctx, "Dataset content uploaded", map[string]interface{}{
		"datasetname": plan.Datasetname.ValueString(),
		"format":      format,
		"local_hash":  hash,
	})
}

// hashLocalSource routes to the format-appropriate canonicalization of the
// local file. Shared by the plan modifier and uploadAndRefresh so plan-time
// and apply-time hashes always match.
func hashLocalSource(path, format string) (string, error) {
	switch format {
	case contentFormatCSV:
		rows, err := csvToRows(path)
		if err != nil {
			return "", err
		}
		return canonicalRowsHash(rows)
	case contentFormatJSON:
		raw, err := os.ReadFile(path)
		if err != nil {
			return "", err
		}
		return canonicalJSONHash(raw)
	}
	return "", fmt.Errorf("unsupported format %q", format)
}

// fetchAttributeConfigHeader re-fetches the parent dataset's attribute_config
// (comma-separated column list) via getDataset so we can rebuild a
// headers-only CSV at destroy time if the user's local source file is gone.
func (r *DatasetContentResource) fetchAttributeConfigHeader(ctx context.Context, datasetname string) (string, error) {
	var apiResp *openapi.GetDatasetResponse
	err := r.provider.AuthenticatedAPICallWithRetry(ctx, "dataset_content_header", func(token string) error {
		ops := r.datasetFactory.CreateDatasetOperations(r.client.APIBaseURL(), token)
		var apiErr error
		apiResp, _, apiErr = ops.GetDataset(ctx, openapi.GetDatasetRequest{Datasetname: datasetname})
		return apiErr
	})
	if err != nil {
		return "", err
	}
	if apiResp == nil || apiResp.Dataset == nil || apiResp.Dataset.AttributeConfig == nil {
		return "", fmt.Errorf("server returned no attribute_config for dataset %s", datasetname)
	}
	return *apiResp.Dataset.AttributeConfig, nil
}

// detectContentFormat determines whether a file should be uploaded as CSV or
// JSON. Detection order (first match wins):
//
//  1. Explicit `format` attribute, if the user set it.
//  2. File extension on `source`: .csv/.tsv → CSV, .json/.jsonl → JSON.
//  3. Content sniff: skip leading whitespace in the file, if the first
//     non-whitespace byte is `[` or `{` → JSON, otherwise → CSV.
//
// Step 3 means users rarely need the `format` attribute — only to disambiguate
// genuinely odd cases (e.g. a CSV whose first non-whitespace char is `{`).
func detectContentFormat(source string, explicit types.String) (string, error) {
	if !explicit.IsNull() && !explicit.IsUnknown() {
		f := strings.ToLower(strings.TrimSpace(explicit.ValueString()))
		if f == contentFormatCSV || f == contentFormatJSON {
			return f, nil
		}
		return "", fmt.Errorf("unsupported format %q: must be %q or %q", f, contentFormatCSV, contentFormatJSON)
	}
	ext := strings.ToLower(filepath.Ext(source))
	switch ext {
	case ".csv", ".tsv":
		return contentFormatCSV, nil
	case ".json", ".jsonl":
		return contentFormatJSON, nil
	}
	if f := sniffContentFormat(source); f != "" {
		return f, nil
	}
	return "", fmt.Errorf("cannot detect format from source %q (extension %q is not recognized and content sniff was inconclusive — file may be empty or unreadable) — set the `format` attribute to %q or %q", source, ext, contentFormatCSV, contentFormatJSON)
}

// sniffContentFormat reads the first chunk of the file, skips leading
// whitespace, and classifies based on the first real byte: `[` or `{` → JSON,
// anything else → CSV. Returns "" when the file is empty, unreadable, or
// consists solely of whitespace.
func sniffContentFormat(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	buf := make([]byte, 1024)
	n, _ := f.Read(buf)
	// Skip a UTF-8 BOM if present so it doesn't fool the sniff.
	start := 0
	if n >= 3 && buf[0] == 0xEF && buf[1] == 0xBB && buf[2] == 0xBF {
		start = 3
	}
	for i := start; i < n; i++ {
		switch buf[i] {
		case ' ', '\t', '\n', '\r':
			continue
		case '[', '{':
			return contentFormatJSON
		default:
			return contentFormatCSV
		}
	}
	return ""
}

// datasetContentHashModifier is the plan-time hash modifier. Mirrors the
// stat-first-then-parse pattern of its per-format predecessors: missing file
// falls back silently (templated path), existing-but-malformed file fails
// loudly with a plan-time error.
type datasetContentHashModifier struct{}

func (m datasetContentHashModifier) Description(_ context.Context) string {
	return "Sets the planned source_hash to the canonical sha256 of the local content file, routed to CSV or JSON canonicalization based on the detected format."
}
func (m datasetContentHashModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}
func (m datasetContentHashModifier) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	var cfg DatasetContentResourceModel
	if diag := req.Config.Get(ctx, &cfg); diag.HasError() {
		return
	}
	if cfg.Source.IsNull() || cfg.Source.IsUnknown() {
		return
	}
	src := cfg.Source.ValueString()
	if _, statErr := os.Stat(src); statErr != nil {
		return
	}
	format, err := detectContentFormat(src, cfg.Format)
	if err != nil {
		// ValidateConfig already emits a clear error for this case; stay
		// silent here to avoid duplicate diagnostics.
		return
	}
	switch format {
	case contentFormatCSV:
		rows, err := csvToRows(src)
		if err != nil {
			resp.Diagnostics.AddAttributeError(
				path.Root("source"),
				"Invalid CSV source file",
				fmt.Sprintf("The file at %q could not be parsed as CSV: %s.", src, err.Error()),
			)
			return
		}
		hash, err := canonicalRowsHash(rows)
		if err != nil {
			resp.Diagnostics.AddAttributeError(path.Root("source"), "Failed to canonicalize CSV source", err.Error())
			return
		}
		resp.PlanValue = types.StringValue(hash)
	case contentFormatJSON:
		raw, err := os.ReadFile(src)
		if err != nil {
			resp.Diagnostics.AddAttributeError(path.Root("source"), "Failed to read JSON source file", err.Error())
			return
		}
		hash, err := canonicalJSONHash(raw)
		if err != nil {
			resp.Diagnostics.AddAttributeError(
				path.Root("source"),
				"Invalid JSON source file",
				fmt.Sprintf("The file at %q could not be parsed as JSON: %s.", src, err.Error()),
			)
			return
		}
		resp.PlanValue = types.StringValue(hash)
	}
}
