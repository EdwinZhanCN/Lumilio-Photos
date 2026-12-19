package id

import (
	"encoding/json"
	"strings"
	"testing"
	"testing/quick"
)

const canonical = "550e8400-e29b-41d4-a716-446655440000"

func TestParseAcceptsEverySpellingOfUUIDParse(t *testing.T) {
	spellings := []string{
		canonical,
		strings.ToUpper(canonical),
		"550e8400e29b41d4a716446655440000",
		"550E8400E29B41D4A716446655440000",
		"{" + canonical + "}",
		"urn:uuid:" + canonical,
		"urn:uuid:" + strings.ToUpper(canonical),
	}
	for _, s := range spellings {
		got, err := Parse(s)
		if err != nil {
			t.Errorf("Parse(%q): %v", s, err)
			continue
		}
		if got.String() != canonical {
			t.Errorf("Parse(%q) = %s, want the lower-case hyphenated form", s, got)
		}
	}
}

func TestParseRefuses(t *testing.T) {
	for _, s := range []string{
		"", " ", canonical + " ", " " + canonical, canonical[:35], canonical + "0",
		"550e8400-e29b-41d4-a716-44665544000g", "550e8400e29b41d4a71644665544000",
		"urn:uuid:" + canonical[:35], "550e8400_e29b_41d4_a716_446655440000",
	} {
		if _, err := Parse(s); err == nil {
			t.Errorf("Parse(%q) accepted", s)
		}
	}
}

func TestParseStringRoundTrip(t *testing.T) {
	prop := func(b [16]byte) bool {
		var i ID
		copy(i.u[:], b[:])
		back, err := Parse(i.String())
		return err == nil && back == i && back.String() == strings.ToLower(back.String()) && len(i.String()) == 36 && len(i.Hex()) == 32
	}
	if err := quick.Check(prop, nil); err != nil {
		t.Fatal(err)
	}
}

func TestZero(t *testing.T) {
	var z ID
	if !z.IsZero() || z.String() != "00000000-0000-0000-0000-000000000000" {
		t.Fatalf("zero: %v %s", z.IsZero(), z)
	}
	p, err := Parse(z.String())
	if err != nil || !p.IsZero() {
		t.Fatalf("Parse of the nil UUID: %v %v", p, err)
	}
}

func TestJSONIsTheOneForm(t *testing.T) {
	var i ID
	if err := json.Unmarshal([]byte(`"`+strings.ToUpper(canonical)+`"`), &i); err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(i)
	if err != nil || string(b) != `"`+canonical+`"` {
		t.Fatalf("marshal = %s, %v", b, err)
	}
	for _, bad := range []string{`""`, `"x"`, `1`, `null1`} {
		var j ID
		if err := json.Unmarshal([]byte(bad), &j); err == nil {
			t.Errorf("unmarshal %s accepted as %s", bad, j)
		}
	}
}

func TestSequenceIsDistinctAndNeverZero(t *testing.T) {
	var s Sequence
	seen := map[ID]bool{}
	for k := 0; k < 1000; k++ {
		v := s.New()
		if v.IsZero() || seen[v] {
			t.Fatalf("sequence repeated or zero at %d: %s", k, v)
		}
		seen[v] = true
		if back, err := Parse(v.String()); err != nil || back != v {
			t.Fatalf("sequence value %s does not round-trip", v)
		}
	}
	if got := Nth(1).String(); got != "00000000-0000-4000-8000-000000000001" {
		t.Fatalf("Nth(1) = %s", got)
	}
	if !Nth(0).IsZero() {
		t.Fatal("Nth(0) is not zero")
	}
}

func TestRandomIsDistinct(t *testing.T) {
	src := Random()
	a, b := src.New(), src.New()
	if a == b || a.IsZero() || b.IsZero() {
		t.Fatalf("random source repeated: %s %s", a, b)
	}
}
