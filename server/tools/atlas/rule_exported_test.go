package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// The exported-types measure counts each exported declaration that names a
// listed type once, finds the type through containers, signatures, and type
// arguments, and skips the excepted query handle and unexported names.
func TestExportedTypesMeasureNamesEachDeclaration(t *testing.T) {
	a := loadFixture(t, filepath.Join("testdata", "rules", "capability-rows", "violation"))
	rule := a.rule("capability-rows")
	got := a.exportedMentions(a.exportedTypesMatcher(*rule, false), "fx/cap")
	want := "Default, Get, Mapper, Paged, Reader.Find, Service.List, Service.Rows"
	if strings.Join(got, ", ") != want {
		t.Fatalf("mentions of fx/cap:\n got: %s\nwant: %s", strings.Join(got, ", "), want)
	}
	if measured, ok := a.budgetMeasure(*rule, "fx/cap"); !ok || measured != 7 {
		t.Fatalf("measure of fx/cap = %d, %v; want 7", measured, ok)
	}
}

// A leaf_imports finding names the chain that leaves the leaf's group.
func TestLeafImportsFindingNamesTheEscape(t *testing.T) {
	a := loadFixture(t, filepath.Join("testdata", "rules", "catalog-repo-leaves", "violation"))
	findings := a.Findings["catalog-repo-leaves"]
	if len(findings) != 1 || !strings.Contains(findings[0].Message, "fx/owner/rich -> fx/other/x") {
		t.Fatalf("want one finding through fx/owner/rich -> fx/other/x, got %+v", findings)
	}
	if !a.leafImportAccepted("fx/catalog/repo", "fx/owner/marker") || a.leafImportAccepted("fx/owner", "fx/owner/vocab") {
		t.Fatal("a leaf import is accepted only from a package the rule scopes")
	}
}
