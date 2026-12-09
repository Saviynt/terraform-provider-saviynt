// Copyright (c) 2025 Saviynt Inc.
// SPDX-License-Identifier: MPL-2.0

// Manage individual rows of a DB dataset. Use key_columns to designate the
// unique identity of each row; non-key columns can be edited in place.
resource "saviynt_dataset_row_resource" "blr_office" {
  datasetname = saviynt_dataset_resource.locations.datasetname

  columns = {
    location_code = "BLR-001"
    city          = "Bangalore"
    country       = "India"
    region        = "APAC"
  }

  // location_code is the natural primary key for this dataset.
  key_columns = ["location_code"]
}

// A second row demonstrating a composite key — some datasets need multiple
// columns together to uniquely identify a row.
resource "saviynt_dataset_row_resource" "chn_office" {
  datasetname = saviynt_dataset_resource.locations.datasetname

  columns = {
    location_code = "CHN-001"
    city          = "Chennai"
    country       = "India"
    region        = "APAC"
  }

  key_columns = ["location_code", "country"]
}

// Bulk management via for_each — pairs nicely with a map variable sourced
// from a separate config file or data source.
variable "offices" {
  type = map(object({
    city    = string
    country = string
    region  = string
  }))
  default = {
    "SFO-001" = { city = "San Francisco", country = "USA", region = "AMER" }
    "LON-001" = { city = "London", country = "UK", region = "EMEA" }
  }
}

resource "saviynt_dataset_row_resource" "offices" {
  for_each    = var.offices
  datasetname = saviynt_dataset_resource.locations.datasetname

  columns = {
    location_code = each.key
    city          = each.value.city
    country       = each.value.country
    region        = each.value.region
  }

  key_columns = ["location_code"]
}
