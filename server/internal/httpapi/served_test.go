package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// The API serves its live document: the registered operations, finished, as
// application/openapi+json, and Swagger UI beside it.
func TestServedDocument(t *testing.T) {
	op := byKeyOf(t)["DELETE /api/v1/albums/{id}"]
	reg := func(api *API) {
		Register(api, Operation{
			Method: op.Method, Path: op.Path, Access: accessOf(op), Status: http.StatusNoContent,
			Problems: []Problem{{Status: http.StatusNotFound, Description: "Album not found"}},
		}, func(*Call, *none) (*none, error) { return nil, nil })
	}
	h := mustBind(t, baseConfig(newWorld(), reg))

	rec := do(h, http.MethodGet, OpenAPIPath+".json", nil, "")
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), "application/openapi+json") {
		t.Fatalf("%d %q %s", rec.Code, rec.Header().Get("Content-Type"), rec.Body)
	}
	var doc struct {
		Info  struct{ Title, Version string }
		Paths map[string]map[string]struct {
			Responses map[string]any
		}
		Components struct{ Schemas map[string]any }
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Info.Title != apiTitle || doc.Info.Version != ContractVersion {
		t.Errorf("info %+v", doc.Info)
	}
	item, ok := doc.Paths[op.Path]["delete"]
	if !ok {
		t.Fatalf("the document has no %s", op.Key())
	}
	if !requireComplete && len(doc.Paths) != 1 {
		t.Errorf("the document has %d paths, want only the registered one", len(doc.Paths))
	}
	// Finished: the declared Problem response points at the registry's union.
	if _, ok := doc.Components.Schemas["ProblemResponse"]; !ok {
		t.Errorf("the document is not finished: no ProblemResponse among %d schemas", len(doc.Components.Schemas))
	}
	if _, ok := item.Responses["404"]; !ok {
		t.Errorf("the operation's responses %v have no 404", item.Responses)
	}

	rec = do(h, http.MethodGet, DocsPath, nil, "")
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("%s: %d %q", DocsPath, rec.Code, rec.Header().Get("Content-Type"))
	}
}
