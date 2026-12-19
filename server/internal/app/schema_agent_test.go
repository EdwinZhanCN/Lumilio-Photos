package app

import "testing"

// Amendment 437: agent's schema is registered at its batch (DESIGN 3.1) with its
// six tables.
func TestAgentCoreSchemaRegisteredAtItsBatch(t *testing.T) {
	requireSchema(t, "agent", 20, "agent_threads", "agent_runs", "agent_checkpoints", "agent_pending_effects", "agent_pins", "agent_refs")
}
