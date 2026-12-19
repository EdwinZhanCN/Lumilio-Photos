package sidecar

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Format is the sidecar format this build writes and reads. The sidecar lives
// in the Repository and outlives this build, so later builds keep reading
// format 1 (contract/repository-format.md 8.1); this build refuses a newer
// format instead of guessing.
const Format = 1

// Content binds a sidecar to the bytes it was written for: the entry's full
// content hash and size. The catalog's content id is per catalog, so the hash,
// not that id, is what another catalog can prove.
type Content struct {
	HashAlgorithm string
	ContentHash   string
	Size          int64
}

// Facts are the user facts a sidecar carries and nothing else: rating, liked
// and the names of the user tags. The struct is closed (INV-55, INV-58): there
// is no field for a share link, an AI tag or anything else of the catalog.
type Facts struct {
	// Rating is nil when the catalog holds none, else 0 to MaxRating.
	Rating *int
	Liked  bool
	Tags   []string
}

// Empty reports facts that need no sidecar: unrated, not liked, no tags.
func (f Facts) Empty() bool {
	return (f.Rating == nil || *f.Rating == 0) && !f.Liked && len(f.Tags) == 0
}

// Record is one entry's sidecar. UpdatedAt is when the facts last changed in
// the catalog; of two entries of one Asset that disagree, the newer wins.
type Record struct {
	Content
	Facts
	UpdatedAt time.Time
}

// file is the JSON of format 1; the field order is the file order.
type file struct {
	Format        int       `json:"format"`
	HashAlgorithm string    `json:"hash_algorithm"`
	ContentHash   string    `json:"content_hash"`
	Size          int64     `json:"size"`
	Rating        *int      `json:"rating"`
	Liked         bool      `json:"liked"`
	Tags          []string  `json:"tags"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// Encode is the canonical format-1 file: tags sorted and unique, UpdatedAt in
// UTC, two-space indentation and a final newline.
func Encode(r Record) ([]byte, error) {
	f := file{
		Format: Format, HashAlgorithm: r.HashAlgorithm, ContentHash: r.ContentHash, Size: r.Size,
		Rating: r.Rating, Liked: r.Liked, Tags: canonicalTags(r.Tags), UpdatedAt: r.UpdatedAt.UTC(),
	}
	if err := f.validate(); err != nil {
		return nil, err
	}
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

// Decode reads a sidecar: format 1 only, with the fields a later build may add
// read past; any other format is an error that wraps ErrFormat.
func Decode(data []byte) (Record, error) {
	var h struct {
		Format *int `json:"format"`
	}
	if err := json.Unmarshal(data, &h); err != nil {
		return Record{}, fmt.Errorf("%w: %w", ErrFormat, err)
	}
	if h.Format == nil || *h.Format != Format {
		return Record{}, fmt.Errorf("%w: format", ErrFormat)
	}
	var f file
	if err := json.Unmarshal(data, &f); err != nil {
		return Record{}, fmt.Errorf("%w: %w", ErrFormat, err)
	}
	f.Tags = canonicalTags(f.Tags)
	if err := f.validate(); err != nil {
		return Record{}, err
	}
	return Record{
		Content:   Content{HashAlgorithm: f.HashAlgorithm, ContentHash: f.ContentHash, Size: f.Size},
		Facts:     Facts{Rating: f.Rating, Liked: f.Liked, Tags: f.Tags},
		UpdatedAt: f.UpdatedAt,
	}, nil
}

func (f file) validate() error {
	if f.HashAlgorithm == "" || f.ContentHash == "" || strings.Trim(f.ContentHash, "0123456789abcdef") != "" || f.Size < 0 {
		return fmt.Errorf("%w: missing or malformed content identity", ErrFormat)
	}
	if f.Rating != nil && (*f.Rating < 0 || *f.Rating > MaxRating) {
		return fmt.Errorf("%w: rating %d is outside 0 to %d", ErrFormat, *f.Rating, MaxRating)
	}
	if slices.Contains(f.Tags, "") {
		return fmt.Errorf("%w: an empty tag name", ErrFormat)
	}
	if f.UpdatedAt.IsZero() {
		return fmt.Errorf("%w: missing updated_at", ErrFormat)
	}
	return nil
}

func canonicalTags(tags []string) []string {
	c := slices.Clone(tags)
	slices.Sort(c)
	c = slices.Compact(c)
	if c == nil {
		c = []string{}
	}
	return c
}
