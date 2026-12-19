package agent

import (
	"testing"

	"lumilio.dev/server/internal/kernel/table/tabletest"
)

// The eleven state tables are compared with their machine files cell by cell
// (DESIGN 5.3).
func TestTablesConformToMachineFiles(t *testing.T) {
	t.Run("agent-chat-stream", func(t *testing.T) { tabletest.Conform(t, StreamTable) })
	t.Run("agent-checkpoint", func(t *testing.T) { tabletest.Conform(t, CheckpointTable) })
	t.Run("agent-conversation", func(t *testing.T) { tabletest.Conform(t, ConversationTable) })
	t.Run("agent-pending-effect", func(t *testing.T) { tabletest.Conform(t, EffectTable) })
	t.Run("agent-pin-mode", func(t *testing.T) { tabletest.Conform(t, PinTable) })
	t.Run("agent-ref", func(t *testing.T) { tabletest.Conform(t, RefTable) })
	t.Run("agent-run", func(t *testing.T) { tabletest.Conform(t, RunTable) })
	t.Run("agent-run-activation", func(t *testing.T) { tabletest.Conform(t, ActivationTable) })
	t.Run("agent-run-registry", func(t *testing.T) { tabletest.Conform(t, RegistryTable) })
	t.Run("agent-thread-mode", func(t *testing.T) { tabletest.Conform(t, ModeTable) })
	t.Run("agent-thread-status", func(t *testing.T) { tabletest.Conform(t, ThreadTable) })
}
