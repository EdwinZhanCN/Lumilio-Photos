package app

import (
	"fx/capability"
	"fx/catalog/repo"
)

// Wire names the query set.
func Wire(queries *repo.Queries) capability.Item { return capability.Read(queries) }
