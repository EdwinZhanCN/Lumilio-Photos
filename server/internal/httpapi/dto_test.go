package httpapi_test

import (
	"bytes"
	"encoding/json"
	"testing"

	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/httpapi/dto"
)

// A response list is [] when empty, never null (INV-73), and the raw specific
// metadata is written as it is stored.
func TestSharedListsAreNeverNull(t *testing.T) {
	b, err := json.Marshal(dto.BrowseStackDTO{})
	if err != nil || !bytes.Contains(b, []byte(`"members":[]`)) || bytes.Contains(b, []byte("matched_members")) {
		t.Fatalf("%s %v", b, err)
	}
	b, _ = json.Marshal(dto.AssetDTO{Metadata: json.RawMessage(`{"codec":"AAC"}`)})
	if !bytes.Contains(b, []byte(`"specific_metadata":{"codec":"AAC"}`)) {
		t.Fatalf("%s", b)
	}
	b, _ = json.Marshal(dto.AssetDTO{})
	if !bytes.Contains(b, []byte(`"specific_metadata":null`)) {
		t.Fatalf("%s", b)
	}
}

// The old request types' own decoding is kept (legacy:
// server/internal/api/assetquery/types.go:209-273).
func TestSharedRequestDecoding(t *testing.T) {
	var f dto.FilenameFilterDTO
	if err := json.Unmarshal([]byte(`{"value":"IMG_","mode":"starts_with"}`), &f); err != nil || f.Operator != "starts_with" {
		t.Fatalf("%+v %v", f, err)
	}
	var d dto.DateRangeDTO
	if err := json.Unmarshal([]byte(`{"from":"2026-01-02","to":"2026-01-03T04:05:06Z"}`), &d); err != nil ||
		!d.FromDateOnly || d.ToDateOnly || d.From == nil || d.To == nil || d.To.Hour() != 4 {
		t.Fatalf("%+v %v", d, err)
	}
	if err := json.Unmarshal([]byte(`{"from":"yesterday"}`), &d); err == nil {
		t.Fatal("a date in no layout was read")
	}
}

func mustExport(t *testing.T, api *httpapi.API) []byte {
	t.Helper()
	out, err := httpapi.Export(api)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// exportedSchemas is each component schema of an exported document, written
// as Export writes it.
func exportedSchemas(t *testing.T, doc []byte) map[string][]byte {
	t.Helper()
	var d struct {
		Components struct {
			Schemas map[string]any `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(doc, &d); err != nil {
		t.Fatal(err)
	}
	out := map[string][]byte{}
	for name, s := range d.Components.Schemas {
		b, err := json.MarshalIndent(s, "", "    ")
		if err != nil {
			t.Fatal(err)
		}
		out[name] = b
	}
	return out
}
