package db

import (
	"fmt"
	"strconv"
	"time"
)

// Time is an instant stored as INTEGER microseconds since the epoch, UTC.
// NULL is the invalid Time. Build one with TimeOf.
type Time struct {
	time.Time
	Valid bool
}

// TimeOf converts t to UTC and truncates it to the microsecond. It is valid
// even for the zero instant, which Encode then refuses.
func TimeOf(t time.Time) Time {
	return Time{Time: t.UTC().Truncate(time.Microsecond), Valid: true}
}

// Scan reads INTEGER microseconds (an int64; text and bytes holding exactly
// an integer are accepted too) or NULL.
func (t *Time) Scan(src any) error {
	if t == nil {
		return fmt.Errorf("db.Time: nil receiver")
	}
	var micros int64
	switch v := src.(type) {
	case nil:
		*t = Time{}
		return nil
	case int64:
		micros = v
	case []byte:
		n, err := strconv.ParseInt(string(v), 10, 64)
		if err != nil {
			return fmt.Errorf("db.Time: scan bytes %q: %w", v, err)
		}
		micros = n
	case string:
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return fmt.Errorf("db.Time: scan string %q: %w", v, err)
		}
		micros = n
	default:
		return fmt.Errorf("db.Time: unsupported source %T", src)
	}
	*t = Time{Time: time.UnixMicro(micros).UTC(), Valid: true}
	return nil
}

// Encode is the value bound: int64 microseconds, or nil when not valid. A
// valid zero instant is an error.
func (t Time) Encode() (any, error) {
	if !t.Valid {
		return nil, nil
	}
	if t.IsZero() {
		return nil, fmt.Errorf("db.Time: valid zero time")
	}
	return t.Time.UTC().Truncate(time.Microsecond).UnixMicro(), nil
}
