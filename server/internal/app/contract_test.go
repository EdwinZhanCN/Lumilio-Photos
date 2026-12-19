package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
	"testing"

	"lumilio.dev/server/internal/httpapi"
)

// The document the generation's registrations write is the contract, byte for
// byte.

// TestRegisteredIsTheContract builds a huma API from every registration the
// generation wires (the ones step 9 hands httpapi.Bind, the health operations
// included), finishes and exports its document, and holds:
//
//	(i)   every registered operation's object is the contract's object at that
//	      method and path, byte for byte as the export pipeline writes it;
//	(ii)  every schema of the exported components.schemas is the contract's
//	      schema of that name, byte for byte, and none is missing from it.
func TestRegisteredIsTheContract(t *testing.T) {
	regs := wiredRegistrations(t)
	api := httpapi.NewSpecAPI()
	registered := map[string]map[string]bool{} // unit -> "METHOD path"
	unitOf := map[string]string{}
	for _, r := range regs {
		before := len(api.Operations())
		r.register(api)
		for _, op := range api.Operations()[before:] {
			if registered[r.unit] == nil {
				registered[r.unit] = map[string]bool{}
			}
			registered[r.unit][op] = true
			unitOf[op] = r.unit
		}
	}
	if err := api.Err(); err != nil {
		t.Fatalf("a registration was refused: %v", err)
	}
	if err := httpapi.Finish(api); err != nil {
		t.Fatalf("Finish: %v", err)
	}
	// huma writes only the schemas the document references, and until the
	// units registering errors are redone nothing references the Problem
	// schemas Finish installed (the registry's, the narrowed unions, the
	// busy responses'). An extension of this test's document references
	// every schema of the registry, so (ii) holds all of them; it is outside
	// paths and components and compared by neither.
	installed := api.OpenAPI().Components.Schemas.Map()
	refs := make([]map[string]string, 0, len(installed))
	for name := range installed {
		refs = append(refs, map[string]string{"$ref": "#/components/schemas/" + name})
	}
	if api.OpenAPI().Extensions == nil {
		api.OpenAPI().Extensions = map[string]any{}
	}
	api.OpenAPI().Extensions["x-every-schema"] = refs
	exported, err := httpapi.Export(api)
	if err != nil {
		t.Fatalf("Export: %v", err)
	}
	got, err := readDocument(exported)
	if err != nil {
		t.Fatalf("the exported document: %v", err)
	}
	want, err := readDocument(httpapi.ContractDocument())
	if err != nil {
		t.Fatalf("the contract: %v", err)
	}

	// (i) Every registered operation is the contract's, byte for byte.
	keys := make([]string, 0, len(unitOf))
	for k := range unitOf {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		g, ok := got.ops[k]
		if !ok {
			t.Errorf("%s (unit %s) is registered but not in the exported document", k, unitOf[k])
			continue
		}
		w, ok := want.ops[k]
		if !ok {
			t.Errorf("%s (unit %s) is not an operation of the contract", k, unitOf[k])
			continue
		}
		if !bytes.Equal(g, w) {
			t.Errorf("%s (unit %s) differs from the contract:\n%s", k, unitOf[k], firstDifference(g, w))
		}
	}
	for k := range got.ops {
		if _, ok := unitOf[k]; !ok {
			t.Errorf("the exported document has %s, which no registration registered", k)
		}
	}

	// (ii) Every exported schema is the contract's schema of that name.
	if len(got.schemas) != len(installed) {
		t.Errorf("%d schemas exported of the %d the registry holds", len(got.schemas), len(installed))
	}
	names := make([]string, 0, len(got.schemas))
	for n := range got.schemas {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		w, ok := want.schemas[n]
		if !ok {
			t.Errorf("schema %s is exported and not in the contract", n)
			continue
		}
		if !bytes.Equal(got.schemas[n], w) {
			t.Errorf("schema %s differs from the contract:\n%s", n, firstDifference(got.schemas[n], w))
		}
	}

}

// wiredRegistrations runs the server with the real registry of wirings until
// its first generation hands its registrations to httpapi.Bind, then ends it.
// The registrations are those of a real generation over a real catalog, so a
// unit whose http package is written but not wired is seen as registering
// nothing.
func wiredRegistrations(t *testing.T) []registration {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var regs []registration
	cfg := testConfig(t, t.TempDir())
	err := Run(ctx, cfg, Options{bound: func(r []registration) {
		if regs == nil {
			regs = slices.Clone(r)
		}
		// The registrations are in hand: the process may end.
		cancel()
	}})
	if regs == nil {
		t.Fatalf("Run ended before it bound the router: %v", err)
	}
	if err != nil {
		// Under the tag release Bind refuses a contract operation nothing
		// registers yet; the registrations were taken before it.
		t.Logf("Run: %v", err)
	}
	return regs
}

// document is an exported OpenAPI document cut where the tests compare it:
// each operation object and each component schema, as the raw bytes the
// export pipeline wrote. Both documents come from the same pipeline (JSON
// indented by four spaces, keys in order) and sit at the same depth, so equal
// bytes are equal objects and unequal bytes unequal ones.
type document struct {
	ops     map[string][]byte // "METHOD path"
	schemas map[string][]byte
}

func readDocument(b []byte) (document, error) {
	var top struct {
		Paths      map[string]map[string]json.RawMessage `json:"paths"`
		Components struct {
			Schemas map[string]json.RawMessage `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(b, &top); err != nil {
		return document{}, err
	}
	d := document{ops: map[string][]byte{}, schemas: map[string][]byte{}}
	for p, item := range top.Paths {
		for method, op := range item {
			switch method {
			case "get", "put", "post", "delete", "options", "head", "patch", "trace":
				d.ops[strings.ToUpper(method)+" "+p] = op
			default:
				return document{}, fmt.Errorf("path %s has a member %q that is not an operation", p, method)
			}
		}
	}
	for n, s := range top.Components.Schemas {
		d.schemas[n] = s
	}
	return d, nil
}

// firstDifference shows the first line where got and want differ.
func firstDifference(got, want []byte) string {
	gl := strings.Split(string(got), "\n")
	wl := strings.Split(string(want), "\n")
	for i := 0; i < len(gl) || i < len(wl); i++ {
		var g, w string
		if i < len(gl) {
			g = gl[i]
		}
		if i < len(wl) {
			w = wl[i]
		}
		if g != w || i >= len(gl) || i >= len(wl) {
			return fmt.Sprintf("line %d:\n  registered: %s\n  contract:   %s", i+1, strings.TrimSpace(g), strings.TrimSpace(w))
		}
	}
	return "(equal)"
}
