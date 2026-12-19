package compose

import (
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
)

// The reads of the Studio re-association (DESIGN 11, "Where MatchStudio runs"):
// reads of tables of a unit built before this one, each on a snapshot, touching
// no file.

// PresentByContent lists the present files of a Repository whose bound content
// has exactly this hash and size (asset/store Entries.PresentByContent).
func PresentByContent(repository id.ID, hash string, size int64) db.Read[[]assetstore.Entry] {
	return func(q db.Query) ([]assetstore.Entry, error) {
		return assetstore.Entries{}.PresentByContent(q, repository, hash, size)
	}
}

// LiveEntry is the pending_hash or present row at a path key, when there is one.
type LiveEntry struct {
	Entry assetstore.Entry
	Found bool
}

// LiveEntryByKey reads the live entry of a Repository at a path key.
func LiveEntryByKey(repository id.ID, pathKey string) db.Read[LiveEntry] {
	return func(q db.Query) (LiveEntry, error) {
		e, ok, err := assetstore.Entries{}.LiveByKey(q, repository, pathKey)
		return LiveEntry{Entry: e, Found: ok}, err
	}
}

// PendingHash reports whether any entry of the Repository waits for its hash.
func PendingHash(repository id.ID) db.Read[bool] {
	return func(q db.Query) (bool, error) {
		rows, err := assetstore.Entries{}.PendingHash(q, repository, 1)
		return len(rows) > 0, err
	}
}
