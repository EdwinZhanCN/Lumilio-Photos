package policy

import (
	"strings"
	"time"

	"lumilio.dev/server/internal/kernel/id"
)

// StudioRecord is what the bytes of a preserved Studio record say.
type StudioRecord struct {
	Decoded    bool    // the bytes decode as JSON with "version" == repofs.StudioVersion
	Hash       *string // source.hash; nil when absent or null
	FileSize   int64   // source.file_size
	SourcePath string  // source.storage_path
}

// Content is the content key a match is read by: ok when Decoded, Hash is not
// nil, len(*Hash) == 64 and FileSize >= 0; hash is lower-cased.
func (r StudioRecord) Content() (hash string, size int64, ok bool) {
	if !r.Decoded || r.Hash == nil || len(*r.Hash) != 64 || r.FileSize < 0 {
		return "", 0, false
	}
	return strings.ToLower(*r.Hash), r.FileSize, true
}

// ContentEntry is a present entry with the record's content, as read.
type ContentEntry struct {
	Asset id.ID // zero: the entry is bound to no Asset
	Path  string
}

// SourceEntry is the live entry at the path key of the record's SourcePath.
type SourceEntry struct {
	Live, File bool
	Asset      id.ID
}

// StudioOutcome is the kind of a StudioMatch.
type StudioOutcome uint8

// The outcomes.
const (
	StudioUnreadable StudioOutcome = iota
	StudioAmbiguous
	StudioReassociate
)

// StudioMatch is the decision about one record.
type StudioMatch struct {
	Outcome StudioOutcome
	Asset   id.ID  // StudioReassociate: the one Asset
	Path    string // StudioReassociate: the first path of that Asset among content
	Detail  string // StudioUnreadable, StudioAmbiguous: the receipt item's detail
}

// MatchStudio is the decision half of the old reassociate (legacy:
// recovery/service.go:409-513), in this order:
//
//  1. not Decoded: unreadable.
//  2. no content key: ambiguous.
//  3. the distinct non-zero Assets of content, each with its first path: none
//     or several is ambiguous.
//  4. a live file at the source path bound to another Asset: ambiguous.
//  5. reassociate.
func MatchStudio(r StudioRecord, content []ContentEntry, source SourceEntry) StudioMatch {
	if !r.Decoded {
		return StudioMatch{Outcome: StudioUnreadable, Detail: "not a Studio record this build reads"}
	}
	if _, _, ok := r.Content(); !ok {
		return StudioMatch{Outcome: StudioAmbiguous, Detail: "the record names no content hash"}
	}
	var first id.ID
	var path string
	distinct := 0
	seen := map[id.ID]bool{}
	for _, e := range content {
		if e.Asset.IsZero() || seen[e.Asset] {
			continue
		}
		seen[e.Asset] = true
		distinct++
		if distinct == 1 {
			first, path = e.Asset, e.Path
		}
	}
	switch {
	case distinct == 0:
		return StudioMatch{Outcome: StudioAmbiguous, Detail: "no present file in the Repository has the record's content"}
	case distinct > 1:
		return StudioMatch{Outcome: StudioAmbiguous, Detail: "the record's content is bound to more than one Asset"}
	}
	if source.Live && source.File && !source.Asset.IsZero() && source.Asset != first {
		return StudioMatch{Outcome: StudioAmbiguous, Detail: "the file at the record's source path has different content"}
	}
	return StudioMatch{Outcome: StudioReassociate, Asset: first, Path: path}
}

// ScanFacts is what the latest scan of a Repository says.
type ScanFacts struct {
	Found      bool
	Completed  bool
	FinishedAt time.Time
}

// StudioProven is contentProven: the latest scan completed, finished, not
// before the receipt was recorded, and no entry waits for its hash.
func StudioProven(latest ScanFacts, recordedAt time.Time, pendingHash bool) bool {
	return latest.Found && latest.Completed && !latest.FinishedAt.IsZero() &&
		!latest.FinishedAt.Before(recordedAt) && !pendingHash
}
