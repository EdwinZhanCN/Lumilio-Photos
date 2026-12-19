package httpapi

import (
	"encoding/json"
	"reflect"
	"testing"
	"testing/quick"

	"github.com/danielgtaylor/huma/v2"
)

func TestListIsNeverNull(t *testing.T) {
	type resp struct {
		Items List[string] `json:"items"`
		Tags  List[int]    `json:"tags"`
	}
	b, err := json.Marshal(resp{})
	if err != nil || string(b) != `{"items":[],"tags":[]}` {
		t.Fatalf("%s %v", b, err)
	}
	b, _ = json.Marshal(resp{Items: List[string]{}, Tags: List[int]{1, 2}})
	if string(b) != `{"items":[],"tags":[1,2]}` {
		t.Fatalf("%s", b)
	}
	// Property: the encoding of any list decodes to the same elements and is
	// never null.
	prop := func(in []string) bool {
		b, err := json.Marshal(List[string](in))
		if err != nil || string(b) == "null" {
			return false
		}
		var out []string
		if json.Unmarshal(b, &out) != nil || len(out) != len(in) {
			return false
		}
		for i := range in {
			if in[i] != out[i] {
				return false
			}
		}
		return true
	}
	if err := quick.Check(prop, nil); err != nil {
		t.Fatal(err)
	}
}

// huma documents a List as the array of its element, never as nullable
// (amendment 483: the old []T).
func TestListIsDocumentedAsAnArray(t *testing.T) {
	type resp struct {
		Items List[string] `json:"items"`
	}
	api := NewSpecAPI()
	s := huma.SchemaFromType(api.huma.OpenAPI().Components.Schemas, reflect.TypeOf(resp{}))
	items := s.Properties["items"]
	if items == nil || items.Type != huma.TypeArray || items.Items == nil || items.Items.Type != huma.TypeString || items.Nullable {
		b, _ := json.Marshal(s)
		t.Fatalf("%s", b)
	}
}
