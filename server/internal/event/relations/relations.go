// Package relations holds event-svc's relation read over tables that
// internal/event/compose's unit is not built after: the albums of an Event
// (DESIGN 6.3 rule B, amendment 548).
package relations

import (
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/owner"
)

// AlbumCount is one album of an Event and the number of distinct members of
// the Event that it holds an Asset of.
type AlbumCount struct {
	Album, Media int64
}

// EventAlbums is the albums of the owner that hold an Asset of a member of the
// event ev, each with its distinct members, by album id, in one statement
// (legacy: ForEvent, relations.go:68-76).
func EventAlbums(user owner.UserID, ev string) db.Read[[]AlbumCount] {
	return func(q db.Query) ([]AlbumCount, error) {
		rows, err := eventAlbums(q, eventAlbumsParams{EventID: ev, OwnerID: int64(user)})
		if err != nil {
			return nil, err
		}
		out := make([]AlbumCount, 0, len(rows))
		for _, r := range rows {
			out = append(out, AlbumCount{Album: r.AlbumID, Media: r.MediaCount})
		}
		return out, nil
	}
}
