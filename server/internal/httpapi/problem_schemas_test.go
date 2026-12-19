package httpapi_test

import (
	"bytes"
	"sort"
	"strings"
	"testing"

	"lumilio.dev/server/internal/httpapi"
)

// Finish installs the Problem schemas built from the registry (AboutBlank,
// each typed row's Problem and ProblemReference, both unions) and the narrowed
// unions, and each is the contract's schema of that name, as Export writes it
// (legacy: server/internal/api/openapi.go:169-230).
func TestProblemSchemasAreTheContracts(t *testing.T) {
	contract := exportedSchemas(t, httpapi.ContractDocument())
	var names []string
	for name := range contract {
		if strings.Contains(name, "Problem") {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	if len(names) < 89 {
		t.Fatalf("the contract has %d Problem schemas", len(names))
	}

	api := httpapi.NewSpecAPI()
	if err := httpapi.Finish(api); err != nil {
		t.Fatal(err)
	}
	installed := api.OpenAPI().Components.Schemas.Map()
	for name := range installed {
		if _, ok := contract[name]; !ok {
			t.Errorf("Finish installs %s, which the contract does not have", name)
		}
	}
	// huma writes only the schemas the document references, so the test
	// document references each of them from an extension.
	refs := []map[string]string{}
	for _, name := range names {
		if _, ok := installed[name]; !ok {
			t.Errorf("%s: Finish does not install it", name)
			continue
		}
		refs = append(refs, map[string]string{"$ref": "#/components/schemas/" + name})
	}
	if api.OpenAPI().Extensions == nil {
		api.OpenAPI().Extensions = map[string]any{}
	}
	api.OpenAPI().Extensions["x-problems"] = refs
	ours := exportedSchemas(t, mustExport(t, api))
	for _, name := range names {
		if got, want := ours[name], contract[name]; !bytes.Equal(got, want) {
			t.Errorf("%s differs\n got %s\nwant %s", name, got, want)
		}
	}
}
