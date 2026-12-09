// Copyright (c) Saviynt Inc.
// SPDX-License-Identifier: MPL-2.0

/*
Saviynt DataSet Management API

DatasetAPIService wraps the eight Saviynt DataSet REST endpoints.

Each method takes a context and a request struct (or primitive inputs for
file uploads), issues the HTTP call via the shared APIClient transport, and
returns the decoded response along with the raw *http.Response and any
transport error. Non-2xx responses surface as GenericOpenAPIError.

API version: 1.0.0
*/

package dataset

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
)

// DatasetAPIService provides access to the dataset endpoints.
type DatasetAPIService service

const (
	pathCreateDataset          = "/ECM/api/v5/createDataset"
	pathGetDataset             = "/ECM/api/v5/getDataset"
	pathUpdateDataset          = "/ECM/api/v5/updateDataset"
	pathDeleteDataset          = "/ECM/api/v5/deleteDataset"
	pathUploadCSV              = "/ECM/api/v5/uploadDatasetCSV"
	pathUploadJSON             = "/ECM/api/v5/uploadDatasetJSON"
	pathGetDatasetValues       = "/ECM/api/v5/getDatasetValues"
	pathGetDatasetJSON         = "/ECM/api/v5/getDatasetJSON"
	pathAddRemoveDatasetValues = "/ECM/api/v5/addRemoveDatasetValues"
	pathUpdateDatasetValues    = "/ECM/api/v5/updateDatasetValues"

	opCreateDataset          = "DatasetAPIService.CreateDataset"
	opGetDataset             = "DatasetAPIService.GetDataset"
	opUpdateDataset          = "DatasetAPIService.UpdateDataset"
	opDeleteDataset          = "DatasetAPIService.DeleteDataset"
	opUploadCSV              = "DatasetAPIService.UploadDatasetCSV"
	opUploadJSON             = "DatasetAPIService.UploadDatasetJSON"
	opGetDatasetValues       = "DatasetAPIService.GetDatasetValues"
	opGetDatasetJSON         = "DatasetAPIService.GetDatasetJSON"
	opAddRemoveDatasetValues = "DatasetAPIService.AddRemoveDatasetValues"
	opUpdateDatasetValues    = "DatasetAPIService.UpdateDatasetValues"
)

// doJSON issues a JSON request/response round trip and decodes the body into out.
// out may be nil for endpoints whose response we do not need to decode here
// (e.g. raw file downloads, handled separately).
func (a *DatasetAPIService) doJSON(ctx context.Context, op, path string, body interface{}, out interface{}) (*http.Response, error) {
	baseURL, err := a.client.cfg.ServerURLWithContext(ctx, op)
	if err != nil {
		return nil, &GenericOpenAPIError{error: err.Error()}
	}

	headers := map[string]string{
		"Content-Type": "application/json",
		"Accept":       "application/json",
	}
	req, err := a.client.prepareRequest(ctx, baseURL+path, http.MethodPost, body, headers, nil, nil, nil)
	if err != nil {
		return nil, err
	}

	resp, err := a.client.callAPI(req)
	if err != nil || resp == nil {
		return resp, err
	}
	respBody, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	resp.Body = io.NopCloser(bytes.NewBuffer(respBody))
	if err != nil {
		return resp, err
	}
	if resp.StatusCode >= 300 {
		return resp, &GenericOpenAPIError{body: respBody, error: resp.Status}
	}
	if out == nil {
		return resp, nil
	}
	if err := a.client.decode(out, respBody, resp.Header.Get("Content-Type")); err != nil {
		return resp, &GenericOpenAPIError{body: respBody, error: err.Error()}
	}
	return resp, nil
}

// CreateDataset issues POST /createDataset.
func (a *DatasetAPIService) CreateDataset(ctx context.Context, req CreateDatasetRequest) (*CreateDatasetResponse, *http.Response, error) {
	var out CreateDatasetResponse
	resp, err := a.doJSON(ctx, opCreateDataset, pathCreateDataset, &req, &out)
	if err != nil {
		return nil, resp, err
	}
	return &out, resp, nil
}

// GetDataset issues POST /getDataset. HTTP 404 is surfaced as a
// GenericOpenAPIError so callers can distinguish "not found" from other
// errors by inspecting *http.Response.StatusCode.
func (a *DatasetAPIService) GetDataset(ctx context.Context, req GetDatasetRequest) (*GetDatasetResponse, *http.Response, error) {
	var out GetDatasetResponse
	resp, err := a.doJSON(ctx, opGetDataset, pathGetDataset, &req, &out)
	if err != nil {
		return nil, resp, err
	}
	return &out, resp, nil
}

// UpdateDataset issues POST /updateDataset.
func (a *DatasetAPIService) UpdateDataset(ctx context.Context, req UpdateDatasetRequest) (*UpdateDatasetResponse, *http.Response, error) {
	var out UpdateDatasetResponse
	resp, err := a.doJSON(ctx, opUpdateDataset, pathUpdateDataset, &req, &out)
	if err != nil {
		return nil, resp, err
	}
	return &out, resp, nil
}

// DeleteDataset issues POST /deleteDataset. The backend returns HTTP 412
// with errorCode=1 / msg="Dataset not found" for missing datasets; callers
// should treat that as idempotent success.
func (a *DatasetAPIService) DeleteDataset(ctx context.Context, req DeleteDatasetRequest) (*DeleteDatasetResponse, *http.Response, error) {
	var out DeleteDatasetResponse
	resp, err := a.doJSON(ctx, opDeleteDataset, pathDeleteDataset, &req, &out)
	if err != nil {
		return nil, resp, err
	}
	return &out, resp, nil
}

// uploadMultipart is the shared implementation for CSV and JSON uploads.
// filename is the base name reported to the server, fileFieldName is the
// multipart form field name the backend reads (datasetValuefile for CSV,
// file for JSON).
func (a *DatasetAPIService) uploadMultipart(ctx context.Context, op, path, datasetname, fileFieldName string, file *os.File, extraFields map[string]string, out interface{}) (*http.Response, error) {
	if file == nil {
		return nil, reportError("file is required for %s", op)
	}
	baseURL, err := a.client.cfg.ServerURLWithContext(ctx, op)
	if err != nil {
		return nil, &GenericOpenAPIError{error: err.Error()}
	}

	// Build multipart body directly so we can stream the file without buffering twice.
	buf := &bytes.Buffer{}
	mw := multipart.NewWriter(buf)
	if err := mw.WriteField("datasetname", datasetname); err != nil {
		return nil, err
	}
	for k, v := range extraFields {
		if err := mw.WriteField(k, v); err != nil {
			return nil, err
		}
	}
	part, err := mw.CreateFormFile(fileFieldName, filepath.Base(file.Name()))
	if err != nil {
		return nil, err
	}
	if _, err := io.Copy(part, file); err != nil {
		return nil, err
	}
	if err := mw.Close(); err != nil {
		return nil, err
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+path, buf)
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", mw.FormDataContentType())
	httpReq.Header.Set("Accept", "application/json")
	for h, v := range a.client.cfg.DefaultHeader {
		httpReq.Header.Add(h, v)
	}
	if a.client.cfg.UserAgent != "" {
		httpReq.Header.Set("User-Agent", a.client.cfg.UserAgent)
	}

	resp, err := a.client.callAPI(httpReq)
	if err != nil || resp == nil {
		return resp, err
	}
	respBody, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	resp.Body = io.NopCloser(bytes.NewBuffer(respBody))
	if err != nil {
		return resp, err
	}
	if resp.StatusCode >= 300 {
		return resp, &GenericOpenAPIError{body: respBody, error: resp.Status}
	}
	if out == nil {
		return resp, nil
	}
	if err := a.client.decode(out, respBody, resp.Header.Get("Content-Type")); err != nil {
		return resp, &GenericOpenAPIError{body: respBody, error: err.Error()}
	}
	return resp, nil
}

// UploadDatasetCSV issues POST /uploadDatasetCSV (multipart). DB datasets
// only; backend returns HTTP 400 for ES. When replace is nil the field is
// omitted from the multipart body entirely, letting the backend apply its
// own default (currently "replace"). Pass a non-nil pointer to force one
// behavior explicitly.
func (a *DatasetAPIService) UploadDatasetCSV(ctx context.Context, datasetname string, file *os.File, replace *bool) (*UploadDatasetCSVResponse, *http.Response, error) {
	var extra map[string]string
	if replace != nil {
		extra = map[string]string{"replace": fmt.Sprintf("%t", *replace)}
	}
	var out UploadDatasetCSVResponse
	resp, err := a.uploadMultipart(ctx, opUploadCSV, pathUploadCSV, datasetname, "datasetValuefile", file, extra, &out)
	if err != nil {
		return nil, resp, err
	}
	return &out, resp, nil
}

// UploadDatasetJSON issues POST /uploadDatasetJSON (multipart). ES datasets
// only; backend enforces a 10MB limit (HTTP 413 on exceed).
func (a *DatasetAPIService) UploadDatasetJSON(ctx context.Context, datasetname string, file *os.File) (*UploadDatasetJSONResponse, *http.Response, error) {
	var out UploadDatasetJSONResponse
	resp, err := a.uploadMultipart(ctx, opUploadJSON, pathUploadJSON, datasetname, "file", file, nil, &out)
	if err != nil {
		return nil, resp, err
	}
	return &out, resp, nil
}

// GetDatasetValues issues POST /getDatasetValues. DB datasets only.
func (a *DatasetAPIService) GetDatasetValues(ctx context.Context, req GetDatasetValuesRequest) (*GetDatasetValuesResponse, *http.Response, error) {
	var out GetDatasetValuesResponse
	resp, err := a.doJSON(ctx, opGetDatasetValues, pathGetDatasetValues, &req, &out)
	if err != nil {
		return nil, resp, err
	}
	return &out, resp, nil
}

// AddRemoveDatasetValues issues POST /addRemoveDatasetValues. DB datasets
// only. The response reports counts only — new rows' server keys must be
// retrieved via a separate getDatasetValues lookup.
func (a *DatasetAPIService) AddRemoveDatasetValues(ctx context.Context, req AddRemoveDatasetValuesRequest) (*AddRemoveDatasetValuesResponse, *http.Response, error) {
	var out AddRemoveDatasetValuesResponse
	resp, err := a.doJSON(ctx, opAddRemoveDatasetValues, pathAddRemoveDatasetValues, &req, &out)
	if err != nil {
		return nil, resp, err
	}
	return &out, resp, nil
}

// UpdateDatasetValues issues POST /updateDatasetValues. DB datasets only.
// The request uses flat top-level filter fields plus an updateattributes
// map (handled by UpdateDatasetValuesRequest.MarshalJSON).
func (a *DatasetAPIService) UpdateDatasetValues(ctx context.Context, req UpdateDatasetValuesRequest) (*UpdateDatasetValuesResponse, *http.Response, error) {
	var out UpdateDatasetValuesResponse
	resp, err := a.doJSON(ctx, opUpdateDatasetValues, pathUpdateDatasetValues, req, &out)
	if err != nil {
		return nil, resp, err
	}
	return &out, resp, nil
}

// GetDatasetJSON issues POST /getDatasetJSON and returns the raw response
// body reader. ES datasets only. Callers must drain and Close the body.
// Non-2xx responses surface as GenericOpenAPIError with the error body
// already drained; the returned io.ReadCloser is nil in that case.
func (a *DatasetAPIService) GetDatasetJSON(ctx context.Context, req GetDatasetJSONRequest) (io.ReadCloser, *http.Response, error) {
	baseURL, err := a.client.cfg.ServerURLWithContext(ctx, opGetDatasetJSON)
	if err != nil {
		return nil, nil, &GenericOpenAPIError{error: err.Error()}
	}
	headers := map[string]string{
		"Content-Type": "application/json",
		"Accept":       "application/json",
	}
	httpReq, err := a.client.prepareRequest(ctx, baseURL+pathGetDatasetJSON, http.MethodPost, &req, headers, nil, nil, nil)
	if err != nil {
		return nil, nil, err
	}
	resp, err := a.client.callAPI(httpReq)
	if err != nil || resp == nil {
		return nil, resp, err
	}
	if resp.StatusCode >= 300 {
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		resp.Body = io.NopCloser(bytes.NewBuffer(body))
		return nil, resp, &GenericOpenAPIError{body: body, error: resp.Status}
	}
	return resp.Body, resp, nil
}
