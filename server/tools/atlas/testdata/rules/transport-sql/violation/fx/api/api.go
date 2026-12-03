package api

import "fx/repo"

// Handler queries the catalog itself.
func Handler(queries *repo.Queries) string { return queries.GetUser() }
