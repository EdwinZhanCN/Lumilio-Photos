// Package store is the store of the album unit: the schema of its two tables
// and the only writer of them (DESIGN 6.3). Albums is the type whose functions
// read and write albums and album_assets; every function of a table of owners
// takes an owner.Scope first (INV-07), but for OwnerOf, the one unscoped read of
// albums, which the request path needs to answer 404 before 403 as the old
// routes did (the third recorded unscoped owner read, DESIGN 6.3 and amendment
// 461; the album's counterpart of asset/store.Assets.OwnerOf).
//
// Three steps of the old service ran in a transaction of other units' tables
// and are written here (followers.tsv): the species predictions an album
// command takes away from the Assets that leave their last bio album
// (species/store.ClearPredictions, amendment 459), the stage requests of a
// BioCLIP enrichment (pipeline/store.RequestStages) and the copy of an Asset's
// memberships onto the Asset that inherits them (CopyMemberships).
//
// The administrator's user list that counts albums is ListUsers (amendment
// 456): a read over users, avatars, assets and albums, in one snapshot.
package store

import _ "embed"

// Schema is the schema.sql of this store, handed to catalog.Open after the
// schemas of auth-core (users), asset-core (assets and the view of their
// present files), pipeline-core (whose stage rows a request writes) and species
// (the predictions a command clears), whose tables it references or names.
//
//go:embed schema.sql
var Schema string
