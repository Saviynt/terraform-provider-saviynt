// Copyright (c) 2025 Saviynt Inc.
// SPDX-License-Identifier: MPL-2.0

// Single resource for both CSV (DB datasets) and JSON (ES datasets) content
// uploads. Format is auto-detected: first from the file extension, then by
// sniffing the first non-whitespace byte (`[` or `{` → JSON, otherwise CSV).
// Users rarely need to set `format` explicitly.

// CSV upload onto a DB-type dataset. `replace = true` ensures every upload
// overwrites existing rows — the recommended default for a resource that
// owns the dataset's content. Omitting `replace` sends no field to the
// backend, which currently defaults to append and will accumulate rows
// across successive applies.
resource "saviynt_dataset_content_resource" "locations" {
  datasetname = saviynt_dataset_resource.locations_parent.datasetname
  source      = "data/locations.csv"
  replace     = true
}

// JSON upload onto an ES-type dataset. `replace` is not applicable here
// (uploadDatasetJSON always replaces server-side) and would error if set.
resource "saviynt_dataset_content_resource" "grants" {
  datasetname = saviynt_dataset_resource.grants_parent.datasetname
  source      = "data/grants.json"
}

// File with a non-standard extension — no `format` needed; the content
// sniff classifies it correctly from the first non-whitespace byte.
resource "saviynt_dataset_content_resource" "weird_name" {
  datasetname = saviynt_dataset_resource.other_parent.datasetname
  source      = "data/export.dat"
  replace     = true
}
