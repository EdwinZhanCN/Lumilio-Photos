//go:build release

package app

import (
	"bytes"
	"testing"

	"lumilio.dev/server/internal/httpapi"
)

// TestBindComplete binds every wired operation against the contract: with the
// tag release a contract operation that nothing registers stops startup
// (DESIGN 9.1). The parity gate runs it; `task check` does not while units are
// missing. It runs the real registry of wirings.
func TestBindComplete(t *testing.T) {
	s := startServer(t, t.TempDir())
	s.awaitReady()
	if err := s.stop(); err != nil {
		t.Fatal(err)
	}
}

// TestSpecIsTheContract registers every operation the generation wires,
// finishes and exports the document, and holds it equal to the embedded
// contract byte for byte: the paths order and the document as one file, which
// TestRegisteredIsTheContract cannot see before every unit is built (DESIGN
// 9.1, amendment 483). The parity gate runs it with TestBindComplete.
func TestSpecIsTheContract(t *testing.T) {
	api := httpapi.NewSpecAPI()
	for _, r := range wiredRegistrations(t) {
		r.register(api)
	}
	if err := api.Err(); err != nil {
		t.Fatalf("a registration was refused: %v", err)
	}
	if err := httpapi.Finish(api); err != nil {
		t.Fatalf("Finish: %v", err)
	}
	exported, err := httpapi.Export(api)
	if err != nil {
		t.Fatalf("Export: %v", err)
	}
	if want := httpapi.ContractDocument(); !bytes.Equal(exported, want) {
		t.Errorf("the exported document is not internal/httpapi/openapi.json (%d bytes, want %d):\n%s",
			len(exported), len(want), firstDifference(exported, want))
	}
}
