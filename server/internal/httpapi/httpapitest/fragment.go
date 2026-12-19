// Package httpapitest holds the test helper of every unit's http package:
// Fragment, the quick answer to "does what I register document itself as the
// contract does" (DESIGN 9.1, amendment 483).
package httpapitest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lumilio.dev/server/internal/httpapi"
)

const schemaRefPrefix = "#/components/schemas/"

// Fragment registers a unit's operations alone on a spec API, finishes and
// exports its document, and holds each registered operation object and every
// non-Problem schema they reach equal, byte for byte as Export writes them, to
// the same fragment of the contract. A refused registration fails the test.
// On a difference the two fragments are written to a temporary directory
// and the first differing line is reported.
func Fragment(t testing.TB, register httpapi.Registration) {
	t.Helper()
	api := httpapi.NewSpecAPI()
	register(api)
	if err := api.Err(); err != nil {
		t.Fatalf("registration refused: %v", err)
	}
	ops := api.Operations()
	if len(ops) == 0 {
		t.Fatal("nothing was registered")
	}
	if err := httpapi.Finish(api); err != nil {
		t.Fatal(err)
	}
	exported, err := httpapi.Export(api)
	if err != nil {
		t.Fatal(err)
	}
	got, err := FragmentOf(exported, ops)
	if err != nil {
		t.Fatal(err)
	}
	want, err := FragmentOf(httpapi.ContractDocument(), ops)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(got, want) {
		return
	}
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "got.json"), got, 0o644)
	_ = os.WriteFile(filepath.Join(dir, "want.json"), want, 0o644)
	t.Fatalf("the fragment of %d operations differs from the contract's: %s\n(diff %s %s)",
		len(ops), firstDifference(got, want), filepath.Join(dir, "want.json"), filepath.Join(dir, "got.json"))
}

// FragmentOf is the part of an exported document that a set of operations
// ("METHOD path") owns: each operation object, and every component schema
// reachable from them other than the Problem schemas, which Finish builds
// from the problem registry. It is written as Export writes (four spaces,
// keys sorted), so two fragments compare byte for byte. A missing operation
// is the string "MISSING", a missing schema null.
func FragmentOf(exported []byte, ops []string) ([]byte, error) {
	var doc map[string]any
	if err := json.Unmarshal(exported, &doc); err != nil {
		return nil, err
	}
	paths, _ := doc["paths"].(map[string]any)
	components, _ := doc["components"].(map[string]any)
	schemas, _ := components["schemas"].(map[string]any)
	outPaths := map[string]any{}
	outSchemas := map[string]any{}
	var visit func(v any)
	visit = func(v any) {
		switch t := v.(type) {
		case map[string]any:
			if ref, ok := t["$ref"].(string); ok && strings.HasPrefix(ref, schemaRefPrefix) {
				name := strings.TrimPrefix(ref, schemaRefPrefix)
				if !problemSchema(name) {
					if _, done := outSchemas[name]; !done {
						outSchemas[name] = schemas[name]
						visit(schemas[name])
					}
				}
			}
			for _, c := range t {
				visit(c)
			}
		case []any:
			for _, c := range t {
				visit(c)
			}
		}
	}
	for _, key := range ops {
		method, path, ok := strings.Cut(key, " ")
		if !ok {
			return nil, fmt.Errorf("httpapitest: %q is not \"METHOD path\"", key)
		}
		item, _ := paths[path].(map[string]any)
		op := item[strings.ToLower(method)]
		if op == nil {
			op = "MISSING"
		}
		out, _ := outPaths[path].(map[string]any)
		if out == nil {
			out = map[string]any{}
			outPaths[path] = out
		}
		out[strings.ToLower(method)] = op
		visit(op)
	}
	j, err := json.MarshalIndent(map[string]any{"paths": outPaths, "schemas": outSchemas}, "", "    ")
	return append(j, '\n'), err
}

// problemSchema reports a name Finish builds (DESIGN 9.1).
func problemSchema(name string) bool {
	return strings.HasSuffix(name, "Problem") || strings.HasSuffix(name, "ProblemReference") || strings.HasSuffix(name, "ProblemResponse")
}

func firstDifference(got, want []byte) string {
	g, w := strings.Split(string(got), "\n"), strings.Split(string(want), "\n")
	for i := 0; i < len(g) || i < len(w); i++ {
		var a, b string
		if i < len(g) {
			a = g[i]
		}
		if i < len(w) {
			b = w[i]
		}
		if a != b {
			return fmt.Sprintf("line %d: got %q, want %q", i+1, strings.TrimSpace(a), strings.TrimSpace(b))
		}
	}
	return "no line differs"
}
