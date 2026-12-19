package app

import (
	"testing"
)

// Amendment 437: the schema of stack is registered at its batch (DESIGN 3.1)
// with its tables, and the wiring is the unit's own.
func TestStackSchemaRegisteredAtItsBatch(t *testing.T) {
	requireSchema(t, "stack", 12, "asset_stacks", "asset_stack_members")
	found := false
	for _, w := range sortedWirings() {
		if w.Unit == "stack" {
			found = w.Batch == 12
		}
	}
	if !found {
		t.Error("stack is not wired at batch 12")
	}
}
