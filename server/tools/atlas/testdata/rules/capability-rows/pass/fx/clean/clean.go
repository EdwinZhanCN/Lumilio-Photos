package clean

import (
	"fx/catalog/repo"
)

// Item is the capability's own type.
type Item struct{ ID string }

// Service holds only the query handle.
type Service struct{ Q *repo.Queries }

// Item reads one Item.
func (s Service) Item(id string) (Item, error) {
	row, err := s.Q.Get(repo.Params{ID: id})
	return toItem(row), err
}

func toItem(row repo.Row) Item { return Item{ID: row.ID} }
