package assetsidecar

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Format is the sidecar format this build writes and reads. The sidecar
// lives in the Repository and outlives this build, so later builds keep
// reading format 1; this build refuses a newer format instead of guessing.
const Format = 1

// HashAlgorithm names the catalog's exact content identity: the full BLAKE3
// hash of the bytes (content_objects.hash_algorithm).
const HashAlgorithm = "blake3-v1"

// MaxRating is the highest rating the catalog stores; 0 means unrated.
const MaxRating = 5

var (
	// ErrFormat reports a sidecar this build cannot read: not JSON, no or
	// another format, or a field outside format 1.
	ErrFormat = errors.New("unsupported asset sidecar")
	// ErrNoSidecar reports an entry that has no sidecar file.
	ErrNoSidecar = errors.New("no asset sidecar")
	// ErrContentMismatch reports a sidecar written for other bytes, such as
	// one left over from a replaced file. Its facts never apply.
	ErrContentMismatch = errors.New("asset sidecar was written for other content")
)

// Content binds a sidecar to the bytes it was written for: the entry's full
// content hash and size. The catalog's content_id is a per-catalog UUID, so
// the hash, not that ID, is what another catalog can prove.
type Content struct {
	HashAlgorithm string `json:"hash_algorithm"`
	ContentHash   string `json:"content_hash"`
	Size          int64  `json:"size"`
}

// Facts are the user facts a sidecar carries: assets.rating, assets.liked,
// and the names of the asset_tags rows with source = 'user'.
type Facts struct {
	// Rating is nil when the catalog holds none, else 0 to MaxRating.
	Rating *int     `json:"rating"`
	Liked  bool     `json:"liked"`
	Tags   []string `json:"tags"`
}

// Empty reports facts that need no sidecar: unrated, not liked, no tags.
func (f Facts) Empty() bool {
	return (f.Rating == nil || *f.Rating == 0) && !f.Liked && len(f.Tags) == 0
}

// Record is one entry's sidecar, format 1. UpdatedAt is when the facts last
// changed in the catalog; when two entries of one Asset disagree, the newer
// one wins.
type Record struct {
	Format int `json:"format"`
	Content
	Facts
	UpdatedAt time.Time `json:"updated_at"`
}

// Marshal encodes a canonical format-1 sidecar: tags sorted and unique,
// UpdatedAt in UTC, two-space indentation and a final newline.
func (r Record) Marshal() ([]byte, error) {
	r.Format = Format
	r.Tags = canonicalTags(r.Tags)
	r.UpdatedAt = r.UpdatedAt.UTC()
	if err := r.validate(); err != nil {
		return nil, err
	}
	encoded, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(encoded, '\n'), nil
}

// Parse reads a sidecar. It accepts format 1, including fields a later
// build may add, and refuses any other format with [ErrFormat].
func Parse(data []byte) (Record, error) {
	var header struct {
		Format *int `json:"format"`
	}
	if err := json.Unmarshal(data, &header); err != nil {
		return Record{}, fmt.Errorf("%w: %v", ErrFormat, err)
	}
	if header.Format == nil {
		return Record{}, fmt.Errorf("%w: no format field", ErrFormat)
	}
	if *header.Format != Format {
		return Record{}, fmt.Errorf("%w: format %d, this build reads format %d", ErrFormat, *header.Format, Format)
	}
	var record Record
	if err := json.Unmarshal(data, &record); err != nil {
		return Record{}, fmt.Errorf("%w: %v", ErrFormat, err)
	}
	record.Tags = canonicalTags(record.Tags)
	if err := record.validate(); err != nil {
		return Record{}, err
	}
	return record, nil
}

func (r Record) validate() error {
	if r.HashAlgorithm == "" || len(r.ContentHash) == 0 || strings.Trim(r.ContentHash, "0123456789abcdef") != "" || r.Size < 0 {
		return fmt.Errorf("%w: missing or malformed content identity", ErrFormat)
	}
	if r.Rating != nil && (*r.Rating < 0 || *r.Rating > MaxRating) {
		return fmt.Errorf("%w: rating %d is outside 0 to %d", ErrFormat, *r.Rating, MaxRating)
	}
	if slices.Contains(r.Tags, "") {
		return fmt.Errorf("%w: an empty tag name", ErrFormat)
	}
	if r.UpdatedAt.IsZero() {
		return fmt.Errorf("%w: missing updated_at", ErrFormat)
	}
	return nil
}

func canonicalTags(tags []string) []string {
	canonical := slices.Clone(tags)
	slices.Sort(canonical)
	canonical = slices.Compact(canonical)
	if canonical == nil {
		canonical = []string{}
	}
	return canonical
}
