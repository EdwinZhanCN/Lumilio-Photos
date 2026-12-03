package cap

import (
	"fx/catalog/repo"
)

// Item is the capability's own type.
type Item struct{ ID string }

// Page is a generic page.
type Page[T any] struct{ Items []T }

// Get exposes a row.
func Get() repo.Row { return repo.Row{} }

// Paged exposes rows through a type argument.
func Paged() Page[repo.Row] { return Page[repo.Row]{} }

// Handle takes the query handle, which does not count.
func Handle(*repo.Queries) {}

// Service holds the handle, which does not count, and exposes rows.
type Service struct {
	Q      *repo.Queries
	Rows   []repo.Row
	hidden repo.Row
}

// List exposes rows.
func (s Service) List() ([]repo.Row, error) { return append(s.Rows, s.hidden), nil }

// Count exposes none.
func (Service) Count() int { return 0 }

// Reader exposes a generated parameter set in one method.
type Reader interface {
	Find(repo.Params) error
	Plain()
}

// Mapper is a function type over rows.
type Mapper func(repo.Row) Item

// Default is a package variable of rows.
var Default = map[string]repo.Row{}

func unexported(repo.Row) {}

var _ = unexported
