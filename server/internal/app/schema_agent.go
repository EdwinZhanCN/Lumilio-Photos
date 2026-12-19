package app

import agentstore "lumilio.dev/server/internal/agent/store"

// Registered by agent-core, the unit that owns this store (amendment 437, DESIGN
// 4.2); app-core imports no unit's store. Its batch is 20 (the manifest), after
// the schemas of auth-core, asset-core, album and music-core, whose tables it
// references, follows or composes in the commit of an effect.
func init() {
	RegisterSchema(20, "agent", agentstore.Schema)
}
