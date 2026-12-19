package storage

import (
	"testing"

	"lumilio.dev/server/internal/kernel/table/tabletest"
)

// Every machine this package owns is compared with its file, cell by cell:
// the states, the events, and for each cell the next states and whether it
// refuses (DESIGN 5.3).
func TestTablesConformToMachineFiles(t *testing.T) {
	tabletest.Conform(t, DefaultStorageTable)
	tabletest.Conform(t, HostActionTable)
	tabletest.Conform(t, AuditTable)
	tabletest.Conform(t, OperationTable)
	tabletest.Conform(t, ActivityTable)
	tabletest.Conform(t, AdmissionTable)
	tabletest.Conform(t, CandidateTable)
	tabletest.Conform(t, ReachabilityTable)
	tabletest.Conform(t, RoleTable)
	tabletest.Conform(t, LocationKindTable)
	tabletest.Conform(t, LocationStatusTable)
	tabletest.Conform(t, RuntimeTable)
}
