package db

import (
	"encoding/json"
	"fmt"
)

// JSON is raw JSON stored as TEXT (never a BLOB), NULL for nil. It is checked
// valid in both directions.
type JSON json.RawMessage

// Scan reads TEXT (or bytes) holding valid JSON, or NULL.
func (j *JSON) Scan(src any) error {
	if j == nil {
		return fmt.Errorf("db.JSON: nil receiver")
	}
	var value []byte
	switch v := src.(type) {
	case nil:
		*j = nil
		return nil
	case string:
		value = []byte(v)
	case []byte:
		value = v
	default:
		return fmt.Errorf("db.JSON: unsupported source %T", src)
	}
	if !json.Valid(value) {
		return fmt.Errorf("db.JSON: invalid JSON")
	}
	*j = append(JSON(nil), value...)
	return nil
}

// Encode is the TEXT bound: a string, or nil for nil. Invalid JSON is an error.
func (j JSON) Encode() (any, error) {
	if j == nil {
		return nil, nil
	}
	if !json.Valid(j) {
		return nil, fmt.Errorf("db.JSON: invalid JSON")
	}
	return string(j), nil
}

// MarshalJSON writes the raw value, null for nil.
func (j JSON) MarshalJSON() ([]byte, error) {
	if j == nil {
		return []byte("null"), nil
	}
	if !json.Valid(j) {
		return nil, fmt.Errorf("db.JSON: invalid JSON")
	}
	return append([]byte(nil), j...), nil
}

// UnmarshalJSON keeps the raw value.
func (j *JSON) UnmarshalJSON(value []byte) error {
	if j == nil {
		return fmt.Errorf("db.JSON: nil receiver")
	}
	if !json.Valid(value) {
		return fmt.Errorf("db.JSON: invalid JSON")
	}
	*j = append((*j)[:0], value...)
	return nil
}
