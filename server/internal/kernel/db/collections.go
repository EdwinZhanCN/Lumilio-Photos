package db

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"

	"lumilio.dev/server/internal/kernel/id"
)

// IDs is a list of identifiers stored as a TEXT JSON array of their one
// lower-case form. A nil list encodes as "[]" (the old UUIDs did); NULL scans
// as nil.
type IDs []id.ID

// Scan reads a JSON array of identifiers, or NULL.
func (u *IDs) Scan(src any) error {
	if u == nil {
		return fmt.Errorf("db.IDs: nil receiver")
	}
	value, err := jsonSource(src)
	if err != nil {
		return fmt.Errorf("db.IDs: %w", err)
	}
	if value == nil {
		*u = nil
		return nil
	}
	var out IDs
	if err := json.Unmarshal(value, &out); err != nil {
		return fmt.Errorf("db.IDs: decode: %w", err)
	}
	*u = out
	return nil
}

// Encode is the TEXT bound: a JSON array.
func (u IDs) Encode() (any, error) {
	if u == nil {
		return "[]", nil
	}
	value, err := json.Marshal([]id.ID(u))
	if err != nil {
		return nil, fmt.Errorf("db.IDs: encode: %w", err)
	}
	return string(value), nil
}

// IDsParam encodes a non-empty list for a SQLite JSON1 query parameter. An
// empty list returns nil, so an optional filter is disabled instead of
// matching no rows.
func IDsParam(values []id.ID) *string { return listParam(values) }

// Strings is a list of strings stored as a TEXT JSON array. A nil list
// encodes as "[]"; NULL scans as nil.
type Strings []string

// Scan reads a JSON array of strings, or NULL.
func (s *Strings) Scan(src any) error {
	if s == nil {
		return fmt.Errorf("db.Strings: nil receiver")
	}
	value, err := jsonSource(src)
	if err != nil {
		return fmt.Errorf("db.Strings: %w", err)
	}
	if value == nil {
		*s = nil
		return nil
	}
	var out Strings
	if err := json.Unmarshal(value, &out); err != nil {
		return fmt.Errorf("db.Strings: decode: %w", err)
	}
	*s = out
	return nil
}

// Encode is the TEXT bound: a JSON array.
func (s Strings) Encode() (any, error) {
	if s == nil {
		return "[]", nil
	}
	value, err := json.Marshal([]string(s))
	if err != nil {
		return nil, fmt.Errorf("db.Strings: encode: %w", err)
	}
	return string(value), nil
}

// StringsParam is IDsParam for strings.
func StringsParam(values []string) *string { return listParam(values) }

// IntegersParam is IDsParam for integers (json_each over a list of numbers).
func IntegersParam[T ~int | ~int32 | ~int64](values []T) *string { return listParam(values) }

func listParam[T any](values []T) *string {
	if len(values) == 0 {
		return nil
	}
	encoded, err := json.Marshal(values)
	if err != nil {
		// Only ids, strings and integers reach here; none can fail to encode.
		panic(fmt.Sprintf("db: list parameter: %v", err))
	}
	text := string(encoded)
	return &text
}

// Vector is a list of float32 stored as a BLOB of little-endian float32
// values. NULL is nil; an empty non-nil vector is a zero-length BLOB.
type Vector []float32

// Scan reads a BLOB whose length is a multiple of 4, or NULL.
func (v *Vector) Scan(src any) error {
	if v == nil {
		return fmt.Errorf("db.Vector: nil receiver")
	}
	if src == nil {
		*v = nil
		return nil
	}
	value, ok := src.([]byte)
	if !ok {
		return fmt.Errorf("db.Vector: unsupported source %T", src)
	}
	if len(value)%4 != 0 {
		return fmt.Errorf("db.Vector: BLOB length %d is not divisible by 4", len(value))
	}
	out := make(Vector, len(value)/4)
	for i := range out {
		out[i] = math.Float32frombits(binary.LittleEndian.Uint32(value[i*4:]))
	}
	*v = out
	return nil
}

// Encode is the BLOB bound: []byte, or nil for nil.
func (v Vector) Encode() (any, error) {
	if v == nil {
		return nil, nil
	}
	value := make([]byte, len(v)*4)
	for i, f := range v {
		binary.LittleEndian.PutUint32(value[i*4:], math.Float32bits(f))
	}
	return value, nil
}

func jsonSource(src any) ([]byte, error) {
	switch s := src.(type) {
	case nil:
		return nil, nil
	case string:
		return []byte(s), nil
	case []byte:
		return s, nil
	default:
		return nil, fmt.Errorf("unsupported source %T", src)
	}
}
