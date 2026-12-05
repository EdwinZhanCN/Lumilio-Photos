package app

import (
	"fx/capability"
	"fx/repo"
)

// Wire builds the service from the catalog handles; naming a handle and
// calling a method that runs no SQL is wiring.
func Wire(reader *repo.Reader) (*capability.Service, string) {
	return capability.New(repo.New(), reader), reader.Name()
}
