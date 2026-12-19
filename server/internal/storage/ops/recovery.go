package ops

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"sort"
	"strings"
	"time"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/scan"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/storage/policy"
	"lumilio.dev/server/internal/storage/store"
)

// Refusals of a recovery read or decision (legacy: storage/recovery/service.go).
var (
	ErrItemNotFound     = errors.New("recovery item not found")
	ErrItemNotDeletable = errors.New("recovery item cannot be deleted from the inventory")
	// ErrRecoveryOffline is a Repository whose tree cannot be read now.
	ErrRecoveryOffline = errors.New("repository is not reachable")
)

// studioReadLimit bounds the read of one Studio record (DESIGN 11, 8 MiB).
const studioReadLimit = 8 << 20

// RecoveryItem is one listed file with its current state.
type RecoveryItem struct {
	repofs.RecoveryItem
	ReceiptID string
	// Present reports whether the bytes are where the receipt says they are.
	Present bool
	// Actions are the explicit decisions available: "export", "delete".
	Actions []string
}

// Inventory is what the Storage page shows for one Repository.
type Inventory struct {
	RepositoryID       id.ID
	Receipts           []repofs.Receipt // each without its items
	Items              []RecoveryItem
	TrashHeld          int64
	TrashHeldBytes     int64
	UnreadableReceipts []string
}

// openRecovery is the Repository a recovery read or decision works on: active,
// and its marker still names it (legacy: open, VerifyIdentity). A maintenance
// barrier is busy, not unavailable.
func (s *Service) openRecovery(dl wait.Deadline, rid id.ID) (store.Repo, repofs.Repo, error) {
	stamped, err := s.cfg.Catalog.StampedRepository(nil, s.cfg.Coordinator.Stamper(), dl, rid)
	if err != nil {
		return store.Repo{}, repofs.Repo{}, err
	}
	found := stamped.Value
	switch {
	case !found.Found:
		return store.Repo{}, repofs.Repo{}, fmt.Errorf("%w: %w", ErrRecoveryOffline, storage.ErrRepositoryNotFound)
	case found.Repo.Reachability == storage.ReachMaintenance:
		return store.Repo{}, repofs.Repo{}, fmt.Errorf("%w: %w: reachability is %s", ErrRecoveryOffline, storage.ErrRepositoryBusy, found.Repo.Reachability)
	case found.Repo.Reachability != storage.ReachActive:
		return store.Repo{}, repofs.Repo{}, fmt.Errorf("%w: reachability is %s", ErrRecoveryOffline, found.Repo.Reachability)
	}
	if rd := s.cfg.Lifecycle.ReadRepoMarker(found.Repo.Path); rd.State != repofs.MarkerValid || rd.Marker.ID() != rid {
		return store.Repo{}, repofs.Repo{}, fmt.Errorf("%w: the marker does not name this repository", ErrRecoveryOffline)
	}
	return found.Repo, lifecycleRepo(found.Repo, stamped.Cutover), nil
}

// describe reports an item with its presence. A Lstat refused admission by a
// barrier is the read's refusal, busy, not an absent file (legacy:
// recovery/service.go:659-662; DESIGN INV-52); any other Lstat failure is
// absent.
func (s *Service) describe(repo repofs.Repo, receiptID string, it repofs.RecoveryItem) (RecoveryItem, error) {
	out := RecoveryItem{RecoveryItem: it, ReceiptID: receiptID, Actions: []string{}}
	if it.Disposition == repofs.DispDeleted {
		return out, nil
	}
	current := it.CurrentPath()
	if it.Disposition == repofs.DispReassociated && it.ResolvedAssetID != "" {
		if a, err := id.Parse(it.ResolvedAssetID); err == nil {
			if p, err := repofs.StudioPath(a); err == nil {
				current = p.String()
			}
		}
	}
	if p, err := repofs.ParsePrivate(current); err == nil {
		e, err := s.cfg.Scan.Lstat(repo, p)
		if errors.Is(err, repofs.ErrBusy) {
			return RecoveryItem{}, fmt.Errorf("read recovery item %s: %w", it.ItemID, err)
		}
		if err == nil && e.Kind == repofs.KindFile {
			out.Present = true
		}
	}
	if out.Present && it.Disposition != repofs.DispReassociated {
		out.Actions = append(out.Actions, "export")
		if it.Deletable() {
			out.Actions = append(out.Actions, "delete")
		}
	}
	return out, nil
}

// Inventory reads the receipts of a reachable Repository and reports every
// listed item with its presence, plus the held Trash counts (legacy: Inventory).
func (s *Service) Inventory(dl wait.Deadline, rid id.ID) (Inventory, error) {
	inv := Inventory{RepositoryID: rid, Receipts: []repofs.Receipt{}, Items: []RecoveryItem{}, UnreadableReceipts: []string{}}
	counts, err := s.cfg.Catalog.Counts(nil, dl, rid)
	if err != nil {
		return inv, fmt.Errorf("count held trash: %w", err)
	}
	inv.TrashHeld, inv.TrashHeldBytes = counts.TrashHeld, counts.TrashHeldBytes
	_, repo, err := s.openRecovery(dl, rid)
	if err != nil {
		return inv, err
	}
	receipts, unreadable, err := s.cfg.Lifecycle.ListReceipts(repo)
	if err != nil {
		return inv, fmt.Errorf("read recovery receipts: %w", err)
	}
	inv.UnreadableReceipts = append(inv.UnreadableReceipts, unreadable...)
	for _, rc := range receipts {
		for _, it := range rc.Items {
			d, err := s.describe(repo, rc.ReceiptID, it)
			if err != nil {
				return inv, err
			}
			inv.Items = append(inv.Items, d)
		}
		rc.Items = nil
		inv.Receipts = append(inv.Receipts, rc)
	}
	sort.SliceStable(inv.Items, func(i, j int) bool {
		if inv.Items[i].Class != inv.Items[j].Class {
			return inv.Items[i].Class < inv.Items[j].Class
		}
		return inv.Items[i].Path < inv.Items[j].Path
	})
	return inv, nil
}

// findItem is the receipt and the described item of an item id.
func (s *Service) findItem(repo repofs.Repo, itemID string) (repofs.Receipt, RecoveryItem, error) {
	receipts, _, err := s.cfg.Lifecycle.ListReceipts(repo)
	if err != nil {
		return repofs.Receipt{}, RecoveryItem{}, fmt.Errorf("read recovery receipts: %w", err)
	}
	for _, rc := range receipts {
		for _, it := range rc.Items {
			if it.ItemID == itemID {
				d, err := s.describe(repo, rc.ReceiptID, it)
				if err != nil {
					return repofs.Receipt{}, RecoveryItem{}, err
				}
				return rc, d, nil
			}
		}
	}
	return repofs.Receipt{}, RecoveryItem{}, fmt.Errorf("%w: %s", ErrItemNotFound, itemID)
}

// ExportItem copies the bytes of one listed item to the writer begin returns,
// while the file is held open (legacy: OpenItem); the item is unchanged. begin
// is called once, after the Repository admitted the read and the file is open
// and before its first byte (so a refusal or an open failure is returned with
// nothing answered), with the item for the transport's headers; a refusal of
// it ends the call. An item whose
// bytes are not where the receipt says, or a reassociated record, has none to
// export.
func (s *Service) ExportItem(dl wait.Deadline, rid id.ID, itemID string, begin func(it RecoveryItem) (io.Writer, error)) error {
	_, repo, err := s.openRecovery(dl, rid)
	if err != nil {
		return err
	}
	_, it, err := s.findItem(repo, itemID)
	if err != nil {
		return err
	}
	if !it.Present || it.Disposition == repofs.DispReassociated {
		return fmt.Errorf("%w: %s has no exportable bytes", ErrItemNotFound, itemID)
	}
	p, err := repofs.ParsePrivate(it.CurrentPath())
	if err != nil {
		return err
	}
	out := &beginWriter{begin: func() (io.Writer, error) { return begin(it) }}
	err = s.cfg.Reads.WithStream(repo, p, func(f io.ReadSeeker, _, _ int64) error {
		_, err := io.Copy(out, f)
		return err
	})
	if err == nil && !out.began {
		// An empty file has no first byte to start the answer at.
		_, err = out.start()
	}
	return err
}

// beginWriter starts the answer on its first byte: the stream callback only
// copies into it, so what runs while the handle is held calls nothing captured
// (rule no-wait-holding-handle), and a refusal or an open failure still comes
// before anything is written.
type beginWriter struct {
	begin func() (io.Writer, error)
	w     io.Writer
	began bool
}

func (b *beginWriter) start() (io.Writer, error) {
	if b.began {
		return b.w, nil
	}
	w, err := b.begin()
	if err != nil {
		return nil, err
	}
	b.w, b.began = w, true
	return w, nil
}

func (b *beginWriter) Write(p []byte) (int, error) {
	w, err := b.start()
	if err != nil {
		return 0, err
	}
	return w.Write(p)
}

func (s *Service) settleItem(it *repofs.RecoveryItem, d repofs.Disposition, asset, detail string) {
	now := s.cfg.Clock.Now().UTC()
	it.Disposition, it.ResolvedAssetID, it.ResolvedAt, it.Detail = d, asset, &now, detail
}

// DeleteItem removes one listed file explicitly and records that in the receipt
// and the audit (legacy: DeleteItem). Only staging, temp, unknown and undecided
// Studio items can be deleted; a reassociated record is live Studio state.
func (s *Service) DeleteItem(dl wait.Deadline, req Request, rid id.ID, itemID string) (RecoveryItem, error) {
	found, repo, err := s.openRecovery(dl, rid)
	if err != nil {
		return RecoveryItem{}, err
	}
	lease, err := s.acquire(dl, access.Spec{Location: found.Location, Repositories: []id.ID{rid}})
	if err != nil {
		return RecoveryItem{}, err
	}
	defer lease.Release()
	rc, item, err := s.findItem(repo, itemID)
	if err != nil {
		return item, err
	}
	if item.Disposition == repofs.DispDeleted {
		return item, nil
	}
	if !item.Deletable() {
		return item, fmt.Errorf("%w: %s is %s", ErrItemNotDeletable, item.Class, item.Disposition)
	}
	if err := s.cfg.Lifecycle.DeleteRecoveryItem(repo, item.RecoveryItem); err != nil {
		if errors.Is(err, repofs.ErrNotDeletable) {
			return item, fmt.Errorf("%w: %w", ErrItemNotDeletable, err)
		}
		return item, fmt.Errorf("delete recovery item: %w", err)
	}
	for i := range rc.Items {
		if rc.Items[i].ItemID == itemID {
			s.settleItem(&rc.Items[i], repofs.DispDeleted, "", "")
			item.RecoveryItem = rc.Items[i]
		}
	}
	if err := s.cfg.Lifecycle.WriteReceipt(repo, rc); err != nil {
		return item, fmt.Errorf("record recovery item deletion: %w", err)
	}
	item.Present, item.Actions = false, []string{}
	actor := strings.TrimSpace(req.Actor)
	if err := s.cfg.Catalog.RecordAudit(Foreground, dl, storage.AuditInput{
		Actor: actor, ActorUserID: req.ActorUserID, RequestID: req.RequestID, Action: "recovery_item_deleted",
		TargetType: "repository", TargetID: rid.String(), Result: storage.AuditResultSucceeded,
		Details: map[string]any{"receipt_id": rc.ReceiptID, "item_id": itemID, "class": string(item.Class), "path": item.Path, "size": item.Size},
	}); err != nil {
		return item, err
	}
	return item, nil
}

// Recovery is the Studio re-association of the recovery area: what `trash-svc`'s
// `pass_reconcile` calls, per active Repository after its trash rebuild
// (DESIGN 11, "Where MatchStudio runs"). It has no route.
type Recovery interface {
	ReassociateStudio(dl wait.Deadline, repository id.ID) (StudioResult, error)
}

var _ Recovery = (*Service)(nil)

// StudioResult counts what one pass changed.
type StudioResult struct {
	Reassociated, Ambiguous int
}

// studioRecordHead is the part of a Studio record the decision reads.
type studioRecordHead struct {
	Version *int   `json:"version"`
	AssetID string `json:"asset_id"`
	Source  struct {
		StoragePath string  `json:"storage_path"`
		FileSize    int64   `json:"file_size"`
		Hash        *string `json:"hash"`
	} `json:"source"`
}

func decodeStudio(data []byte) policy.StudioRecord {
	var h studioRecordHead
	if json.Unmarshal(data, &h) != nil || h.Version == nil || *h.Version != repofs.StudioVersion {
		return policy.StudioRecord{}
	}
	return policy.StudioRecord{Decoded: true, Hash: h.Source.Hash, FileSize: h.Source.FileSize, SourcePath: h.Source.StoragePath}
}

// ReassociateStudio is the receipt half of the old Reconcile (legacy:
// recovery/service.go:243-513): per readable receipt, oldest first, and only
// while policy.StudioProven holds for that receipt's recorded_at, each
// `preserved` Studio item is read, matched on content (policy.MatchStudio) and
// applied as the contract says (contract/repository-format.md 8.3): the record
// is rewritten and published under its Asset, the receipt names the new record,
// and only then the old name is removed, so a crash at any point is finished by
// the next pass without a second move. A conflict at the new name leaves the item
// `preserved` and is returned. An item already at its Asset's name is settled
// `reassociated` without a write. It is safe to run at any time and repeatedly.
func (s *Service) ReassociateStudio(dl wait.Deadline, rid id.ID) (StudioResult, error) {
	var out StudioResult
	found, repo, err := s.openRecovery(dl, rid)
	if err != nil {
		return out, err
	}
	lease, err := s.acquire(dl, access.Spec{Location: found.Location, Repositories: []id.ID{rid}})
	if err != nil {
		return out, err
	}
	defer lease.Release()
	receipts, _, err := s.cfg.Lifecycle.ListReceipts(repo)
	if err != nil {
		return out, fmt.Errorf("read recovery receipts: %w", err)
	}
	for ri := range receipts {
		rc := &receipts[ri]
		changed := false
		persist := func() error {
			if err := s.cfg.Lifecycle.WriteReceipt(repo, *rc); err != nil {
				return fmt.Errorf("record Studio dispositions: %w", err)
			}
			changed = false
			return nil
		}
		proven, known := false, false
		for ii := range rc.Items {
			it := &rc.Items[ii]
			if it.Class != repofs.ClassItemStudio {
				continue
			}
			if it.Disposition == repofs.DispReassociated {
				// A crash between the receipt and the removal of the old name
				// leaves the superseded record behind; finish that here.
				if err := s.removeSuperseded(repo, *it); err != nil {
					return out, err
				}
				continue
			}
			if it.Disposition != repofs.DispPreserved {
				continue
			}
			if !known {
				if proven, err = s.studioProven(dl, rid, rc.RecordedAt); err != nil {
					return out, err
				}
				known = true
			}
			if !proven {
				break
			}
			outcome, err := s.reassociate(dl, repo, found, it, persist)
			if err != nil {
				return out, err
			}
			// reassociate answers preserved (it waits), reassociated, ambiguous
			// or unreadable, and nothing else.
			if outcome == repofs.DispPreserved {
				continue
			}
			changed = true
			if outcome == repofs.DispReassociated {
				out.Reassociated++
			} else {
				out.Ambiguous++
			}
		}
		if changed {
			if err := persist(); err != nil {
				return out, err
			}
		}
	}
	return out, nil
}

// studioProven reads the two facts policy.StudioProven decides on: the latest
// scan of the Repository and whether any entry waits for its hash.
func (s *Service) studioProven(dl wait.Deadline, rid id.ID, recordedAt time.Time) (bool, error) {
	latest, err := s.cfg.Catalog.LatestScan(nil, dl, rid)
	if err != nil {
		return false, err
	}
	pending, err := s.cfg.Catalog.PendingHash(nil, dl, rid)
	if err != nil {
		return false, err
	}
	f := policy.ScanFacts{Found: latest.ID != id.ID{}, Completed: latest.State == scan.ScanCompleted}
	if latest.FinishedAt != nil {
		f.FinishedAt = *latest.FinishedAt
	}
	return policy.StudioProven(f, recordedAt, pending), nil
}

// removeSuperseded drops the old name of a reassociated record when the new one
// is in place.
func (s *Service) removeSuperseded(repo repofs.Repo, it repofs.RecoveryItem) error {
	if it.ResolvedAssetID == "" {
		return nil
	}
	newName, ok := studioName(it.ResolvedAssetID)
	if !ok || it.Path == newName.String() {
		return nil // no new record to wait for, or the item is already at its Asset's name
	}
	old, ok := privatePath(it.Path)
	if !ok {
		return nil // not a portable name: nothing of ours to remove
	}
	oldAsset, ok := repofs.StudioAsset(old)
	if !ok {
		return nil
	}
	if _, err := s.cfg.Scan.Lstat(repo, newName); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil // the new record is not in place: the old one stays
		}
		return err
	}
	if err := s.cfg.Lifecycle.RemoveStudio(repo, oldAsset); err != nil {
		return fmt.Errorf("remove superseded Studio record: %w", err)
	}
	return nil
}

// reassociate decides and applies one preserved Studio record (legacy:
// reassociate). It returns the item's new disposition, or `preserved` when the
// decision must wait.
func (s *Service) reassociate(dl wait.Deadline, repo repofs.Repo, found store.Repo, it *repofs.RecoveryItem, persist func() error) (repofs.Disposition, error) {
	cat := s.cfg.Catalog
	source, portable := privatePath(it.Path)
	if !portable {
		s.settleItem(it, repofs.DispAmbiguous, "", "record path is not portable")
		return repofs.DispAmbiguous, nil
	}
	data, err := s.cfg.Lifecycle.ReadPrivate(repo, source, studioReadLimit)
	if errors.Is(err, fs.ErrNotExist) {
		return repofs.DispPreserved, nil // a record that vanished stays undecided
	}
	if err != nil {
		return repofs.DispPreserved, fmt.Errorf("read Studio record %s: %w", it.Path, err)
	}
	rec := decodeStudio(data)
	var content []policy.ContentEntry
	if hash, size, ok := rec.Content(); ok {
		entries, err := cat.PresentByContent(nil, dl, repo.ID, hash, size)
		if err != nil {
			return repofs.DispPreserved, err
		}
		for _, e := range entries {
			content = append(content, policy.ContentEntry{Asset: e.AssetID, Path: e.Path})
		}
	}
	// A different file at the record's source path means the source was
	// replaced; the record is not applied to whatever stands there now.
	var src policy.SourceEntry
	if mp, perr := repofs.ParseMedia(rec.SourcePath); perr == nil {
		if key, kerr := repo.Rules.Key(mp); kerr == nil {
			live, ok, err := cat.LiveEntryByKey(nil, dl, repo.ID, key)
			if err != nil {
				return repofs.DispPreserved, err
			}
			src = policy.SourceEntry{Live: ok, File: ok && live.Kind == asset.File, Asset: live.AssetID}
		}
	}
	m := policy.MatchStudio(rec, content, src)
	switch m.Outcome {
	case policy.StudioUnreadable:
		s.settleItem(it, repofs.DispUnreadable, "", m.Detail)
		return repofs.DispUnreadable, nil
	case policy.StudioAmbiguous:
		s.settleItem(it, repofs.DispAmbiguous, "", m.Detail)
		return repofs.DispAmbiguous, nil
	case policy.StudioReassociate:
	}
	target, err := repofs.StudioPath(m.Asset)
	if err != nil {
		return repofs.DispPreserved, err
	}
	if target.String() == source.String() {
		s.settleItem(it, repofs.DispReassociated, m.Asset.String(), "")
		return repofs.DispReassociated, nil
	}
	rewritten, err := repofs.RewriteStudio(data, m.Asset, m.Path)
	if err != nil {
		s.settleItem(it, repofs.DispUnreadable, "", err.Error())
		return repofs.DispUnreadable, nil
	}
	if err := s.cfg.Lifecycle.PublishStudio(repo, m.Asset, rewritten); err != nil {
		// A different record already at the Asset's name: the item stays
		// `preserved` and the conflict is returned (DESIGN 11).
		return repofs.DispPreserved, fmt.Errorf("write reassociated Studio record: %w", err)
	}
	// The receipt names the new record before the old name goes, so a crash
	// here is finished by the next pass.
	s.settleItem(it, repofs.DispReassociated, m.Asset.String(), "")
	if err := persist(); err != nil {
		it.Disposition, it.ResolvedAssetID, it.ResolvedAt, it.Detail = repofs.DispPreserved, "", nil, ""
		return repofs.DispPreserved, err
	}
	if oldAsset, ok := repofs.StudioAsset(source); ok {
		if err := s.cfg.Lifecycle.RemoveStudio(repo, oldAsset); err != nil {
			return repofs.DispPreserved, fmt.Errorf("remove superseded Studio record: %w", err)
		}
	}
	if err := cat.RecordAudit(Background, dl, storage.AuditInput{
		Actor: "server", Action: "studio_reassociated", TargetType: "asset", TargetID: m.Asset.String(),
		Result: storage.AuditResultSucceeded,
		Details: map[string]any{
			"repository_id": repo.ID.String(), "record": it.Path, "previous_asset_id": decodeAssetID(data), "source_path": m.Path,
		},
	}); err != nil {
		s.log.Warn("audit Studio re-association", "asset", m.Asset.String(), "error", err)
	}
	return repofs.DispReassociated, nil
}

func decodeAssetID(data []byte) string {
	var h studioRecordHead
	_ = json.Unmarshal(data, &h)
	return h.AssetID
}

// privatePath parses a private path of a receipt; ok is false for one that is
// not portable.
func privatePath(p string) (repofs.Path, bool) {
	v, err := repofs.ParsePrivate(p)
	return v, err == nil
}

// studioName is the path of the Studio record of an Asset id given as text.
func studioName(asset string) (repofs.Path, bool) {
	a, err := id.Parse(asset)
	if err != nil {
		return repofs.Path{}, false
	}
	p, err := repofs.StudioPath(a)
	return p, err == nil
}
