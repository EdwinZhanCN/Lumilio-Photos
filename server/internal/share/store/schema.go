// Package store is the store of the share unit: the schema of share_links and
// its only writer (DESIGN 5.4, 6.3). Links is the only Go writer of
// share_links (machine share-link); each transition is one write transaction
// of the form load, decide (a pure function of internal/share, through its
// table), apply, and the state it decides from is derived from the row and the
// transaction's instant, never read from a column.
//
// The event no Go caller of this package raises is the follower of this schema
// (6.3 rule A, amendments 231, 332): the trigger share_links_follow_asset_delete
// deletes the links whose snapshot names a purged Asset, whichever store
// deletes the Asset. Its cells are tested in this package's storage tests
// through assetstoretest (amendment 302).
//
// Every row has an owner, so every function takes an owner.Scope first and
// only an Of scope sees a row (INV-07): the old queries were all scoped to the
// concrete user. The public operations find a link by the hash of its token,
// which is the owner's secret, and take no scope.
package store

import _ "embed"

// Schema is the schema.sql of this store, handed to catalog.Open after the
// schemas of auth-core (users) and asset-core (assets), whose tables it
// references and follows.
//
//go:embed schema.sql
var Schema string
