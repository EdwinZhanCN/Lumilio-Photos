// Package assetstoretest is the fixture seam of the functions of asset/store
// that have one caller built later: Bind (pipeline/store), Purge (trash/store),
// MarkMissing (scan/store) and ApplyExtractedMetadata (pipeline/compose). A follower's storage test
// changes an Asset through these, with fixture facts, instead of through its
// real caller, which is built after the follower's unit (DESIGN 6.3,
// amendment 302). Only _test.go files import it (rule testkit); rule
// sole-caller exempts it.
package assetstoretest

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/proof"
)

// Fixture is the facts of one Asset a test inserts.
type Fixture struct {
	Owner      owner.UserID
	Repository id.ID
	// Name is the file name and the path of the entry ("photo.jpg").
	Name string
	// Seed makes the content: two fixtures with one seed and owner are the
	// same Asset. Defaults to Name.
	Seed string
	Type asset.Type // PHOTO by default
	Size int64      // 1000 by default
	// Taken is the capture time of the file, zero for none.
	Taken time.Time
}

// Inserted is what Insert made.
type Inserted struct {
	Asset     id.ID
	Entry     id.ID
	MediaItem id.ID
	Content   id.ID
}

// Hash is the 64-digit content hash a seed gives.
func Hash(seed string) string {
	sum := sha256.Sum256([]byte(seed))
	return hex.EncodeToString(sum[:])
}

// Insert makes a present, bound entry, its Asset and its media item: the
// walk's insert (A1) and the hash pass's bind (B1), through store.Bind.
func Insert(tx db.Tx, f Fixture) (Inserted, error) {
	if f.Name == "" || f.Owner <= 0 || f.Repository.IsZero() {
		return Inserted{}, fmt.Errorf("assetstoretest: a fixture names an owner, a repository and a file name")
	}
	if f.Seed == "" {
		f.Seed = f.Name
	}
	if f.Type == "" {
		f.Type = asset.Photo
	}
	if f.Size == 0 {
		f.Size = 1000
	}
	key := strings.ToLower(f.Name)
	parent := ""
	if i := strings.LastIndex(key, "/"); i >= 0 {
		parent = key[:i]
	}
	st := asset.Stat{Size: f.Size, MtimeNS: 1_700_000_000_000_000_000, CheckedNS: 1_700_000_000_000_000_000}
	e, err := (store.Entries{}).Insert(tx, store.NewEntry{
		Event: asset.EntryOnA1FileAppeared, Repository: f.Repository, Path: f.Name, PathKey: key, ParentKey: parent,
		Kind: asset.File, Stat: st, State: asset.EntryPendingHash,
	})
	if err != nil {
		return Inserted{}, err
	}
	b, err := store.Bind(tx, store.Binding{
		Owner: f.Owner, Content: store.Content{FullHash: Hash(f.Seed), Size: f.Size}, Type: f.Type,
		MimeType: mimeOf(f.Type), OriginalFilename: baseName(f.Name), TakenTime: f.Taken,
		Existing: &store.ExistingEntry{ID: e.ID, Revision: e.Revision, Stat: st},
	})
	if err != nil {
		return Inserted{}, err
	}
	return Inserted{Asset: b.Asset, Entry: b.Entry, MediaItem: b.MediaItem, Content: b.Content}, nil
}

// Rebind changes the content of an inserted entry the way a walk and a hash
// pass do: the entry goes to pending_hash through Entries.Observe (A2, a
// changed stat), then store.Bind with Existing binds it to the content of
// f.Seed for f.Owner, as asset.DecideRebind decides (an Asset of that content
// the owner has, the same Asset re-pointed, or a new one). The result carries
// the entry with the Asset, content and media item of the bind. f.Seed is
// required: it is the new content.
func Rebind(tx db.Tx, in Inserted, f Fixture) (Inserted, error) {
	if f.Seed == "" || f.Owner <= 0 {
		return Inserted{}, fmt.Errorf("assetstoretest: a rebind names an owner and the seed of the new content")
	}
	if f.Type == "" {
		f.Type = asset.Photo
	}
	if f.Size == 0 {
		f.Size = 1000
	}
	// The size stays the content's size, as the hash pass binds the content of
	// the observation it made; the tuple changes through mtime alone, from the
	// entry's current one, so a second rebind of the entry changes it again.
	cur, err := (store.Entries{}).Get(tx, in.Entry)
	if err != nil {
		return Inserted{}, err
	}
	st := asset.Stat{Size: f.Size, MtimeNS: cur.Stat.MtimeNS + 1, CheckedNS: cur.Stat.CheckedNS + 1}
	e, err := (store.Entries{}).Observe(tx, in.Entry, 0, asset.EntryOnA2TupleChanged, store.Observation{Stat: st})
	if err != nil {
		return Inserted{}, err
	}
	name := f.Name
	if name == "" {
		name = e.Path
	}
	b, err := store.Bind(tx, store.Binding{
		Owner: f.Owner, Content: store.Content{FullHash: Hash(f.Seed), Size: f.Size}, Type: f.Type,
		MimeType: mimeOf(f.Type), OriginalFilename: baseName(name), TakenTime: f.Taken,
		Existing: &store.ExistingEntry{ID: e.ID, Revision: e.Revision, Stat: st},
	})
	if err != nil {
		return Inserted{}, err
	}
	return Inserted{Asset: b.Asset, Entry: b.Entry, MediaItem: b.MediaItem, Content: b.Content}, nil
}

// Delete purges the entries and the Assets that have none left, through store.Purge.
func Delete(tx db.Tx, set store.PurgeSet) (store.PurgeResult, error) { return store.Purge(tx, set) }

// Trash moves the entry of an inserted Asset to the trash: its state becomes
// trashed by the commit of event C1, so the Asset is trashed.
func Trash(tx db.Tx, in Inserted) (store.TrashOutcome, error) {
	return (store.Entries{}).Trash(tx, store.TrashCommit{Entry: in.Entry, Asset: in.Asset, Content: in.Content, TrashID: tx.NewID()})
}

// Metadata is the facts an extraction brings, all optional.
type Metadata struct {
	Taken     *time.Time
	Latitude  *float64
	Longitude *float64
	Width     *int64
	Height    *int64
	Keywords  []string
	// Specific is the type-specific document; `{}` by default.
	Specific json.RawMessage
}

// ApplyMetadata applies a fixture extraction to an Asset, through
// store.ApplyExtractedMetadata. It does not add the music track or the event
// invalidation, which pipeline/compose does with the real one.
func ApplyMetadata(tx db.Tx, aid id.ID, m Metadata) (store.Applied, error) {
	if m.Specific == nil {
		m.Specific = json.RawMessage(`{}`)
	}
	return store.ApplyExtractedMetadata(tx, store.Extracted{
		Asset: aid, SpecificMetadata: m.Specific, ExifRaw: json.RawMessage(`{"fixture":true}`), TakenTime: m.Taken,
		GPSLatitude: m.Latitude, GPSLongitude: m.Longitude, Width: m.Width, Height: m.Height, Keywords: m.Keywords,
	})
}

func baseName(p string) string {
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return p[i+1:]
	}
	return p
}

func mimeOf(t asset.Type) string {
	switch t {
	case asset.Video:
		return "video/mp4"
	case asset.Audio:
		return "audio/mpeg"
	case asset.Photo:
	}
	return "image/jpeg"
}

// MarkMissing is store.MarkMissing for a follower's test, which mints the
// proof itself in its _test.go (rule proof-mint exempts tests) instead of
// asking a scan.
func MarkMissing(tx db.Tx, absent proof.Absence, entry id.ID, revision int64, ev asset.EntryEvent) (store.Vanished, error) {
	return store.MarkMissing(tx, absent, entry, revision, ev)
}
