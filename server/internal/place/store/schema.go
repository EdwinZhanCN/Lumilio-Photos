// Package store is the store of the place unit: the schema of its tables and
// the only writers of them (DESIGN 5.4, 6.3). Every function on a table with
// an owner_id column takes an owner.Scope first (INV-07) and returns a db.Read
// or db.Write, or takes the caller's db.Tx for a composition; the transitions
// of the machines location-cluster-geocode, location-projection and
// location-resolution-pipeline are each one write transaction of the form
// load, decide (a pure function of internal/place, through its table), apply.
// Clusters is the only writer of location_clusters and its members,
// Projection of location_projection_state and its receipt scopes, Resolution
// of location_resolution_pipeline_state, Geocoding of place_geocoding and
// Cache of reverse_geocode_cache.
package store

import _ "embed"

// Schema is the schema.sql of this store, handed to catalog.Open after the
// schemas of auth-core (users), storage-core (repositories), receipt
// (catalog_operation_receipts) and asset-core (assets, repository_entries),
// whose tables it references and follows.
//
//go:embed schema.sql
var Schema string
