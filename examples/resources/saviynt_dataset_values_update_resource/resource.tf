// Copyright (c) 2025 Saviynt Inc.
// SPDX-License-Identifier: MPL-2.0

// Action-style resource that calls updateDatasetValues once on apply. Use
// this for bulk mutations that are awkward to express as individual
// saviynt_dataset_row_resource blocks. Destroy only removes the resource
// from state — it does NOT revert the row updates.

// Example 1: narrow update — set city="Bengaluru" on every row where
// location_code="BLR-001".
resource "saviynt_dataset_values_update_resource" "rename_blr" {
  datasetname = saviynt_dataset_resource.locations.datasetname

  filter = {
    location_code = "BLR-001"
  }

  update_attributes = {
    city = "Bengaluru"
  }
}

// Example 2: mass update — set region="APAC" on every row of the dataset
// (filter omitted). Use with caution.
resource "saviynt_dataset_values_update_resource" "default_region" {
  datasetname = saviynt_dataset_resource.locations.datasetname

  update_attributes = {
    region = "APAC"
  }
}

// Example 3: force a re-run via triggers. The config is otherwise static;
// changing the timestamp (or any triggers value) replaces the resource and
// re-invokes the API.
resource "saviynt_dataset_values_update_resource" "periodic_refresh" {
  datasetname = saviynt_dataset_resource.locations.datasetname

  filter = {
    country = "India"
  }

  update_attributes = {
    region = "APAC"
  }

  triggers = {
    # Bump this value (or pass a timestamp) to re-run the update.
    version = "2026-12-08"
  }
}
