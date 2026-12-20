package config

import (
	"bytes"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestKeyDocsCoverExactlyTheManifest(t *testing.T) {
	want := map[string]bool{}
	var walk func(reflect.Type, string)
	walk = func(rt reflect.Type, prefix string) {
		for i := 0; i < rt.NumField(); i++ {
			path := prefix + rt.Field(i).Tag.Get("toml")
			want[path] = true
			if ft := rt.Field(i).Type.Elem(); ft.Kind() == reflect.Struct {
				walk(ft, path+".")
			}
		}
	}
	walk(reflect.TypeOf(manifest{}), "")
	for path := range want {
		if strings.TrimSpace(keyDocs[path]) == "" {
			t.Errorf("%s has no documentation", path)
		}
	}
	for path := range keyDocs {
		if !want[path] {
			t.Errorf("keyDocs documents %s, which the manifest does not have", path)
		}
	}
	for path := range closedValues {
		if !want[path] {
			t.Errorf("closedValues names %s, which the manifest does not have", path)
		}
	}
	for path := range integerMinimums {
		if !want[path] {
			t.Errorf("integerMinimums names %s, which the manifest does not have", path)
		}
	}
}

// schemaNode is the part of the schema the tests read.
type schemaNode struct {
	ID                   string                 `json:"$id"`
	Type                 string                 `json:"type"`
	Properties           map[string]*schemaNode `json:"properties"`
	Required             []string               `json:"required"`
	AdditionalProperties *bool                  `json:"additionalProperties"`
	Enum                 []string               `json:"enum"`
	Minimum              *int64                 `json:"minimum"`
}

func decodeSchema(t *testing.T) *schemaNode {
	t.Helper()
	data, err := JSONSchema()
	if err != nil {
		t.Fatal(err)
	}
	var root schemaNode
	if err := json.Unmarshal(data, &root); err != nil {
		t.Fatal(err)
	}
	return &root
}

func TestJSONSchemaIsStable(t *testing.T) {
	a, err := JSONSchema()
	if err != nil {
		t.Fatal(err)
	}
	b, err := JSONSchema()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a, b) {
		t.Fatal("two renders differ")
	}
}

// Every key is required and no other key is allowed, as the loader decides,
// and the leaves are the manifest's keys in declaration order.
func TestJSONSchemaMatchesManifest(t *testing.T) {
	root := decodeSchema(t)
	if root.ID != SchemaID {
		t.Fatalf("$id = %q, want %q", root.ID, SchemaID)
	}
	var leaves []string
	var walk func(n *schemaNode, prefix string)
	walk = func(n *schemaNode, prefix string) {
		if n.Type != "object" {
			leaves = append(leaves, strings.TrimSuffix(prefix, "."))
			return
		}
		if n.AdditionalProperties == nil || *n.AdditionalProperties {
			t.Errorf("%q allows additional properties", prefix)
		}
		keys := make([]string, 0, len(n.Properties))
		for k := range n.Properties {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		required := slices.Clone(n.Required)
		slices.Sort(required)
		if !slices.Equal(keys, required) {
			t.Errorf("%q requires %v, has %v", prefix, n.Required, keys)
		}
		for _, k := range n.Required {
			walk(n.Properties[k], prefix+k+".")
		}
	}
	walk(root, "")
	if want := manifestKeys(); !slices.Equal(leaves, want) {
		t.Fatalf("schema leaves\n%v\nwant\n%v", leaves, want)
	}
}

func lookup(root *schemaNode, path string) *schemaNode {
	n := root
	for _, part := range strings.Split(path, ".") {
		n = n.Properties[part]
		if n == nil {
			return nil
		}
	}
	return n
}

// Each profile's manifest satisfies the schema's closed sets and minimums.
func TestProfilesSatisfyJSONSchema(t *testing.T) {
	root := decodeSchema(t)
	for _, p := range Profiles() {
		raw := p.build(p.Defaults)
		var check func(v reflect.Value, prefix string)
		check = func(v reflect.Value, prefix string) {
			rt := v.Type()
			for i := 0; i < rt.NumField(); i++ {
				path := prefix + rt.Field(i).Tag.Get("toml")
				f := v.Field(i).Elem()
				if f.Kind() == reflect.Struct {
					check(f, path+".")
					continue
				}
				n := lookup(root, path)
				if n == nil {
					t.Fatalf("%s: %s missing from the schema", p.Name, path)
				}
				if len(n.Enum) != 0 && !slices.Contains(n.Enum, f.String()) {
					t.Errorf("%s: %s = %q is not in %v", p.Name, path, f.String(), n.Enum)
				}
				if n.Minimum != nil && f.Int() < *n.Minimum {
					t.Errorf("%s: %s = %d is below %d", p.Name, path, f.Int(), *n.Minimum)
				}
			}
		}
		check(reflect.ValueOf(raw), "")
	}
}
