package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"lumilio.dev/server/internal/cloud"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
)

// idParam is the text an identifier column holds.
func idParam(i id.ID) string { return i.String() }

// optID is a nullable identifier column: NULL for the zero id.
func optID(i id.ID) *string {
	if i.IsZero() {
		return nil
	}
	s := i.String()
	return &s
}

// optString is a nullable text column: NULL for the empty string.
func optString(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func parseID(s string) (id.ID, error) {
	v, err := id.Parse(s)
	if err != nil {
		return id.ID{}, fmt.Errorf("cloud store: bad identifier %q: %w", s, err)
	}
	return v, nil
}

func parseOptID(s *string) (id.ID, error) {
	if s == nil {
		return id.ID{}, nil
	}
	return parseID(*s)
}

func timeOf(t db.Time) time.Time {
	if !t.Valid {
		return time.Time{}
	}
	return t.Time
}

// encodeMap is a string map as the JSON object a column holds; nil is `{}`.
func encodeMap(m map[string]string) (string, error) {
	if len(m) == 0 {
		return "{}", nil
	}
	b, err := json.Marshal(m)
	if err != nil {
		return "", fmt.Errorf("encode cloud map: %w", err)
	}
	return string(b), nil
}

// decodeMap reads a stored string map; empty, invalid or empty-object JSON is
// nil (legacy: records.go publicStringMap).
func decodeMap(s string) map[string]string {
	if s == "" {
		return nil
	}
	var m map[string]string
	if err := json.Unmarshal([]byte(s), &m); err != nil || len(m) == 0 {
		return nil
	}
	return m
}

func seenBy(scope owner.Scope, o owner.UserID) error {
	if !scope.Sees(o) {
		return cloud.ErrAccessDenied
	}
	return nil
}

func noRows(err error) bool { return errors.Is(err, db.ErrNoRows) }
