package cloud

import "fx/catalog/repo"

// Render maps a generated row.
func Render(row repo.Row) string { return row.Name }
