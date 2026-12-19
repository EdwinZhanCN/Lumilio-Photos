package db

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"testing"
	"testing/quick"
	"time"

	"lumilio.dev/server/internal/kernel/id"
)

func TestErrNoRowsIsASentinel(t *testing.T) {
	if !errors.Is(errors.Join(errors.New("x"), ErrNoRows), ErrNoRows) {
		t.Fatal("errors.Is does not see ErrNoRows")
	}
}

func TestTimeOfIsUTCAndMicrosecond(t *testing.T) {
	loc := time.FixedZone("x", 5*3600+1800)
	in := time.Date(2024, 3, 4, 5, 6, 7, 123456789, loc)
	got := TimeOf(in)
	if !got.Valid || got.Location() != time.UTC || got.Nanosecond() != 123456000 || !got.Equal(in.Truncate(time.Microsecond)) {
		t.Fatalf("TimeOf = %v", got.Time)
	}
}

func TestTimeEncodeScanRoundTrip(t *testing.T) {
	prop := func(sec int32, nsec uint32) bool {
		in := time.Unix(int64(sec)+86400, int64(nsec%1_000_000_000))
		enc, err := TimeOf(in).Encode()
		if err != nil {
			return false
		}
		micros, ok := enc.(int64)
		if !ok {
			return false
		}
		var back Time
		if err := back.Scan(micros); err != nil {
			return false
		}
		return back.Valid && back.Location() == time.UTC && back.Equal(TimeOf(in).Time) && back.Nanosecond()%1000 == 0
	}
	if err := quick.Check(prop, nil); err != nil {
		t.Fatal(err)
	}
}

func TestTimeCells(t *testing.T) {
	if v, err := (Time{}).Encode(); v != nil || err != nil {
		t.Fatalf("invalid Time encodes %v, %v", v, err)
	}
	if _, err := TimeOf(time.Time{}).Encode(); err == nil {
		t.Fatal("a valid zero instant encoded")
	}
	if v, _ := TimeOf(time.UnixMicro(1_700_000_000_123_456)).Encode(); v != int64(1_700_000_000_123_456) {
		t.Fatalf("encode = %v", v)
	}
	for _, src := range []any{int64(5), "5", []byte("5")} {
		var tm Time
		if err := tm.Scan(src); err != nil || !tm.Valid || tm.UnixMicro() != 5 {
			t.Errorf("Scan(%T): %v %v", src, tm, err)
		}
	}
	tm := TimeOf(time.UnixMicro(99))
	if err := tm.Scan(nil); err != nil || tm.Valid || !tm.IsZero() {
		t.Fatalf("Scan(nil): %v %v", tm, err)
	}
	for _, bad := range []any{"x", "5x", []byte(""), 1.5, true, int(3)} {
		var tm Time
		if err := tm.Scan(bad); err == nil {
			t.Errorf("Scan(%#v) accepted", bad)
		}
	}
	var np *Time
	if np.Scan(int64(1)) == nil {
		t.Fatal("nil receiver accepted")
	}
}

func TestJSON(t *testing.T) {
	var j JSON
	if err := j.Scan(`{"a":[1,2]}`); err != nil || string(j) != `{"a":[1,2]}` {
		t.Fatalf("Scan string: %s %v", j, err)
	}
	if err := j.Scan([]byte(`7`)); err != nil || string(j) != `7` {
		t.Fatalf("Scan bytes: %s %v", j, err)
	}
	if err := j.Scan(nil); err != nil || j != nil {
		t.Fatalf("Scan nil: %v %v", j, err)
	}
	for _, bad := range []any{`{`, []byte(`nope`), int64(1), ``} {
		if err := j.Scan(bad); err == nil {
			t.Errorf("Scan(%#v) accepted", bad)
		}
	}
	if v, err := JSON(nil).Encode(); v != nil || err != nil {
		t.Fatalf("nil encodes %v %v", v, err)
	}
	v, err := JSON(`{"k":1}`).Encode()
	if s, ok := v.(string); err != nil || !ok || s != `{"k":1}` {
		t.Fatalf("encode = %#v %v (TEXT means a string, never bytes)", v, err)
	}
	if _, err := JSON(`{`).Encode(); err == nil {
		t.Fatal("invalid JSON encoded")
	}
	type wrap struct{ V JSON }
	b, err := json.Marshal(wrap{V: JSON(`[1]`)})
	if err != nil || string(b) != `{"V":[1]}` {
		t.Fatalf("marshal = %s %v", b, err)
	}
	b, _ = json.Marshal(wrap{})
	if string(b) != `{"V":null}` {
		t.Fatalf("marshal nil = %s", b)
	}
	var w wrap
	if err := json.Unmarshal([]byte(`{"V":{"x":true}}`), &w); err != nil || string(w.V) != `{"x":true}` {
		t.Fatalf("unmarshal = %s %v", w.V, err)
	}
}

func TestIDsRoundTripAndForm(t *testing.T) {
	prop := func(bs [][16]byte) bool {
		var in IDs
		for _, b := range bs {
			var i id.ID
			if err := i.UnmarshalText([]byte(hexOf(b))); err != nil {
				return false
			}
			in = append(in, i)
		}
		if in == nil {
			in = IDs{}
		}
		enc, err := in.Encode()
		if err != nil {
			return false
		}
		text, ok := enc.(string)
		if !ok {
			return false
		}
		var back IDs
		if err := back.Scan(text); err != nil {
			return false
		}
		var raw []string
		if err := json.Unmarshal([]byte(text), &raw); err != nil || len(raw) != len(in) {
			return false
		}
		for i := range raw {
			if raw[i] != in[i].String() {
				return false
			}
		}
		return slices.Equal([]id.ID(back), []id.ID(in))
	}
	if err := quick.Check(prop, nil); err != nil {
		t.Fatal(err)
	}
}

func hexOf(b [16]byte) string {
	const digits = "0123456789abcdef"
	out := make([]byte, 0, 32)
	for _, c := range b {
		out = append(out, digits[c>>4], digits[c&15])
	}
	return string(out)
}

func TestIDsCells(t *testing.T) {
	if v, _ := IDs(nil).Encode(); v != "[]" {
		t.Fatalf("nil encodes %v", v)
	}
	var u IDs
	if err := u.Scan(nil); err != nil || u != nil {
		t.Fatalf("Scan(nil) = %v %v", u, err)
	}
	if err := u.Scan([]byte(`["550E8400-E29B-41D4-A716-446655440000"]`)); err != nil || len(u) != 1 || u[0].String() != "550e8400-e29b-41d4-a716-446655440000" {
		t.Fatalf("Scan upper = %v %v", u, err)
	}
	for _, bad := range []any{`["nope"]`, `{}`, `[1]`, int64(1), `[""]`} {
		var x IDs
		if err := x.Scan(bad); err == nil {
			t.Errorf("Scan(%#v) accepted", bad)
		}
	}
}

func TestStringsRoundTrip(t *testing.T) {
	prop := func(in []string) bool {
		if in == nil {
			in = []string{}
		}
		enc, err := Strings(in).Encode()
		if err != nil {
			return false
		}
		var back Strings
		if err := back.Scan(enc); err != nil {
			return false
		}
		return slices.Equal([]string(back), in)
	}
	if err := quick.Check(prop, nil); err != nil {
		t.Fatal(err)
	}
	if v, _ := Strings(nil).Encode(); v != "[]" {
		t.Fatalf("nil encodes %v", v)
	}
	var s Strings
	if err := s.Scan(nil); err != nil || s != nil {
		t.Fatal("Scan(nil)")
	}
	if err := s.Scan(`[1]`); err == nil {
		t.Fatal("numbers scanned as strings")
	}
}

func TestListParams(t *testing.T) {
	if IDsParam(nil) != nil || StringsParam([]string{}) != nil || IntegersParam([]int64(nil)) != nil {
		t.Fatal("an empty list is a parameter")
	}
	if p := StringsParam([]string{"a", "b"}); p == nil || *p != `["a","b"]` {
		t.Fatalf("StringsParam = %v", p)
	}
	if p := IntegersParam([]int32{3, 1}); p == nil || *p != `[3,1]` {
		t.Fatalf("IntegersParam = %v", p)
	}
	if p := IDsParam([]id.ID{id.Nth(1)}); p == nil || *p != `["00000000-0000-4000-8000-000000000001"]` {
		t.Fatalf("IDsParam = %v", p)
	}
}

func TestVectorRoundTripKeepsEveryBit(t *testing.T) {
	prop := func(bits []uint32) bool {
		in := make(Vector, len(bits))
		for i, b := range bits {
			in[i] = math.Float32frombits(b) // NaNs and infinities included
		}
		enc, err := in.Encode()
		if err != nil {
			return false
		}
		blob, ok := enc.([]byte)
		if !ok || len(blob) != 4*len(bits) {
			return false
		}
		var back Vector
		if err := back.Scan(blob); err != nil || len(back) != len(in) {
			return false
		}
		for i := range in {
			if math.Float32bits(back[i]) != bits[i] {
				return false
			}
		}
		return true
	}
	if err := quick.Check(prop, nil); err != nil {
		t.Fatal(err)
	}
}

func TestVectorCells(t *testing.T) {
	if v, err := Vector(nil).Encode(); v != nil || err != nil {
		t.Fatalf("nil encodes %v %v", v, err)
	}
	got, _ := Vector{1}.Encode()
	if b, _ := got.([]byte); !bytes.Equal(b, []byte{0, 0, 0x80, 0x3f}) {
		t.Fatalf("1.0 encodes as % x, want little-endian", got)
	}
	var v Vector
	if err := v.Scan([]byte{1, 2, 3}); err == nil {
		t.Fatal("length 3 scanned")
	}
	if err := v.Scan("abcd"); err == nil {
		t.Fatal("text scanned")
	}
	if err := v.Scan(nil); err != nil || v != nil {
		t.Fatal("Scan(nil)")
	}
	if err := v.Scan([]byte{}); err != nil || v == nil || len(v) != 0 {
		t.Fatalf("empty blob = %#v %v", v, err)
	}
}

func TestNilReceivers(t *testing.T) {
	var u *IDs
	var s *Strings
	var v *Vector
	var j *JSON
	if u.Scan(nil) == nil || s.Scan(nil) == nil || v.Scan(nil) == nil || j.Scan(nil) == nil {
		t.Fatal("a nil receiver scanned")
	}
}
