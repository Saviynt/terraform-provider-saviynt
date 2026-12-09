// Copyright (c) 2025 Saviynt Inc.
// SPDX-License-Identifier: MPL-2.0

// Shared helpers for saviynt_dataset_content_resource:
//   - canonicalRowsHash   — CSV + server rows → canonical sha256
//   - csvToRows           — parse local CSV into the same row-map shape the
//     server returns from getDatasetValues
//   - canonicalJSONHash   — local JSON + server JSON → canonical sha256
//   - readCSVHeader       — first line of a CSV, used to build a
//     headers-only replacement CSV at destroy time
//
// These live in their own file because the content resource is the only
// caller; keeping them as package-level functions (instead of methods) lets
// unit tests exercise the canonicalization without constructing a resource.
package provider

import (
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"terraform-provider-Saviynt/util/datasetutil"
)

// canonicalRowsHash turns a slice of row-maps (as returned by
// getDatasetValues OR as parsed from a local CSV) into a stable sha256:
//
//  1. Drop internal columns (datasetkey, dataset_valueskey, datasetname) that
//     vary per server insertion but don't represent user-visible content.
//  2. Coerce every remaining value to its string form via datasetutil.ToString
//     so a server JSON number like 123 and a CSV string "123" hash identically.
//  3. Marshal each row as JSON (Go's json.Marshal sorts map[string]string keys
//     alphabetically, giving us a stable per-row byte sequence).
//  4. Sort the per-row bytes lexicographically, join with '\n', sha256.
//
// Both the plan-time hash (CSV-parsed rows) and the apply/read-time hash
// (server rows) go through this function so the two always match.
func canonicalRowsHash(rows []map[string]interface{}) (string, error) {
	cleaned := make([][]byte, 0, len(rows))
	for _, row := range rows {
		clean := make(map[string]string, len(row))
		for k, v := range row {
			if k == "datasetkey" || k == "dataset_valueskey" || k == "datasetname" {
				continue
			}
			clean[k] = datasetutil.ToString(v)
		}
		b, err := json.Marshal(clean)
		if err != nil {
			return "", err
		}
		cleaned = append(cleaned, b)
	}
	sort.Slice(cleaned, func(i, j int) bool { return bytes.Compare(cleaned[i], cleaned[j]) < 0 })
	h := sha256.Sum256(bytes.Join(cleaned, []byte{'\n'}))
	return hex.EncodeToString(h[:]), nil
}

// csvToRows parses a CSV file into the same shape as a getDatasetValues
// response (slice of row-maps). The first non-empty line is treated as the
// header; subsequent rows are keyed by header column name. Rows with fewer
// fields than the header are tolerated (missing columns map to "").
func csvToRows(path string) ([]map[string]interface{}, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	reader := csv.NewReader(f)
	reader.FieldsPerRecord = -1 // tolerate ragged rows
	header, err := reader.Read()
	if err != nil {
		return nil, err
	}
	var rows []map[string]interface{}
	for {
		rec, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		row := make(map[string]interface{}, len(header))
		for i, col := range header {
			if i < len(rec) {
				row[col] = rec[i]
			} else {
				row[col] = ""
			}
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// readCSVHeader returns the first line of the file at path, trimmed of its
// trailing newline. Used to construct an empty-rows replacement CSV on
// destroy when we still have the user's source file available.
func readCSVHeader(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	// Headers are tiny; 64KB covers any realistic column list.
	buf := make([]byte, 65536)
	n, err := f.Read(buf)
	if err != nil && err != io.EOF {
		return "", err
	}
	line := string(buf[:n])
	if idx := strings.IndexAny(line, "\r\n"); idx >= 0 {
		line = line[:idx]
	}
	if line == "" {
		return "", fmt.Errorf("CSV file %s has no header", path)
	}
	return line, nil
}

// canonicalJSONHash parses raw JSON, re-marshals it with Go's standard
// alphabetic key ordering, and returns the sha256 of the canonical bytes.
// Both plan-time (local file) and apply/read-time (server stream) go through
// this function so their hashes always match.
func canonicalJSONHash(raw []byte) (string, error) {
	var v interface{}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber() // preserve integer precision rather than round-tripping via float64
	if err := dec.Decode(&v); err != nil {
		return "", err
	}
	canon, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	h := sha256.Sum256(canon)
	return hex.EncodeToString(h[:]), nil
}
