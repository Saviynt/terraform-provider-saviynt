// Copyright (c) 2025 Saviynt Inc.
// SPDX-License-Identifier: MPL-2.0

// DB-type dataset: declares an ordered column schema.
resource "saviynt_dataset_resource" "locations" {
  datasetname      = "locations"
  dataset_type     = "DB"
  attribute_config = ["location_code", "city", "country", "region"]
  displayname      = "Office Locations"
  description      = "Reference data for office locations used in ABAC rules."
  dataset_owner    = "admin"
}

// ES-type dataset: JSON-backed, no attribute_config.
resource "saviynt_dataset_resource" "dynamic_grants" {
  datasetname   = "dynamic_grants"
  dataset_type  = "ES"
  displayname   = "Dynamic Grants"
  description   = "Elasticsearch-backed dataset for dynamic access grants."
  dataset_owner = "grants_team"
}
