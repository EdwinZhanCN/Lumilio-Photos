// Package store is the store of the music unit: the schema of its tables and
// the only writers of them (DESIGN 5.4, 6.3). Every function takes an
// owner.Scope first (INV-07) and returns a db.Read or db.Write; the
// transitions of the machines music-track-designation and
// music-playback-session are each one write transaction of the form load,
// decide (a pure function of internal/music, through its table), apply.
// SyncTrack is the extracted-metadata half of the one command that writes an
// Asset's facts, which pipeline/compose.ApplyMetadata calls (INV-59).
package store

import _ "embed"

// Schema is the schema.sql of this store, handed to catalog.Open after the
// schemas of auth-core (users) and asset-core (assets), whose tables it
// references and follows.
//
//go:embed schema.sql
var Schema string
