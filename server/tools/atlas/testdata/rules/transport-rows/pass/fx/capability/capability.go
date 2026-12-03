package capability

import "fx/catalog/repo"

// Item is the capability's own type.
type Item struct{ Name string }

// Read maps a row in the capability.
func Read(queries *repo.Queries) Item {
	_ = queries
	return toItem(repo.Row{})
}

func toItem(row repo.Row) Item { return Item{Name: row.Name} }
