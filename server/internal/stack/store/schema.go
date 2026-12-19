// Package store is the store of the stack unit: the schema of its two tables
// and the only writer of them (DESIGN 5.4, 6.3). Stacks is the only Go writer
// of asset_stacks and asset_stack_members (machine asset-stack); every
// transition is one write transaction of the form load, decide (a pure
// function of internal/stack, through its table), apply, and every change of a
// membership goes through applyMembers, which advances the owner's event
// source revision in the same transaction (INV-22, amendment 303). Every
// function takes an owner.Scope first (INV-07).
//
// The event member-purged is the follower asset_stacks_follow_member_delete of
// this schema, run by the database whichever store purges the media item.
package store

import _ "embed"

// Schema is the schema.sql of this store, handed to catalog.Open after the
// schemas of auth-core (users), storage-core (repositories) and asset-core
// (assets, media_items, media_item_assets) and event-core, whose tables it
// references and whose invalidation it calls.
//
//go:embed schema.sql
var Schema string
