package store

import (
	"errors"
	"fmt"
	"time"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
)

func noRows(err error) bool { return errors.Is(err, db.ErrNoRows) }

func parseID(s string) (id.ID, error) {
	v, err := id.Parse(s)
	if err != nil {
		return id.ID{}, fmt.Errorf("scan store: bad identifier %q: %w", s, err)
	}
	return v, nil
}

// micros is an instant bound as INTEGER microseconds UTC.
func micros(t time.Time) db.Time { return db.TimeOf(t) }
