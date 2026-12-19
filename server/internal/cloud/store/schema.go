// Package store is the store of the cloud unit: the schema of its tables and
// the only writers of them (DESIGN 5.4, 6.3). Every transition of the
// persisted machines cloud-credential, cloud-import-run, cloud-sync-cursor
// and cloud-sync-file is one write transaction of the form load, decide (a
// pure function of internal/cloud, through its table), apply. The package
// level functions take a db.Tx or db.Query and run inside the caller's
// transaction, which is how cloud-svc composes them with the Repository's
// activity; the methods of the types return the same operations as db.Write
// and db.Read values.
package store

import _ "embed"

// Schema is the schema.sql of this store, handed to catalog.Open after the
// schemas of auth-core (users), storage-core (repositories) and asset-core
// (assets), whose tables it references.
//
//go:embed schema.sql
var Schema string
