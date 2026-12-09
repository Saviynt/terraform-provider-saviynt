// Copyright (c) 2025 Saviynt Inc.
// SPDX-License-Identifier: MPL-2.0

// Package datasetutil groups the shared helpers used by the saviynt_dataset
// family of resources and data source (metadata, CSV values, JSON content,
// and single-row CRUD). Everything here is independent of the provider's
// typed models so it can be reused across resources and in tests.
package datasetutil

import (
	"context"
	"fmt"
	"net/http"
	"reflect"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// ListToStringSlice converts a types.List of StringType to a Go []string.
// Null/unknown lists return an empty slice. STRICT: if any element value is
// unknown, the underlying ElementsAs call will add a diagnostic. Use from
// apply-time paths only; plan-time code must call ListToStringSliceIfKnown.
func ListToStringSlice(ctx context.Context, l types.List) ([]string, diag.Diagnostics) {
	var out []string
	if l.IsNull() || l.IsUnknown() {
		return out, nil
	}
	diags := l.ElementsAs(ctx, &out, false)
	return out, diags
}

// ListToStringSliceIfKnown is the plan-time counterpart of ListToStringSlice.
// Returns (slice, allKnown=true, nil) only when every element is fully known.
// Returns (nil, false, nil) for null/unknown lists or any unknown element.
func ListToStringSliceIfKnown(ctx context.Context, l types.List) ([]string, bool, diag.Diagnostics) {
	if l.IsNull() || l.IsUnknown() {
		return nil, false, nil
	}
	for _, v := range l.Elements() {
		if v.IsUnknown() {
			return nil, false, nil
		}
	}
	out, diags := ListToStringSlice(ctx, l)
	if diags.HasError() {
		return nil, false, diags
	}
	return out, true, nil
}

// StringSliceToList builds a types.List(types.StringType) from a Go []string.
func StringSliceToList(ctx context.Context, items []string) types.List {
	l, _ := types.ListValueFrom(ctx, types.StringType, items)
	return l
}

// MapToStringMap converts a types.Map of StringType to a Go map[string]string.
// STRICT: if any element value is unknown, the underlying ElementsAs call
// will add a diagnostic that cannot be ignored. Use this from apply-time
// code paths (Create / Read / Update / Delete) where the plan has already
// resolved and unknowns indicate a real bug.
//
// Plan-time code paths (ValidateConfig, ModifyPlan) must use
// MapToStringMapIfKnown instead — a known top-level map may still contain
// unknown element values (e.g. when the resource is inside a for_each over
// a computed collection, or when a column value references another
// resource's computed attribute).
func MapToStringMap(ctx context.Context, m types.Map) (map[string]string, diag.Diagnostics) {
	out := make(map[string]string)
	if m.IsNull() || m.IsUnknown() {
		return out, nil
	}
	diags := m.ElementsAs(ctx, &out, false)
	return out, diags
}

// MapToStringMapIfKnown is the plan-time counterpart of MapToStringMap.
// Returns (map, allKnown=true, nil) only when every element is fully known.
// Returns (nil, false, nil) if the map itself is null/unknown OR any element
// value is unknown, so plan-time callers can early-return and rely on
// Terraform to re-run them once the values resolve.
func MapToStringMapIfKnown(ctx context.Context, m types.Map) (map[string]string, bool, diag.Diagnostics) {
	if m.IsNull() || m.IsUnknown() {
		return nil, false, nil
	}
	for _, v := range m.Elements() {
		if v.IsUnknown() {
			return nil, false, nil
		}
	}
	out, diags := MapToStringMap(ctx, m)
	if diags.HasError() {
		return nil, false, diags
	}
	return out, true, nil
}

// ToInterfaceMap widens a map[string]string to map[string]interface{}.
func ToInterfaceMap(m map[string]string) map[string]interface{} {
	out := make(map[string]interface{}, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// ToString stringifies a loosely-typed server column value for state storage.
// Numbers round-trip correctly because the backend emits strings or JSON-safe
// primitives; reflect-based fallback covers anything unexpected.
func ToString(v interface{}) string {
	if v == nil {
		return ""
	}
	switch t := v.(type) {
	case string:
		return t
	case bool:
		if t {
			return "true"
		}
		return "false"
	case float64:
		if t == float64(int64(t)) {
			return fmt.Sprintf("%d", int64(t))
		}
		return fmt.Sprintf("%v", t)
	}
	if reflect.ValueOf(v).Kind() == reflect.Ptr {
		return fmt.Sprintf("%v", reflect.ValueOf(v).Elem().Interface())
	}
	return fmt.Sprintf("%v", v)
}

// SplitAttributeConfig parses the comma-separated column list returned by
// getDataset, trimming whitespace around each entry and dropping empties.
func SplitAttributeConfig(s string) []string {
	raw := strings.Split(s, ",")
	out := make([]string, 0, len(raw))
	for _, p := range raw {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// AddAPIError appends a diagnostic that includes the HTTP status code (when
// available) and a short interpretation for common dataset-related statuses.
// bodyEmpty indicates whether we never received a decoded body.
func AddAPIError(diags *diag.Diagnostics, summary string, err error, httpResp *http.Response, bodyEmpty bool) {
	detail := ""
	if err != nil {
		detail = err.Error()
	}
	if httpResp != nil {
		hint := InterpretStatus(httpResp.StatusCode)
		if hint != "" {
			detail = fmt.Sprintf("%s (HTTP %d: %s)", detail, httpResp.StatusCode, hint)
		} else {
			detail = fmt.Sprintf("%s (HTTP %d)", detail, httpResp.StatusCode)
		}
	}
	if bodyEmpty && detail == "" {
		detail = "no response body received"
	}
	diags.AddError(summary, detail)
}

// InterpretStatus returns a one-line hint for common dataset API status codes,
// or "" if the code has no dataset-specific meaning.
func InterpretStatus(code int) string {
	switch code {
	case http.StatusBadRequest:
		return "backend rejected the request — check dataset_type vs attribute_config and vs the endpoint being called (CSV/Values are DB-only, JSON is ES-only)"
	case http.StatusNotFound:
		return "dataset does not exist"
	case http.StatusConflict:
		return "a dataset with this name already exists"
	case http.StatusPreconditionFailed:
		return "dataset already gone or in an incompatible state"
	case http.StatusRequestEntityTooLarge:
		return "uploaded file exceeds the backend size limit (10MB for ES JSON)"
	case http.StatusServiceUnavailable:
		return "Elasticsearch backend unavailable"
	}
	return ""
}

// DiagsString flattens a diag.Diagnostics into a single human-readable
// string so business methods returning `error` can embed framework
// conversion errors (which come back as diag.Diagnostics) into their error
// message.
func DiagsString(d diag.Diagnostics) string {
	if d == nil || !d.HasError() {
		return ""
	}
	parts := make([]string, 0, len(d.Errors()))
	for _, e := range d.Errors() {
		parts = append(parts, e.Summary()+": "+e.Detail())
	}
	return strings.Join(parts, "; ")
}

// HTTPStatusSuffix returns a " (HTTP <code>: <hint>)" suffix for appending
// to error messages when an HTTP response is available. Returns "" when
// httpResp is nil so callers can safely concatenate unconditionally.
func HTTPStatusSuffix(httpResp *http.Response) string {
	if httpResp == nil {
		return ""
	}
	hint := InterpretStatus(httpResp.StatusCode)
	if hint == "" {
		return fmt.Sprintf(" (HTTP %d)", httpResp.StatusCode)
	}
	return fmt.Sprintf(" (HTTP %d: %s)", httpResp.StatusCode, hint)
}

// MakeRowID builds a deterministic identifier `<dataset>/<k1>=<v1>;<k2>=<v2>`
// for a dataset row, with key columns sorted so it's stable regardless of
// map iteration order.
func MakeRowID(datasetname string, keys []string, cols map[string]string) string {
	sorted := append([]string(nil), keys...)
	sort.Strings(sorted)
	parts := make([]string, 0, len(sorted))
	for _, k := range sorted {
		parts = append(parts, fmt.Sprintf("%s=%s", k, cols[k]))
	}
	return datasetname + "/" + strings.Join(parts, ";")
}
