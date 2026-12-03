package app

import (
	"fx/capability"
	"fx/repo"
)

// Wire builds the service, then checks the catalog itself twice.
func Wire(reader *repo.Reader) (*capability.Service, int) {
	queries := repo.New()
	return capability.New(queries, reader), queries.CountUsers() + reader.Query("SELECT COUNT(*) FROM users")
}
