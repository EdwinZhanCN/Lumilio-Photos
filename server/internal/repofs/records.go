package repofs

import (
	"crypto/sha1"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"lumilio.dev/server/internal/kernel/id"
)

// ---- trash info record (7.2) ----

// TrashFormat is the one info-record format.
const TrashFormat = 1

// HashAlgorithm is what the writer records.
const HashAlgorithm = "blake3-v1"

// ErrTrashRecord: a trash info record is not one this build accepts.
var ErrTrashRecord = errors.New("repofs: unsupported trash info record")

// TrashRecord is `trash/info/<trashID>.json`.
type TrashRecord struct {
	Format        int       `json:"format"`
	TrashID       id.ID     `json:"trash_id"`
	RepositoryID  id.ID     `json:"repository_id"`
	OriginalPath  string    `json:"original_path"`
	AssetID       id.ID     `json:"asset_id"`
	HashAlgorithm string    `json:"hash_algorithm"`
	ContentHash   string    `json:"content_hash"`
	Size          int64     `json:"size"`
	MtimeNs       int64     `json:"mtime_ns"`
	DeletedAt     time.Time `json:"deleted_at"`
	Actor         string    `json:"actor"`
}

func (r TrashRecord) validate() error {
	if r.TrashID.IsZero() || r.RepositoryID.IsZero() || r.AssetID.IsZero() {
		return fmt.Errorf("%w: trash_id, repository_id and asset_id must be UUIDs", ErrTrashRecord)
	}
	if _, err := ParseMedia(r.OriginalPath); err != nil {
		return fmt.Errorf("%w: original_path: %w", ErrTrashRecord, err)
	}
	if r.HashAlgorithm == "" || r.ContentHash == "" || r.Size < 0 || r.DeletedAt.IsZero() {
		return fmt.Errorf("%w: missing or malformed content identity or deleted_at", ErrTrashRecord)
	}
	return nil
}

// Marshal is MarshalIndent with two spaces and a trailing newline; the time is UTC.
func (r TrashRecord) Marshal() ([]byte, error) {
	r.Format = TrashFormat
	if r.HashAlgorithm == "" {
		r.HashAlgorithm = HashAlgorithm
	}
	r.DeletedAt = r.DeletedAt.UTC()
	if err := r.validate(); err != nil {
		return nil, err
	}
	b, err := json.MarshalIndent(r, "", "  ")
	return append(b, '\n'), err
}

// ParseTrashRecord accepts what 7.2 lists; unknown fields are accepted. The
// file name is not compared with trash_id (rebuild adopts the inner id).
func ParseTrashRecord(data []byte) (TrashRecord, error) {
	var h struct {
		Format *int `json:"format"`
	}
	if err := json.Unmarshal(data, &h); err != nil {
		return TrashRecord{}, fmt.Errorf("%w: %w", ErrTrashRecord, err)
	}
	if h.Format == nil || *h.Format != TrashFormat {
		return TrashRecord{}, fmt.Errorf("%w: format", ErrTrashRecord)
	}
	var r TrashRecord
	if err := json.Unmarshal(data, &r); err != nil {
		return TrashRecord{}, fmt.Errorf("%w: %w", ErrTrashRecord, err)
	}
	return r, r.validate()
}

// ---- portable asset sidecar (8.1) ----

// SidecarFormat is the asset sidecar format.
const SidecarFormat = 1

// MaxRating bounds `rating`.
const MaxRating = 5

// ErrSidecarFormat: not an asset sidecar this build reads.
var ErrSidecarFormat = errors.New("repofs: unsupported asset sidecar")

// SidecarContent is the content identity a sidecar was written for.
type SidecarContent struct {
	HashAlgorithm string `json:"hash_algorithm"`
	ContentHash   string `json:"content_hash"`
	Size          int64  `json:"size"`
}

// SidecarFacts are the user facts a sidecar carries.
type SidecarFacts struct {
	Rating *int     `json:"rating"`
	Liked  bool     `json:"liked"`
	Tags   []string `json:"tags"`
}

// Empty: rating nil or 0, not liked, no tags (the sidecar is deleted).
func (f SidecarFacts) Empty() bool {
	return (f.Rating == nil || *f.Rating == 0) && !f.Liked && len(f.Tags) == 0
}

// SidecarRecord is `user/assets/<entry>.json`; the field order is the file order.
type SidecarRecord struct {
	Format int `json:"format"`
	SidecarContent
	SidecarFacts
	UpdatedAt time.Time `json:"updated_at"`
}

// Marshal is two-space indent with a trailing newline; tags sorted and unique.
func (r SidecarRecord) Marshal() ([]byte, error) {
	r.Format = SidecarFormat
	r.Tags = canonicalTags(r.Tags)
	r.UpdatedAt = r.UpdatedAt.UTC()
	if err := r.validate(); err != nil {
		return nil, err
	}
	b, err := json.MarshalIndent(r, "", "  ")
	return append(b, '\n'), err
}

// ParseSidecar reads a sidecar; format 1 only.
func ParseSidecar(data []byte) (SidecarRecord, error) {
	var h struct {
		Format *int `json:"format"`
	}
	if err := json.Unmarshal(data, &h); err != nil {
		return SidecarRecord{}, fmt.Errorf("%w: %w", ErrSidecarFormat, err)
	}
	if h.Format == nil || *h.Format != SidecarFormat {
		return SidecarRecord{}, fmt.Errorf("%w: format", ErrSidecarFormat)
	}
	var r SidecarRecord
	if err := json.Unmarshal(data, &r); err != nil {
		return SidecarRecord{}, fmt.Errorf("%w: %w", ErrSidecarFormat, err)
	}
	r.Tags = canonicalTags(r.Tags)
	return r, r.validate()
}

func (r SidecarRecord) validate() error {
	if r.HashAlgorithm == "" || r.ContentHash == "" || strings.Trim(r.ContentHash, "0123456789abcdef") != "" || r.Size < 0 {
		return fmt.Errorf("%w: missing or malformed content identity", ErrSidecarFormat)
	}
	if r.Rating != nil && (*r.Rating < 0 || *r.Rating > MaxRating) {
		return fmt.Errorf("%w: rating %d", ErrSidecarFormat, *r.Rating)
	}
	if slices.Contains(r.Tags, "") {
		return fmt.Errorf("%w: an empty tag", ErrSidecarFormat)
	}
	if r.UpdatedAt.IsZero() {
		return fmt.Errorf("%w: missing updated_at", ErrSidecarFormat)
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

// ---- Studio record (8.3) ----

// StudioVersion is the one Studio record version this build reads.
const StudioVersion = 1

// ErrStudioRecord: a Studio record is unreadable (never moved, 8.3).
var ErrStudioRecord = errors.New("repofs: unreadable Studio record")

// StudioHeader reads `version` and `asset_id` of a Studio record.
func StudioHeader(data []byte) (id.ID, error) {
	var h struct {
		Version *int   `json:"version"`
		AssetID string `json:"asset_id"`
	}
	if err := json.Unmarshal(data, &h); err != nil {
		return id.ID{}, fmt.Errorf("%w: not a Studio record: %w", ErrStudioRecord, err)
	}
	if h.Version == nil || *h.Version != StudioVersion {
		v := 0
		if h.Version != nil {
			v = *h.Version
		}
		return id.ID{}, fmt.Errorf("%w: Studio record version %d; this build reads version %d", ErrStudioRecord, v, StudioVersion)
	}
	a, err := id.Parse(h.AssetID)
	if err != nil {
		return id.ID{}, fmt.Errorf("%w: Studio record names no Asset", ErrStudioRecord)
	}
	return a, nil
}

// StudioSource is the part of `source` re-association reads.
type StudioSource struct {
	Hash        string
	FileSize    int64
	StoragePath string
}

// StudioSourceOf reads `source.hash`, `source.file_size` and `source.storage_path`.
func StudioSourceOf(data []byte) (StudioSource, error) {
	var d struct {
		Source struct {
			Hash        string `json:"hash"`
			FileSize    int64  `json:"file_size"`
			StoragePath string `json:"storage_path"`
		} `json:"source"`
	}
	if err := json.Unmarshal(data, &d); err != nil {
		return StudioSource{}, fmt.Errorf("%w: %w", ErrStudioRecord, err)
	}
	return StudioSource{Hash: d.Source.Hash, FileSize: d.Source.FileSize, StoragePath: d.Source.StoragePath}, nil
}

// RewriteStudio is the re-association rewrite (8.3, legacy rewriteStudioRecord):
// the record is decoded into a generic object, `asset_id` set to the new Asset
// and, only when `source` is an object and the path is not empty,
// `source.storage_path` set to the matched present entry (a missing `source` is
// never created), and re-encoded with json.MarshalIndent at two spaces, which
// escapes `&`, `<` and `>`, and a trailing newline. Keys come out sorted at
// every level, unknown fields are kept, numbers pass through float64.
func RewriteStudio(data []byte, asset id.ID, storagePath string) ([]byte, error) {
	var obj map[string]any
	if err := json.Unmarshal(data, &obj); err != nil || obj == nil {
		return nil, fmt.Errorf("%w: %w", ErrStudioRecord, err)
	}
	obj["asset_id"] = asset.String()
	if src, ok := obj["source"].(map[string]any); ok && storagePath != "" {
		src["storage_path"] = storagePath
	}
	out, err := json.MarshalIndent(obj, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(out, '\n'), nil
}

// ---- upload manifest (section 5) ----

// UploadManifest is `work/uploads/<session>/session.json`.
type UploadManifest struct {
	SessionID         string        `json:"session_id"`
	Filename          string        `json:"filename"`
	TotalSize         int64         `json:"total_size"`
	TotalChunks       int           `json:"total_chunks"`
	ReceivedChunks    []int         `json:"received_chunks"`
	ContentType       string        `json:"content_type"`
	ClientFingerprint string        `json:"client_fingerprint"`
	RepositoryID      string        `json:"repository_id"`
	UserID            string        `json:"user_id"`
	Status            string        `json:"status"`
	CreatedAt         time.Time     `json:"created_at"`
	LastActivity      time.Time     `json:"last_activity"`
	BytesReceived     int64         `json:"bytes_received"`
	Error             string        `json:"error,omitempty"`
	ReceiptID         string        `json:"receipt_id,omitempty"`
	ChunkSizes        map[int]int64 `json:"chunk_sizes,omitempty"`
}

// Marshal is compact JSON with no trailing newline; an empty received list is
// `null`, as the old server wrote it; the list is sorted ascending.
func (m UploadManifest) Marshal() ([]byte, error) {
	m.ReceivedChunks = slices.Clone(m.ReceivedChunks)
	slices.Sort(m.ReceivedChunks)
	if len(m.ReceivedChunks) == 0 {
		m.ReceivedChunks = nil
	}
	if len(m.ChunkSizes) == 0 {
		m.ChunkSizes = nil
	}
	return json.Marshal(m)
}

// ParseUploadManifest accepts `null` or `[]` for received_chunks and any status.
func ParseUploadManifest(data []byte) (UploadManifest, error) {
	var m UploadManifest
	if err := json.Unmarshal(data, &m); err != nil {
		return UploadManifest{}, err
	}
	if _, err := id.Parse(m.SessionID); err != nil {
		return UploadManifest{}, errors.New("repofs: upload manifest session_id is not a UUID")
	}
	return m, nil
}

// KeptChunks is the reload rule: a received chunk is kept only when its file
// exists with exactly the recorded size (a chunk with no recorded size is
// recorded as 0); bytes_received is recomputed (5). Only ReceivedChunks and
// BytesReceived change; ChunkSizes is left as it was (legacy
// session_manager.go:430-450).
func (m UploadManifest) KeptChunks(sizeOf func(index int) (int64, bool)) UploadManifest {
	var kept []int
	var total int64
	for _, i := range m.ReceivedChunks {
		got, ok := sizeOf(i)
		if ok && got == m.ChunkSizes[i] {
			kept = append(kept, i)
			total += got
		}
	}
	m.ReceivedChunks, m.BytesReceived = kept, total
	return m
}

// ---- recovery receipts (section 9) ----

// ReceiptFormat is the one receipt format.
const ReceiptFormat = 1

// RecoveryItemLimit is the most items a receipt lists.
const RecoveryItemLimit = 2000

// ErrReceipt: a recovery receipt is not one this build reads.
var ErrReceipt = errors.New("repofs: unsupported private-recovery receipt")

// StateClass is the class of a recovery item.
type StateClass string

// The classes of 9.1.
const (
	ClassItemTrash         StateClass = "trash"
	ClassItemStudio        StateClass = "studio"
	ClassItemAssetSidecars StateClass = "asset_sidecars"
	ClassItemStaging       StateClass = "staging"
	ClassItemTemp          StateClass = "temp"
	ClassItemLogs          StateClass = "logs"
	ClassItemDerived       StateClass = "derived"
	ClassItemUnknown       StateClass = "unknown"
)

// RecoveryEvent is what caused a receipt.
type RecoveryEvent string

// The four events.
const (
	EventOpen         RecoveryEvent = "open"
	EventRegisterCopy RecoveryEvent = "register_copy"
	EventAdopt        RecoveryEvent = "adopt"
	EventStartup      RecoveryEvent = "startup"
)

// Disposition is what became of an item.
type Disposition string

// The six dispositions.
const (
	DispPreserved    Disposition = "preserved"
	DispMoved        Disposition = "moved"
	DispReassociated Disposition = "reassociated"
	DispAmbiguous    Disposition = "ambiguous"
	DispUnreadable   Disposition = "unreadable"
	DispDeleted      Disposition = "deleted"
)

// Summary counts an area left in place.
type Summary struct {
	Files int   `json:"files"`
	Bytes int64 `json:"bytes"`
}

func (s *Summary) add(size int64) { s.Files, s.Bytes = s.Files+1, s.Bytes+size }

// RecoveryItem is one listed entry of a receipt.
type RecoveryItem struct {
	ItemID          string      `json:"item_id"`
	Class           StateClass  `json:"class"`
	Path            string      `json:"path"`
	Size            int64       `json:"size"`
	MtimeNs         int64       `json:"mtime_ns"`
	Disposition     Disposition `json:"disposition"`
	MovedTo         string      `json:"moved_to,omitempty"`
	AssetID         string      `json:"asset_id,omitempty"`
	ResolvedAssetID string      `json:"resolved_asset_id,omitempty"`
	ResolvedAt      *time.Time  `json:"resolved_at,omitempty"`
	Detail          string      `json:"detail,omitempty"`
}

// CurrentPath is where the bytes are now.
func (i RecoveryItem) CurrentPath() string {
	if i.MovedTo != "" {
		return i.MovedTo
	}
	return i.Path
}

// Deletable reports whether the item's bytes may be deleted: staging, temp and
// unknown items, and Studio records that were not re-associated (a
// re-associated record is live Studio state; 9.3).
func (i RecoveryItem) Deletable() bool {
	switch i.Class {
	case ClassItemStaging, ClassItemTemp, ClassItemUnknown:
		return true
	case ClassItemStudio:
		return i.Disposition != DispReassociated
	case ClassItemTrash, ClassItemAssetSidecars, ClassItemLogs, ClassItemDerived:
		return false
	}
	return false
}

// Receipt is `quarantine/recovery/<receipt>.json`.
type Receipt struct {
	Format             int            `json:"format"`
	ReceiptID          string         `json:"receipt_id"`
	Event              RecoveryEvent  `json:"event"`
	RecordedAt         time.Time      `json:"recorded_at"`
	Actor              string         `json:"actor,omitempty"`
	RequestID          string         `json:"request_id,omitempty"`
	SourceRepositoryID string         `json:"source_repository_id"`
	RepositoryID       string         `json:"repository_id"`
	Trash              Summary        `json:"trash"`
	AssetSidecars      Summary        `json:"asset_sidecars"`
	Logs               Summary        `json:"logs"`
	Derived            Summary        `json:"derived"`
	Items              []RecoveryItem `json:"items"`
	ItemsTruncated     int            `json:"items_truncated,omitempty"`
}

func (r Receipt) validate() error {
	if _, err := id.Parse(r.ReceiptID); err != nil {
		return fmt.Errorf("%w: receipt_id is not a UUID", ErrReceipt)
	}
	switch r.Event {
	case EventOpen, EventRegisterCopy, EventAdopt, EventStartup:
	default:
		return fmt.Errorf("%w: unknown event %q", ErrReceipt, r.Event)
	}
	if r.RecordedAt.IsZero() {
		return fmt.Errorf("%w: missing recorded_at", ErrReceipt)
	}
	for _, it := range r.Items {
		if _, err := ParsePrivate(it.Path); err != nil {
			return fmt.Errorf("%w: item path %q: %w", ErrReceipt, it.Path, err)
		}
		if it.MovedTo != "" {
			if _, err := ParsePrivate(it.MovedTo); err != nil {
				return fmt.Errorf("%w: moved path %q: %w", ErrReceipt, it.MovedTo, err)
			}
		}
	}
	return nil
}

// Marshal is two-space indent with a trailing newline; the time is UTC.
func (r Receipt) Marshal() ([]byte, error) {
	r.Format = ReceiptFormat
	r.RecordedAt = r.RecordedAt.UTC()
	if err := r.validate(); err != nil {
		return nil, err
	}
	if r.Items == nil {
		r.Items = []RecoveryItem{}
	}
	b, err := json.MarshalIndent(r, "", "  ")
	return append(b, '\n'), err
}

// ParseReceipt reads a receipt; format 1 only.
func ParseReceipt(data []byte) (Receipt, error) {
	var h struct {
		Format *int `json:"format"`
	}
	if err := json.Unmarshal(data, &h); err != nil {
		return Receipt{}, fmt.Errorf("%w: %w", ErrReceipt, err)
	}
	if h.Format == nil || *h.Format != ReceiptFormat {
		return Receipt{}, fmt.Errorf("%w: format", ErrReceipt)
	}
	var r Receipt
	if err := json.Unmarshal(data, &r); err != nil {
		return Receipt{}, fmt.Errorf("%w: %w", ErrReceipt, err)
	}
	return r, r.validate()
}

// recoveryNamespace is the URL namespace UUID of RFC 4122.
var recoveryNamespace = [16]byte{0x6b, 0xa7, 0xb8, 0x11, 0x9d, 0xad, 0x11, 0xd1, 0x80, 0xb4, 0x00, 0xc0, 0x4f, 0xd4, 0x30, 0xc8}

// RecoveryItemID is the UUIDv5 in the URL namespace of
// `lumilio-recovery-item/<receiptID>/<path>` (9.1).
func RecoveryItemID(receiptID, itemPath string) string {
	h := sha1.New()
	h.Write(recoveryNamespace[:])
	h.Write([]byte("lumilio-recovery-item/" + receiptID + "/" + itemPath))
	s := h.Sum(nil)
	var u [16]byte
	copy(u[:], s[:16])
	u[6] = (u[6] & 0x0f) | 0x50
	u[8] = (u[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", u[0:4], u[4:6], u[6:8], u[8:10], u[10:16])
}
