// Copyright (c) 2025 Saviynt Inc.
// SPDX-License-Identifier: MPL-2.0

package client

import (
	"context"
	"io"
	"net/http"
	"os"

	openapi "github.com/saviynt/saviynt-api-go-client/dataset"
)

// DatasetOperationsInterface defines the interface for Saviynt DataSet
// operations (metadata CRUD, DB CSV content, ES JSON content). It is the
// mockable surface consumed by the saviynt_dataset, saviynt_dataset_values,
// and saviynt_dataset_json resources.
type DatasetOperationsInterface interface {
	CreateDataset(ctx context.Context, req openapi.CreateDatasetRequest) (*openapi.CreateDatasetResponse, *http.Response, error)
	GetDataset(ctx context.Context, req openapi.GetDatasetRequest) (*openapi.GetDatasetResponse, *http.Response, error)
	UpdateDataset(ctx context.Context, req openapi.UpdateDatasetRequest) (*openapi.UpdateDatasetResponse, *http.Response, error)
	DeleteDataset(ctx context.Context, req openapi.DeleteDatasetRequest) (*openapi.DeleteDatasetResponse, *http.Response, error)

	UploadDatasetCSV(ctx context.Context, datasetname string, file *os.File, replace *bool) (*openapi.UploadDatasetCSVResponse, *http.Response, error)
	GetDatasetValues(ctx context.Context, req openapi.GetDatasetValuesRequest) (*openapi.GetDatasetValuesResponse, *http.Response, error)
	AddRemoveDatasetValues(ctx context.Context, req openapi.AddRemoveDatasetValuesRequest) (*openapi.AddRemoveDatasetValuesResponse, *http.Response, error)
	UpdateDatasetValues(ctx context.Context, req openapi.UpdateDatasetValuesRequest) (*openapi.UpdateDatasetValuesResponse, *http.Response, error)

	UploadDatasetJSON(ctx context.Context, datasetname string, file *os.File) (*openapi.UploadDatasetJSONResponse, *http.Response, error)
	GetDatasetJSON(ctx context.Context, req openapi.GetDatasetJSONRequest) (io.ReadCloser, *http.Response, error)
}

// DatasetOperationsWrapper satisfies DatasetOperationsInterface by delegating
// to the generated dataset APIClient.
type DatasetOperationsWrapper struct {
	client *openapi.APIClient
}

func (w *DatasetOperationsWrapper) CreateDataset(ctx context.Context, req openapi.CreateDatasetRequest) (*openapi.CreateDatasetResponse, *http.Response, error) {
	return w.client.DatasetAPI.CreateDataset(ctx, req)
}

func (w *DatasetOperationsWrapper) GetDataset(ctx context.Context, req openapi.GetDatasetRequest) (*openapi.GetDatasetResponse, *http.Response, error) {
	return w.client.DatasetAPI.GetDataset(ctx, req)
}

func (w *DatasetOperationsWrapper) UpdateDataset(ctx context.Context, req openapi.UpdateDatasetRequest) (*openapi.UpdateDatasetResponse, *http.Response, error) {
	return w.client.DatasetAPI.UpdateDataset(ctx, req)
}

func (w *DatasetOperationsWrapper) DeleteDataset(ctx context.Context, req openapi.DeleteDatasetRequest) (*openapi.DeleteDatasetResponse, *http.Response, error) {
	return w.client.DatasetAPI.DeleteDataset(ctx, req)
}

func (w *DatasetOperationsWrapper) UploadDatasetCSV(ctx context.Context, datasetname string, file *os.File, replace *bool) (*openapi.UploadDatasetCSVResponse, *http.Response, error) {
	return w.client.DatasetAPI.UploadDatasetCSV(ctx, datasetname, file, replace)
}

func (w *DatasetOperationsWrapper) GetDatasetValues(ctx context.Context, req openapi.GetDatasetValuesRequest) (*openapi.GetDatasetValuesResponse, *http.Response, error) {
	return w.client.DatasetAPI.GetDatasetValues(ctx, req)
}

func (w *DatasetOperationsWrapper) UploadDatasetJSON(ctx context.Context, datasetname string, file *os.File) (*openapi.UploadDatasetJSONResponse, *http.Response, error) {
	return w.client.DatasetAPI.UploadDatasetJSON(ctx, datasetname, file)
}

func (w *DatasetOperationsWrapper) AddRemoveDatasetValues(ctx context.Context, req openapi.AddRemoveDatasetValuesRequest) (*openapi.AddRemoveDatasetValuesResponse, *http.Response, error) {
	return w.client.DatasetAPI.AddRemoveDatasetValues(ctx, req)
}

func (w *DatasetOperationsWrapper) UpdateDatasetValues(ctx context.Context, req openapi.UpdateDatasetValuesRequest) (*openapi.UpdateDatasetValuesResponse, *http.Response, error) {
	return w.client.DatasetAPI.UpdateDatasetValues(ctx, req)
}

func (w *DatasetOperationsWrapper) GetDatasetJSON(ctx context.Context, req openapi.GetDatasetJSONRequest) (io.ReadCloser, *http.Response, error) {
	return w.client.DatasetAPI.GetDatasetJSON(ctx, req)
}

// DatasetFactoryInterface creates a DatasetOperations surface bound to a
// specific base URL + bearer token. Resources and data sources call the
// factory on every operation so token rotation is picked up automatically.
type DatasetFactoryInterface interface {
	CreateDatasetOperations(baseURL, token string) DatasetOperationsInterface
}

// DefaultDatasetFactory returns a real backed wrapper around the generated
// APIClient. Tests substitute a fake factory to inject mocked operations.
type DefaultDatasetFactory struct{}

func (f *DefaultDatasetFactory) CreateDatasetOperations(baseURL, token string) DatasetOperationsInterface {
	cfg := openapi.NewConfiguration()
	cfg.Servers = openapi.ServerConfigurations{{URL: baseURL}}
	cfg.AddDefaultHeader("Authorization", "Bearer "+token)
	cfg.HTTPClient = http.DefaultClient
	return &DatasetOperationsWrapper{client: openapi.NewAPIClient(cfg)}
}
