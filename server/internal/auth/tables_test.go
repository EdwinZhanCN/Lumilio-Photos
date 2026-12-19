package auth

import (
	"testing"

	"lumilio.dev/server/internal/kernel/table/tabletest"
)

// Every machine this package owns is compared with its file, cell by cell:
// the states, the events, and for each cell the next states and whether it
// refuses (DESIGN 5.3).
func TestTablesConformToMachineFiles(t *testing.T) {
	tabletest.Conform(t, AcctTable)
	tabletest.Conform(t, TokTable)
	tabletest.Conform(t, SecTable)
	tabletest.Conform(t, EnrollTable)
	tabletest.Conform(t, RecTable)
	tabletest.Conform(t, FacTable)
	tabletest.Conform(t, RateTable)
	tabletest.Conform(t, ChalTable)
	tabletest.Conform(t, PkTable)
}
