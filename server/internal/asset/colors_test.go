package asset

import "testing"

func TestColorsColumn(t *testing.T) {
	c := Colors{Average: "#102030", Top: "#a0b0c0", Bottom: "#000000"}
	column := c.Column()
	if got := ParseColors(&column); got == nil || *got != c {
		t.Fatalf("%q read back as %+v", column, got)
	}
	for _, bad := range []string{"", "#102030", "#102030#a0b0c0#00000g", "0102030#a0b0c0#000000"} {
		if got := ParseColors(&bad); got != nil {
			t.Errorf("%q read as %+v", bad, got)
		}
	}
	if ParseColors(nil) != nil {
		t.Error("NULL read as colours")
	}
}
