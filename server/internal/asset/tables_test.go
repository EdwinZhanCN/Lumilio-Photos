package asset

import (
	"testing"

	"lumilio.dev/server/internal/kernel/table/tabletest"
)

func TestLifecycleTableConformsToMachineFile(t *testing.T) { tabletest.Conform(t, LifecycleTable) }

func TestEntryTableConformsToMachineFile(t *testing.T) { tabletest.Conform(t, EntryTable) }

// Every cell of both tables is read through Step with nothing guessed: a pair
// outside the table is refused, and no cell of a state that does not exist
// leads anywhere.
func TestTablesRefuseUnknownPairs(t *testing.T) {
	if outs, err := EntryTable.Step("nope", EntryOnA1FileAppeared); len(outs) != 0 || err == nil {
		t.Errorf("unknown entry state: %v, %v", outs, err)
	}
	if outs, err := LifecycleTable.Step(LifecycleActive, "nope"); len(outs) != 0 || err == nil {
		t.Errorf("unknown lifecycle event: %v, %v", outs, err)
	}
}
