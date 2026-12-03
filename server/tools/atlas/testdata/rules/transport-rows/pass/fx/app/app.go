package app

import (
	"fx/capability"
	"fx/catalog"
)

// Wire passes the handle on without naming its type.
func Wire(database *catalog.DB) capability.Item { return capability.Read(database.Queries) }
