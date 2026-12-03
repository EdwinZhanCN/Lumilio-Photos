package catalog

import "fx/catalog/repo"

// DB is the catalog handle.
type DB struct{ Queries *repo.Queries }
