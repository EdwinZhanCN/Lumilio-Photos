package store

import (
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
)

// CreateAt is `create` for a commit id the test names, so a create can be
// asked of an id that already has a row.
func CreateAt(cid id.ID, n New) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) { return struct{}{}, insert(tx, cid, n) }
}
