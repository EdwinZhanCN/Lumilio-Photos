package sidecar

import (
	"encoding/json"
	"fmt"
	"time"

	"lumilio.dev/server/internal/kernel/id"
)

// StudioEdit is what the catalog lists of an Asset's Studio record: that it
// holds an edit, in which Repository, and when it was saved.
type StudioEdit struct {
	Asset      id.ID
	Repository id.ID
	EditedAt   time.Time
}

// studioRecord is the part of a Studio record that says whether the photo is
// edited.
type studioRecord struct {
	Adjustments map[string]json.RawMessage `json:"adjustments"`
	Layers      []json.RawMessage          `json:"layers"`
	Canvas      json.RawMessage            `json:"canvas"`
	UpdatedAt   time.Time                  `json:"updated_at"`
}

// ReadStudioEdit reads a Studio record: when it was saved, and whether it
// changes the photo at all. A record saved after every change was reset has
// neutral adjustments, no layer and no canvas, and is no edit.
func ReadStudioEdit(data []byte) (savedAt time.Time, edited bool, err error) {
	var r studioRecord
	if err := json.Unmarshal(data, &r); err != nil {
		return time.Time{}, false, fmt.Errorf("%w: Studio record: %w", ErrFormat, err)
	}
	edited = len(r.Layers) > 0 || !neutral(r.Canvas)
	for _, v := range r.Adjustments {
		edited = edited || !neutral(v)
	}
	return r.UpdatedAt, edited, nil
}

// neutral is the value of an adjustment that changes nothing: zero, false or
// none.
func neutral(raw json.RawMessage) bool {
	if len(raw) == 0 {
		return true
	}
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return false
	}
	switch x := v.(type) {
	case nil:
		return true
	case bool:
		return !x
	case float64:
		return x == 0
	}
	return false
}
