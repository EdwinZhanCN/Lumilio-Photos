package app

import pipelinestore "lumilio.dev/server/internal/pipeline/store"

// Registered by pipeline-core, the unit that owns this store (amendment 437,
// DESIGN 4.2); app-core imports no unit's store.
func init() {
	RegisterSchema(11, "pipeline", pipelinestore.Schema)
}
