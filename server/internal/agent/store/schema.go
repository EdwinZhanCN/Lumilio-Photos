// Package store is the store of the agent unit: the schema of its six tables
// and the only writers of them (DESIGN 6.3). Threads, Runs, Checkpoints,
// Effects, Pins and Refs are the types whose functions read and write
// agent_threads, agent_runs, agent_checkpoints, agent_pending_effects,
// agent_pins and agent_refs; every function takes an owner.Scope first
// (INV-07) and returns a db.Read or db.Write. The transitions of the machines
// agent-thread-mode, agent-thread-status, agent-run, agent-run-activation,
// agent-checkpoint, agent-pending-effect, agent-pin-mode and agent-ref are each
// one write transaction of the form load, decide (a pure function of
// internal/agent, through its table), apply.
//
// Two of them cross units. The finish of a run is one transaction that settles
// the run, its thread, the thread's checkpoint, effects and refs (Runs.Finish,
// amendment 055). The commit of an effect applies its change in the tables of
// asset-core (likes, tags), album (albums and members) and music-core
// (playlists) in the transaction that writes its receipt (Effects.Commit;
// followers.tsv, amendment 232).
package store

import _ "embed"

// Schema is the schema.sql of this store, handed to catalog.Open after the
// schemas of auth-core (users) and asset-core (assets), whose tables it
// references and follows, and of album and music-core, whose stores its effect
// commit calls.
//
//go:embed schema.sql
var Schema string
