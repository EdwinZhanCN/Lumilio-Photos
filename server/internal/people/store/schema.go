// Package store is the store of the people unit: the schema of its tables and
// the only writers of them (DESIGN 5.4, 6.3). Every function takes an
// owner.Scope first (INV-07) and returns a db.Read or db.Write; the
// transitions of the machines person-cluster and face-cluster-membership are
// each one write transaction of the form load, decide (a pure function of
// internal/people, through its table), apply. Clusters is the only writer of
// face_clusters, Members of face_cluster_members, Faces of face_results and
// face_items, RebuildFence of the one fence row.
package store

import _ "embed"

// Schema is the schema.sql of this store, handed to catalog.Open after the
// schemas of auth-core (users), storage-core (repositories) and asset-core
// (assets), whose tables it references and follows.
//
//go:embed schema.sql
var Schema string
