// Package asset is the pure side of the asset unit: the state tables of the
// machines asset-lifecycle and repository-entry, the closed sets of the
// catalog's asset columns, and the decisions the store applies (lifecycle
// from entries, the primary of a media item, the rebind of an Asset to new
// content). The rows live in catalog tables written only by asset/store
// (DESIGN 5.4, 6.3).
package asset

import (
	"errors"
	"fmt"
	"math"

	"lumilio.dev/server/internal/kernel/table"
)

// Type is assets.type, the closed set of the schema's CHECK.
type Type string

// The asset types.
const (
	Photo Type = "PHOTO"
	Video Type = "VIDEO"
	Audio Type = "AUDIO"
)

// Valid reports whether t is one of the closed set.
func (t Type) Valid() bool { return t == Photo || t == Video || t == Audio }

// MediaKind is the kind of the media item an Asset of type t starts: the
// lower-case type (legacy: assets/activation.go, strings.ToLower).
func (t Type) MediaKind() MediaKind {
	switch t {
	case Photo:
		return KindPhoto
	case Video:
		return KindVideo
	case Audio:
		return KindAudio
	}
	return ""
}

// MediaKind is media_items.media_kind.
type MediaKind string

// The media kinds.
const (
	KindPhoto     MediaKind = "photo"
	KindVideo     MediaKind = "video"
	KindAudio     MediaKind = "audio"
	KindLivePhoto MediaKind = "live_photo"
)

// Valid reports whether k is one of the closed set.
func (k MediaKind) Valid() bool {
	return k == KindPhoto || k == KindVideo || k == KindAudio || k == KindLivePhoto
}

// EntryKind is repository_entries.kind.
type EntryKind string

// The entry kinds.
const (
	File      EntryKind = "file"
	Directory EntryKind = "directory"
)

// HashAlgorithm is the one content hash of the catalog (content_objects).
const HashAlgorithm = "blake3-v1"

// DefaultStatus is the status document of an Asset no stage has reported on
// (the column's default; legacy: storage/scan/hash.go InsertOwnerContentAsset).
const DefaultStatus = `{"state":"processing","message":"Pending processing"}`

// ErrRefused is a transition the state table of a machine refuses. A store
// wraps it, so errors.Is tells a refusal from a failure of the catalog.
var ErrRefused = errors.New("asset: the state table refuses the event")

// Stored reports whether s is a state a repository_entries row can hold;
// (none) and (gone) are the pseudo-states of an absent row.
func (s EntryState) Stored() bool {
	switch s {
	case EntryPendingHash, EntryPresent, EntryMissing, EntryUnsupported, EntryTrashed:
		return true
	case EntryNone, EntryGone:
		return false
	}
	return false
}

// Live reports whether the entry stands for a file in the tree the walk
// lists: pending_hash, present or unsupported (legacy: the live set of
// ListLiveRepositoryEntriesUnder).
func (s EntryState) Live() bool {
	return s == EntryPendingHash || s == EntryPresent || s == EntryUnsupported
}

// GuardEntry says whether the table of repository-entry lets event take an
// entry in state from to state to; from is EntryNone for an insert and to is
// EntryGone for a deletion. A refusal is ErrRefused wrapping the table's own
// error. Every write of asset/store.Entries
// calls it before it changes a row (DESIGN 10: a store changes a state column
// only along a cell of its table).
func GuardEntry(from EntryState, ev EntryEvent, to EntryState) error {
	outs, refusal := EntryTable.Step(from, ev)
	for _, o := range outs {
		if o.Kind == table.To && o.State == to {
			return nil
		}
	}
	if refusal != nil {
		return fmt.Errorf("%w: %w", ErrRefused, refusal)
	}
	return fmt.Errorf("%w: %s x %s does not lead to %s", ErrRefused, from, ev, to)
}

// HoldsLivePath reports whether a row in s holds its path key under the
// unique live path, repository_entries_one_live_path: pending_hash or present
// (legacy: migrations/000001_storage_baseline.up.sql:1870-1872).
func (s EntryState) HoldsLivePath() bool {
	return s == EntryPendingHash || s == EntryPresent
}

// DecideEntryWrite is a write of repository-entry that takes an entry from
// from (EntryNone for an insert) to to by ev, given the fact the writer read
// in its transaction: whether a pending_hash or present row other than this
// one holds the path key. When to holds the live path and the key is taken,
// the write misses the unique live path, its fence, and the step is the
// cell's refusal (amendment 527: (none) x A1, unsupported x A2, missing x A4a
// and missing x A4b), ErrRefused wrapping the *table.Refusal; a cell that
// names no such refusal (B4, B7, pending_hash or present x A2: their writers
// read the key and cannot miss) is ErrNoOutcome. A cell that does not lead to
// to is GuardEntry's answer first, whatever the key.
func DecideEntryWrite(from EntryState, ev EntryEvent, to EntryState, liveTaken bool) error {
	if err := GuardEntry(from, ev, to); err != nil || !liveTaken || !to.HoldsLivePath() {
		return err
	}
	if _, refusal := EntryTable.Step(from, ev); refusal != nil {
		return fmt.Errorf("%w: %w", ErrRefused, refusal)
	}
	return fmt.Errorf("%w: %s x %s names no refusal for a taken live path", ErrNoOutcome, from, ev)
}

// Geohash encodes WGS-84 coordinates to a geohash of the precision, as the
// old server's media/geohash did (legacy: server/internal/media/geohash).
// ok is false for a coordinate outside the globe or a precision below 1.
func Geohash(latitude, longitude float64, precision int) (hash string, ok bool) {
	const base32 = "0123456789bcdefghjkmnpqrstuvwxyz"
	if math.IsNaN(latitude) || math.IsInf(latitude, 0) || math.IsNaN(longitude) || math.IsInf(longitude, 0) ||
		latitude < -90 || latitude > 90 || longitude < -180 || longitude > 180 || precision <= 0 {
		return "", false
	}
	latMin, latMax := -90.0, 90.0
	lonMin, lonMax := -180.0, 180.0
	out := make([]byte, 0, precision)
	bit, value, even := 0, 0, true
	for len(out) < precision {
		if even {
			mid := (lonMin + lonMax) / 2
			if longitude >= mid {
				value, lonMin = value*2+1, mid
			} else {
				value, lonMax = value*2, mid
			}
		} else {
			mid := (latMin + latMax) / 2
			if latitude >= mid {
				value, latMin = value*2+1, mid
			} else {
				value, latMax = value*2, mid
			}
		}
		even = !even
		bit++
		if bit == 5 {
			out = append(out, base32[value])
			bit, value = 0, 0
		}
	}
	return string(out), true
}

// NormalizedGPS drops a coordinate pair that is incomplete, not finite or
// outside the globe (legacy: assets/service.go normalizedGPS).
func NormalizedGPS(latitude, longitude *float64) (lat, lng *float64) {
	if latitude == nil || longitude == nil {
		return nil, nil
	}
	la, lo := *latitude, *longitude
	if math.IsNaN(la) || math.IsInf(la, 0) || math.IsNaN(lo) || math.IsInf(lo, 0) || la < -90 || la > 90 || lo < -180 || lo > 180 {
		return nil, nil
	}
	return &la, &lo
}

// Stat is the stat tuple an entry records (size, mtime and the identifiers
// that detect a change), with the quick fingerprint of the content hashed
// under it. A tuple is a change detector, never an identity.
type Stat struct {
	Size                    int64
	MtimeNS                 int64
	CtimeNS                 *int64
	FileID                  *string
	CheckedNS               int64
	QuickFingerprint        *string
	QuickFingerprintVersion *string
}

// Cleared is the tuple of an entry that records none (amendment 017: a row
// that was never hashed under its last tuple keeps no tuple, so a file that
// returns is hashed): a zero size and instant, which no file has.
func (s Stat) Cleared() bool { return s.Size == 0 && s.MtimeNS == 0 && s.CheckedNS == 0 }

// SameTuple reports whether two stat tuples are the one a content was hashed
// under: size and mtime, the part a move of the file keeps (amendment 017).
// A cleared tuple is never the same as anything.
func (s Stat) SameTuple(o Stat) bool {
	return !s.Cleared() && !o.Cleared() && s.Size == o.Size && s.MtimeNS == o.MtimeNS
}
