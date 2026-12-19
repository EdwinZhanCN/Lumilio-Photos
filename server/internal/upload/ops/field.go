package ops

import (
	"fmt"
	"strconv"
	"strings"

	"lumilio.dev/server/internal/kernel/id"
)

// Field kinds of a batch part.
const (
	FieldSingle = "single"
	FieldChunk  = "chunk"
)

// FileField is a parsed name of a batch part (legacy: upload/field_parser.go):
// `single_{session}` or `chunk_{session}_{index}_{total}`. The session is the
// identifier of the session's staging directory.
type FileField struct {
	Kind        string
	SessionText string
	Session     id.ID
	ChunkIndex  int
	TotalChunks int
}

// ParseFileField reads the name of a batch part. Every failure is the part's
// own: the request is refused as a whole (about/bad-request).
func ParseFileField(name string) (FileField, error) {
	parts := strings.Split(name, "_")
	var f FileField
	switch {
	case len(parts) == 2 && parts[0] == FieldSingle:
		f = FileField{Kind: FieldSingle, SessionText: parts[1], TotalChunks: 1}
	case len(parts) == 4 && parts[0] == FieldChunk:
		index, err := strconv.Atoi(parts[2])
		if err != nil {
			return FileField{}, fmt.Errorf("invalid chunk index in field %s: %w", name, err)
		}
		total, err := strconv.Atoi(parts[3])
		if err != nil {
			return FileField{}, fmt.Errorf("invalid total chunks in field %s: %w", name, err)
		}
		switch {
		case index < 0:
			return FileField{}, fmt.Errorf("chunk index cannot be negative in field %s", name)
		case total <= 0:
			return FileField{}, fmt.Errorf("total chunks must be positive in field %s", name)
		case index >= total:
			return FileField{}, fmt.Errorf("chunk index %d exceeds total chunks %d in field %s", index, total, name)
		}
		f = FileField{Kind: FieldChunk, SessionText: parts[1], ChunkIndex: index, TotalChunks: total}
	default:
		return FileField{}, fmt.Errorf("invalid file field format: %s. Expected 'single_{id}' or 'chunk_{id}_{index}_{total}'", name)
	}
	session, err := id.Parse(f.SessionText)
	if err != nil {
		return FileField{}, fmt.Errorf("invalid upload session id in field %s: %w", name, err)
	}
	f.Session = session
	return f, nil
}
