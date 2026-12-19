package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestContractEnumCoverageReportsMissingCopy(t *testing.T) {
	root := t.TempDir()
	write := func(relative, content string) {
		path := filepath.Join(root, filepath.FromSlash(relative))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(contractPath, `{"components":{"schemas":{
		"Scan":{"properties":{"status":{"type":"string","enum":["queued","walking"]}}},
		"View":{"properties":{"actions":{"type":"array","items":{"type":"string","enum":["verify","rename"]}}}}
	}}}`)
	write("client/scan.ts", "const LABELS = {\n  queued: () => t('a'),\n};\n")
	write("client/view.ts", "switch (action) {\n  case \"verify\":\n  case \"rename\":\n}\n")
	got, err := contractEnumViolations(root, []vocabulary{
		{Name: "scan status", Schema: "Scan", Property: "status", Copies: []copyTarget{{File: "client/scan.ts", Literal: recordKey}}},
		{Name: "action", Schema: "View", Property: "actions", Items: true, Copies: []copyTarget{{File: "client/view.ts", Literal: switchCase}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{`scan status "walking" has no copy in client/scan.ts`}
	if len(got) != len(want) || got[0] != want[0] {
		t.Fatalf("violations = %q, want %q", got, want)
	}
	if _, err := contractEnumViolations(root, []vocabulary{{Name: "gone", Schema: "Scan", Property: "mode"}}); err == nil {
		t.Fatal("a vocabulary the contract does not declare was accepted")
	}
}
