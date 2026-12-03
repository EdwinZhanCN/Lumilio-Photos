package cap

import (
	"fx/catalog/repo"
)

// Get exposes a row.
func Get() repo.Row { return repo.Row{} }

// Service exposes rows in one method.
type Service struct{ Q repo.Querier }

// List exposes rows.
func (s Service) List() ([]repo.Row, error) { return nil, nil }
