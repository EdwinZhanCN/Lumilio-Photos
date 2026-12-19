// Package store is the store of the upload unit: the schema of
// repository_staging_commits, its only writer (StagingCommits, machine
// repository-staging-commit), the read that keeps a staged file from the
// sweeps (PendingStagingPaths) and the read that gives an accepted upload its
// status (OperationStatuses, upload-operation-status).
//
// Each transition of a staging commit is one write transaction of the form
// load, derive the state from the row, ask the table through upload.Take,
// write. The upload commit creates the row and its ingest receipt in one
// transaction (followers.tsv, ingest/upload/service.go:254). Files are never
// touched here: the moves and the quarantine are the callers' steps.
package store

import _ "embed"

// Schema is the schema.sql of this store, handed to catalog.Open after the
// schemas of auth-core (users), storage-core (repositories) and asset-core
// (repository_entries, assets), whose tables it references.
//
//go:embed schema.sql
var Schema string
