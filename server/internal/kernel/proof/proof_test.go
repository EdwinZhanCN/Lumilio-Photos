package proof

import (
	"testing"

	"lumilio.dev/server/internal/kernel/id"
)

func TestZeroProofsAreInvalidAndCoverNothing(t *testing.T) {
	var a Absence
	var u Unavailable
	var d Admission
	r := id.Nth(1)
	if a.Valid() || u.Valid() || d.Valid() {
		t.Fatal("a zero proof is valid")
	}
	if a.Covers(r, "x", false) || a.Covers(r, "x", true) || a.Covers(id.ID{}, "", false) || u.Covers(r) || u.Covers(id.ID{}) || d.Covers(r) || d.Covers(id.ID{}) {
		t.Fatal("a zero proof covers a subject")
	}
}

func TestMintedProofsNameTheirSubject(t *testing.T) {
	r1, r2 := id.Nth(1), id.Nth(2)
	a := MintAbsence(r1, "2024/a.jpg", false)
	if !a.Valid() || a.Repository() != r1 || a.Path() != "2024/a.jpg" {
		t.Fatalf("absence: %+v", a)
	}
	if !a.Covers(r1, "2024/a.jpg", false) || a.Covers(r2, "2024/a.jpg", false) || a.Covers(r1, "2024/b.jpg", false) {
		t.Fatal("absence covers another subject")
	}
	u := MintUnavailable(r1)
	if !u.Valid() || u.Repository() != r1 || !u.Covers(r1) || u.Covers(r2) {
		t.Fatalf("unavailable: %+v", u)
	}
	d := MintAdmission(r1, 3)
	if !d.Valid() || d.Repository() != r1 || d.Generation() != 3 || !d.Covers(r1) || d.Covers(r2) {
		t.Fatalf("admission: %+v", d)
	}
	if MintAdmission(r1, 3) != d || MintAdmission(r1, 4) == d {
		t.Fatal("admissions compare by subject and generation")
	}
}

func TestAbsenceCoverage(t *testing.T) {
	r1, r2 := id.Nth(1), id.Nth(2)
	file := MintAbsence(r1, "d/f", false)
	if file.Dir() || !file.Covers(r1, "d/f", false) || file.Covers(r1, "d/f", true) {
		t.Error("a file proof covers its own file only, not the other kind at its path")
	}
	for _, below := range []string{"d/f/x", "d/f/x/y"} {
		if file.Covers(r1, below, false) || file.Covers(r1, below, true) {
			t.Errorf("a file proof covers %s", below)
		}
	}
	dir := MintAbsence(r1, "d", true)
	if !dir.Dir() || !dir.Covers(r1, "d", true) {
		t.Error("a directory proof covers its own directory")
	}
	if dir.Covers(r1, "d", false) {
		t.Error("a directory proof covers the file kind at its own path")
	}
	for _, p := range []string{"d/x", "d/x/y"} {
		for _, k := range []bool{false, true} {
			if !dir.Covers(r1, p, k) {
				t.Errorf("a directory proof does not cover %s (dir=%v)", p, k)
			}
		}
	}
	for _, p := range []string{"dx", "dx/y", "e", "", "D/x"} {
		if dir.Covers(r1, p, false) || dir.Covers(r1, p, true) {
			t.Errorf("a directory proof covers %q", p)
		}
	}
	if dir.Covers(r2, "d", true) || dir.Covers(r2, "d/x", false) || file.Covers(r2, "d/f", false) {
		t.Error("a proof covers another Repository")
	}
}

func TestMintRefusesNoSubject(t *testing.T) {
	for name, f := range map[string]func(){
		"absence zero repo": func() { MintAbsence(id.ID{}, "x", false) },
		"absence no path":   func() { MintAbsence(id.Nth(1), "", true) },
		"unavailable":       func() { MintUnavailable(id.ID{}) },
		"admission":         func() { MintAdmission(id.ID{}, 1) },
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s: no panic", name)
				}
			}()
			f()
		}()
	}
}
