// Copyright (c) 2025 Saviynt Inc.
// SPDX-License-Identifier: MPL-2.0

// Look up metadata of an existing Saviynt DataSet by name.
data "saviynt_dataset" "locations" {
  datasetname = "locations"
}

output "locations_type" {
  value = data.saviynt_dataset.locations.dataset_type
}

output "locations_columns" {
  value = data.saviynt_dataset.locations.attribute_config
}
