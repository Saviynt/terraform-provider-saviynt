// Copyright (c) Saviynt Inc.
// SPDX-License-Identifier: MPL-2.0

/*
Saviynt DataSet Management API

Request and response models for the Saviynt DataSet endpoints. Field names
match the backend JSON payloads produced by Restfulv5Controller.groovy in
ecmv4 (see createDataset, getDataset, updateDataset, deleteDataset,
uploadDatasetCSV, uploadDatasetJSON, getDatasetValues, getDatasetJSON).

API version: 1.0.0
*/

package dataset

import (
	"encoding/json"
	"strings"
)

// DatasetType enumerates the supported dataset backends.
const (
	DatasetTypeDB = "DB"
	DatasetTypeES = "ES"
)

// FlexibleString is a string that unmarshals from either a JSON string
// literal ("0") or a numeric literal (0). The Saviynt backend is
// inconsistent: some endpoints return errorCode as "0" (string), others as
// 0 (number). Response models use this type for the errorCode field so
// callers can compare uniformly against string constants like "0".
type FlexibleString string

// UnmarshalJSON accepts both `"foo"` and `123` forms, storing the inner
// characters verbatim as a Go string.
func (f *FlexibleString) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if s == "" || s == "null" {
		return nil
	}
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		*f = FlexibleString(s[1 : len(s)-1])
		return nil
	}
	*f = FlexibleString(s)
	return nil
}

// CreateDatasetRequest is the JSON payload for POST /createDataset.
// attributeConfig is a comma-separated string of column names for DB
// datasets, and must be empty (or omitted) for ES datasets.
type CreateDatasetRequest struct {
	Datasetname     string  `json:"datasetname"`
	Displayname     string  `json:"displayname"`
	Description     *string `json:"description,omitempty"`
	Datasettype     *string `json:"datasettype,omitempty"`
	AttributeConfig *string `json:"attributeConfig,omitempty"`
	Datasetowner    *string `json:"datasetowner,omitempty"`
}

// CreateDatasetResponse is returned by POST /createDataset.
type CreateDatasetResponse struct {
	ErrorCode   *FlexibleString `json:"errorCode,omitempty"`
	Msg         *string         `json:"msg,omitempty"`
	Datasetkey  *int64          `json:"datasetkey,omitempty"`
	Datasettype *string         `json:"datasettype,omitempty"`
}

// GetDatasetRequest is the JSON payload for GET/POST /getDataset.
type GetDatasetRequest struct {
	Datasetname string `json:"datasetname"`
}

// DatasetMetadata is the per-dataset block returned by getDataset.
type DatasetMetadata struct {
	Datasetkey      *int64  `json:"datasetkey,omitempty"`
	Datasetname     *string `json:"datasetname,omitempty"`
	Displayname     *string `json:"displayname,omitempty"`
	Description     *string `json:"description,omitempty"`
	Datasetowner    *string `json:"datasetowner,omitempty"`
	Datasettype     *string `json:"datasettype,omitempty"`
	AttributeConfig *string `json:"attributeConfig,omitempty"`
}

// GetDatasetResponse is returned by GET/POST /getDataset. 404 is translated
// into an error at the transport layer; callers see this body only for 2xx.
type GetDatasetResponse struct {
	ErrorCode *FlexibleString  `json:"errorCode,omitempty"`
	Msg       *string          `json:"msg,omitempty"`
	Dataset   *DatasetMetadata `json:"dataset,omitempty"`
}

// UpdateDatasetRequest is the JSON payload for POST /updateDataset. Only
// displayname, description and datasetowner can be mutated; the backend
// rejects any attempt to change datasettype or attributeConfig with 400.
type UpdateDatasetRequest struct {
	Datasetname  string  `json:"datasetname"`
	Displayname  *string `json:"displayname,omitempty"`
	Description  *string `json:"description,omitempty"`
	Datasetowner *string `json:"datasetowner,omitempty"`
}

// UpdateDatasetResponse is returned by POST /updateDataset.
type UpdateDatasetResponse struct {
	ErrorCode   *FlexibleString `json:"errorCode,omitempty"`
	Msg         *string         `json:"msg,omitempty"`
	Datasettype *string         `json:"datasettype,omitempty"`
}

// DeleteDatasetRequest is the JSON payload for POST /deleteDataset.
type DeleteDatasetRequest struct {
	Datasetname string `json:"datasetname"`
}

// DeleteDatasetResponse is returned by POST /deleteDataset. The backend
// returns errorCode=1 with msg "Dataset not found" (HTTP 412) when the
// dataset does not exist; callers should treat that as success for idempotent
// delete semantics.
type DeleteDatasetResponse struct {
	ErrorCode *FlexibleString `json:"errorCode,omitempty"`
	Msg       *string         `json:"msg,omitempty"`
}

// UploadDatasetCSVResponse is returned by POST /uploadDatasetCSV (multipart).
type UploadDatasetCSVResponse struct {
	ErrorCode *FlexibleString `json:"errorCode,omitempty"`
	Msg       *string         `json:"msg,omitempty"`
}

// UploadDatasetJSONResponse is returned by POST /uploadDatasetJSON (multipart).
// The backend enforces a 10MB file size limit (413 on exceed).
type UploadDatasetJSONResponse struct {
	ErrorCode *FlexibleString `json:"errorCode,omitempty"`
	Msg       *string         `json:"msg,omitempty"`
}

// GetDatasetValuesRequest is the JSON payload for GET/POST /getDatasetValues
// (DB datasets only). filterCriteria is a map of column name → value and
// returnColumns is the projection list; both are optional.
type GetDatasetValuesRequest struct {
	Datasetname     string                 `json:"datasetname"`
	FilterCriteria  map[string]interface{} `json:"filterCriteria,omitempty"`
	ReturnColumns   []string               `json:"returnColumns,omitempty"`
	Datasetkey      *int64                 `json:"datasetkey,omitempty"`
	DatasetValueKey *int64                 `json:"dataset_valueskey,omitempty"`
}

// DatasetValueRow represents one row from getDatasetValues. The backend
// emits dataset_valueskey + datasetkey + datasetname plus a dynamic set of
// column keys; the dynamic keys are preserved in Extra.
type DatasetValueRow struct {
	Datasetkey      *int64                 `json:"datasetkey,omitempty"`
	Datasetname     *string                `json:"datasetname,omitempty"`
	DatasetValueKey *int64                 `json:"dataset_valueskey,omitempty"`
	Columns         map[string]interface{} `json:"-"`
}

// GetDatasetValuesResponse is returned by GET/POST /getDatasetValues.
type GetDatasetValuesResponse struct {
	ErrorCode     *FlexibleString          `json:"errorCode,omitempty"`
	Msg           *string                  `json:"msg,omitempty"`
	Datasetname   *string                  `json:"datasetname,omitempty"`
	DatasetValues []map[string]interface{} `json:"dataset_values,omitempty"`
}

// GetDatasetJSONRequest is the JSON payload for GET/POST /getDatasetJSON
// (ES datasets only). The response body is a JSON file stream, not a wrapper
// object.
type GetDatasetJSONRequest struct {
	Datasetname string `json:"datasetname"`
}

// AddRemoveDatasetValuesRequest is the JSON payload for POST
// /addRemoveDatasetValues. Each entry in AddValues must include every
// attribute in the dataset's attributeConfig. Each entry in RemoveValues
// is a filter map: exact-match (all columns) removes a single row, partial
// (subset of columns) removes every matching row. DB datasets only.
type AddRemoveDatasetValuesRequest struct {
	Datasetname  string                   `json:"datasetname"`
	AddValues    []map[string]interface{} `json:"addValues,omitempty"`
	RemoveValues []map[string]interface{} `json:"removeValues,omitempty"`
}

// AddRemoveDatasetValuesResponse is returned by POST /addRemoveDatasetValues.
// The backend does not report the server-assigned dataset_valueskey for new
// rows; callers that need identity must query via getDatasetValues using a
// stable column subset.
type AddRemoveDatasetValuesResponse struct {
	ErrorCode   *FlexibleString `json:"errorCode,omitempty"`
	Msg         *string         `json:"msg,omitempty"`
	RowsAdded   *int64          `json:"rowsAdded,omitempty"`
	RowsRemoved *int64          `json:"rowsRemoved,omitempty"`
}

// UpdateDatasetValuesRequest is the JSON payload for POST
// /updateDatasetValues. Filter fields are passed as flat top-level keys
// alongside datasetname (e.g. {"datasetname":"X","locationCode":"10",
// "updateattributes":{"city":"ABC"}}); UpdateAttributes holds the mutations
// to apply to every matching row. DB datasets only.
type UpdateDatasetValuesRequest struct {
	Datasetname      string                 `json:"datasetname"`
	Filter           map[string]interface{} `json:"-"`
	UpdateAttributes map[string]interface{} `json:"updateattributes"`
}

// MarshalJSON flattens Filter into the top-level object so the wire format
// matches the backend's expected shape.
func (r UpdateDatasetValuesRequest) MarshalJSON() ([]byte, error) {
	m := make(map[string]interface{}, len(r.Filter)+2)
	for k, v := range r.Filter {
		m[k] = v
	}
	m["datasetname"] = r.Datasetname
	m["updateattributes"] = r.UpdateAttributes
	return json.Marshal(m)
}

// UpdateDatasetValuesResponse is returned by POST /updateDatasetValues.
type UpdateDatasetValuesResponse struct {
	ErrorCode *FlexibleString `json:"errorCode,omitempty"`
	Msg       *string         `json:"msg,omitempty"`
}
