package repofs

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"sort"
	"strings"
	"time"

	"lumilio.dev/server/internal/kernel/id"
)

// Move is one `work/` file the receipt plans to move out.
type Move struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// Plan is the inventory of a Repository's private state: the receipt that
// lists it and the moves it plans (9.2). An empty plan writes nothing.
type Plan struct {
	Receipt           *Receipt
	Moves             []Move
	PrivateRootAbsent bool
}

// Empty: nothing to record.
func (p Plan) Empty() bool { return p.Receipt == nil }

// ReceiptID is the receipt's id, or "" for an empty plan.
func (p Plan) ReceiptID() string {
	if p.Receipt == nil {
		return ""
	}
	return p.Receipt.ReceiptID
}

// PlanInput is what an inventory is made for.
type PlanInput struct {
	Event              RecoveryEvent
	Actor              string
	RequestID          string
	SourceRepositoryID id.ID
	RepositoryID       id.ID
	Now                time.Time
}

// workFileClass: files under `work/tmp` are temp, the rest staging.
func workFileClass(p Path) StateClass {
	if strings.HasPrefix(p.String(), TempDirPath().String()+"/") {
		return ClassItemTemp
	}
	return ClassItemStaging
}

// PlanPreservation walks `.lumilio/` and lists what a registration must
// preserve (9.2). Nothing is changed. A private tree that is absent or empty
// has no receipt (9).
func (l LifecycleFS) PlanPreservation(repo Repo, in PlanInput) (Plan, error) {
	var plan Plan
	err := l.c.run(repo, func(t *tree) error {
		if err := t.requireRealDirs(PrivateRoot); err != nil {
			return err
		}
		top, err := t.readDir(PrivateRoot)
		if errors.Is(err, fs.ErrNotExist) {
			plan = Plan{PrivateRootAbsent: true}
			return nil
		}
		if err != nil {
			return fmt.Errorf("read repository private state: %w", err)
		}
		if len(top) == 0 {
			return nil
		}
		receiptUUID := l.c.env.ids().New()
		rid := receiptUUID.String()
		rc := Receipt{Format: ReceiptFormat, ReceiptID: rid, Event: in.Event, RecordedAt: in.Now.UTC(), Actor: in.Actor,
			RequestID: in.RequestID, SourceRepositoryID: in.SourceRepositoryID.String(), RepositoryID: in.RepositoryID.String(), Items: []RecoveryItem{}}
		recDir := RecoveryDir().String()
		if err := t.requireRealDirs(recDir); err != nil {
			return err
		}
		known := map[string]bool{}
		if des, err := t.readDir(recDir); err == nil {
			for _, de := range des {
				if !de.IsDir() && strings.HasSuffix(de.Name(), ".json") {
					known[strings.TrimSuffix(de.Name(), ".json")] = true
				}
			}
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		knownReceipt := func(name string, dir bool) bool {
			rest, ok := strings.CutPrefix(name, recDir+"/")
			if !ok || strings.Contains(rest, "/") {
				return false
			}
			if dir {
				return known[rest]
			}
			return strings.HasSuffix(rest, ".json") && known[strings.TrimSuffix(rest, ".json")]
		}
		add := func(it RecoveryItem) {
			if len(rc.Items) >= RecoveryItemLimit {
				rc.ItemsTruncated++
				return
			}
			it.ItemID = RecoveryItemID(rid, it.Path)
			rc.Items = append(rc.Items, it)
		}
		var moves []Move
		walk := fs.WalkDir(t.root.FS(), PrivateRoot, func(name string, de fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if name == PrivateRoot {
				return nil
			}
			if de.IsDir() {
				if knownReceipt(name, true) {
					return fs.SkipDir
				}
				return nil
			}
			info, err := de.Info()
			if err != nil {
				return err
			}
			if !info.Mode().IsRegular() {
				add(RecoveryItem{Class: ClassItemUnknown, Path: name, Disposition: DispPreserved, Detail: "not a regular file"})
				return nil
			}
			it := RecoveryItem{Path: name, Size: info.Size(), MtimeNs: info.ModTime().UnixNano(), Disposition: DispPreserved}
			parsed, perr := ParsePrivate(name)
			if perr != nil {
				it.Class, it.Detail = ClassItemUnknown, "path is not portable"
				add(it)
				return nil //nolint:nilerr // the item is the report
			}
			rest := strings.TrimPrefix(name, PrivateRoot+"/")
			_, below, _ := strings.Cut(rest, "/")
			switch Classify(parsed) {
			case ClassTrash:
				if strings.HasPrefix(below, "info/") || strings.HasPrefix(below, "files/") {
					rc.Trash.add(info.Size())
					return nil
				}
				it.Class = ClassItemUnknown
				add(it)
			case ClassUser:
				if _, sc := AssetSidecarEntry(parsed); sc {
					rc.AssetSidecars.add(info.Size())
					return nil
				}
				if !IsStudioRecord(parsed) {
					it.Class = ClassItemUnknown
					add(it)
					return nil
				}
				it.Class = ClassItemStudio
				data, err := t.readAllBounded(name, 8<<20)
				if err != nil {
					return err
				}
				if asset, herr := StudioHeader(data); herr != nil {
					it.Disposition, it.Detail = DispUnreadable, herr.Error()
				} else {
					it.AssetID = asset.String()
				}
				add(it)
			case ClassWork:
				dest, derr := RecoveryMovedPath(receiptUUID, parsed)
				if derr != nil {
					it.Class, it.Detail = ClassItemUnknown, "path is not portable"
					add(it)
					return nil //nolint:nilerr // the item is the report
				}
				it.Class, it.Disposition, it.MovedTo = workFileClass(parsed), DispMoved, dest.String()
				moves = append(moves, Move{From: name, To: dest.String()})
				add(it)
			case ClassQuarantine:
				if knownReceipt(name, false) {
					return nil
				}
				if strings.HasPrefix(name, QuarantineUploadsDir().String()+"/") {
					it.Class = ClassItemStaging
					add(it)
					return nil
				}
				it.Class, it.Detail = ClassItemUnknown, "left by an earlier build"
				add(it)
			case ClassLogs:
				rc.Logs.add(info.Size())
			case ClassCache:
				rc.Derived.add(info.Size())
			case ClassUnknown:
				it.Class = ClassItemUnknown
				add(it)
			}
			return nil
		})
		if walk != nil {
			return fmt.Errorf("inventory repository private state: %w", walk)
		}
		plan = Plan{Receipt: &rc, Moves: moves}
		return nil
	})
	return plan, err
}

// ApplyPreservation writes the receipt first, then makes the moves (hard link,
// then remove; directories 0700); an interrupted move is finished by running
// it again, and a staged file's now-empty session directory is removed (9.2).
func (l LifecycleFS) ApplyPreservation(repo Repo, plan Plan) error {
	if plan.Empty() {
		return nil
	}
	return l.c.run(repo, func(t *tree) error {
		rid, err := id.Parse(plan.ReceiptID())
		if err != nil {
			return err
		}
		receiptPath, err := RecoveryReceiptPath(rid)
		if err != nil {
			return err
		}
		if err := t.requireRealDirs(RecoveryDir().String()); err != nil {
			return err
		}
		if err := t.mkdirs(RecoveryDir().String(), privateDir); err != nil {
			return fmt.Errorf("create recovery directory: %w", err)
		}
		if ok, err := t.exists(receiptPath.String()); err != nil {
			return err
		} else if !ok {
			data, err := plan.Receipt.Marshal()
			if err != nil {
				return err
			}
			// The first write goes through a same-directory temp
			// `<receipt>.json.tmp-<uuid>`, fsynced, renamed, then the directory (9.1).
			tmp := receiptPath.String() + ".tmp-" + l.c.env.ids().New().String()
			if err := t.createExclusive(tmp, data, publicFile); err != nil {
				return fmt.Errorf("write recovery receipt: %w", err)
			}
			if err := t.root.Rename(tmp, receiptPath.String()); err != nil {
				_ = t.root.Remove(tmp)
				return fmt.Errorf("write recovery receipt: %w", err)
			}
			_ = t.syncDir(path.Dir(receiptPath.String()))
		}
		if len(plan.Moves) > 0 {
			dir, _ := RecoveryReceiptDir(rid)
			if err := t.mkdirs(dir.String(), privateDir); err != nil {
				return err
			}
		}
		for _, mv := range plan.Moves {
			if err := t.mkdirs(path.Dir(mv.To), privateDir); err != nil {
				return err
			}
			if err := t.moveFinishing(mv.From, mv.To); err != nil {
				return fmt.Errorf("preserve staging %s: %w", mv.From, err)
			}
			if _, err := ParseStaged(mv.From); err == nil {
				_ = t.root.Remove(path.Dir(mv.From)) // only if empty
			}
		}
		return nil
	})
}

// moveFinishing is a receipt move that accepts a move already finished (the
// destination holds the file and the source is gone) and finishes one the
// crash interrupted between its link and its unlink (both names are one file;
// 9.2). It is the only place that finishes an interrupted move.
func (t *tree) moveFinishing(from, to string) error {
	src, serr := t.root.Lstat(from)
	dst, derr := t.root.Lstat(to)
	switch {
	case derr == nil && errors.Is(serr, fs.ErrNotExist):
		return nil
	case derr == nil && serr == nil && os.SameFile(src, dst):
		if err := t.root.Remove(from); err != nil {
			return err
		}
		_ = t.syncDir(path.Dir(from))
		return nil
	}
	_, err := t.moveNoReplace(from, to, moveOpts{copyFallback: true})
	return err
}

// RollbackPreservation undoes ApplyPreservation of a plan whose registration
// failed: the files move back, the receipt and its empty directories go. A
// fresh private root is removed whole.
func (l LifecycleFS) RollbackPreservation(repo Repo, plan Plan) error {
	return l.c.run(repo, func(t *tree) error {
		if plan.PrivateRootAbsent {
			err := t.root.RemoveAll(PrivateRoot)
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				return fmt.Errorf("remove fresh repository private state: %w", err)
			}
			return nil
		}
		if plan.Empty() {
			return nil
		}
		var failures []error
		for i := len(plan.Moves) - 1; i >= 0; i-- {
			mv := plan.Moves[i]
			if _, err := t.root.Lstat(mv.To); errors.Is(err, fs.ErrNotExist) {
				if _, serr := t.root.Lstat(mv.From); serr == nil {
					continue // never moved
				}
				failures = append(failures, fmt.Errorf("staging %s is missing from both locations", mv.From))
				continue
			}
			if err := t.mkdirs(path.Dir(mv.From), privateDir); err != nil {
				failures = append(failures, err)
				continue
			}
			if err := t.moveFinishing(mv.To, mv.From); err != nil {
				failures = append(failures, fmt.Errorf("restore staging %s: %w", mv.From, err))
			}
		}
		if len(failures) > 0 {
			return errors.Join(failures...)
		}
		rid, err := id.Parse(plan.ReceiptID())
		if err != nil {
			return err
		}
		rp, _ := RecoveryReceiptPath(rid)
		rd, _ := RecoveryReceiptDir(rid)
		if err := t.root.Remove(rp.String()); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("remove recovery receipt: %w", err)
		}
		t.removeEmptyTree(rd.String())
		_ = t.root.Remove(RecoveryDir().String())
		_ = t.root.Remove(path.Join(PrivateRoot, string(ClassQuarantine)))
		return nil
	})
}

func (t *tree) removeEmptyTree(name string) {
	des, err := t.readDir(name)
	if err != nil {
		return
	}
	for _, de := range des {
		if de.IsDir() {
			t.removeEmptyTree(path.Join(name, de.Name()))
		}
	}
	_ = t.root.Remove(name)
}

// ListReceipts reads `quarantine/recovery/*.json`, oldest first; names of
// receipts that are unreadable or whose name differs from their id are listed
// apart and never parsed further (9.2).
func (l LifecycleFS) ListReceipts(repo Repo) (receipts []Receipt, unreadable []string, err error) {
	err = l.c.run(repo, func(t *tree) error {
		var err error
		receipts, unreadable, err = t.listReceipts()
		return err
	})
	return
}

func (t *tree) listReceipts() (receipts []Receipt, unreadable []string, err error) {
	dir := RecoveryDir().String()
	if err := t.requireRealDirs(dir); err != nil {
		return nil, nil, err
	}
	des, err := t.readDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, fmt.Errorf("read recovery receipts: %w", err)
	}
	for _, de := range des {
		if de.IsDir() || !strings.HasSuffix(de.Name(), ".json") {
			continue
		}
		data, err := t.readAllBounded(path.Join(dir, de.Name()), 16<<20)
		if err != nil {
			return nil, nil, err
		}
		rc, perr := ParseReceipt(data)
		if perr != nil || rc.ReceiptID+".json" != de.Name() {
			unreadable = append(unreadable, de.Name())
			continue
		}
		receipts = append(receipts, rc)
	}
	sort.Slice(receipts, func(i, j int) bool {
		if !receipts[i].RecordedAt.Equal(receipts[j].RecordedAt) {
			return receipts[i].RecordedAt.Before(receipts[j].RecordedAt)
		}
		return receipts[i].ReceiptID < receipts[j].ReceiptID
	})
	return receipts, unreadable, nil
}

// WriteReceipt rewrites a receipt through the general atomic private write
// (disposition changes, item delete, start-up receipts; 9.1).
func (l LifecycleFS) WriteReceipt(repo Repo, rc Receipt) error {
	return l.c.run(repo, func(t *tree) error { return t.writeReceipt(rc, l.c.env.ids()) })
}

func (t *tree) writeReceipt(rc Receipt, ids id.Source) error {
	data, err := rc.Marshal()
	if err != nil {
		return err
	}
	rid, err := id.Parse(rc.ReceiptID)
	if err != nil {
		return err
	}
	p, err := RecoveryReceiptPath(rid)
	if err != nil {
		return err
	}
	if err := t.mkdirs(RecoveryDir().String(), privateDir); err != nil {
		return err
	}
	return t.atomicWrite(p.String(), data, publicFile, ids)
}

// PublishStudio publishes a re-associated Studio record under the new Asset's
// name, immutably (0644): identical bytes already there are accepted, other
// bytes are ErrImmutableConflict and nothing moves (8.3).
func (l LifecycleFS) PublishStudio(repo Repo, asset id.ID, data []byte) error {
	p, err := StudioPath(asset)
	if err != nil {
		return err
	}
	return l.c.run(repo, func(t *tree) error {
		_, err := t.publishImmutable(p.String(), data, publicFile, l.c.env.ids())
		return err
	})
}

// RemoveStudio removes the old name of a re-associated Studio record, after the
// receipt names the new record; already gone is not an error.
func (l LifecycleFS) RemoveStudio(repo Repo, asset id.ID) error {
	p, err := StudioPath(asset)
	if err != nil {
		return err
	}
	return l.c.run(repo, func(t *tree) error {
		if err := t.root.Remove(p.String()); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	})
}

// ReadPrivate reads a private file (a Studio record, a recovery item to export).
func (l LifecycleFS) ReadPrivate(repo Repo, p Path, limit int64) ([]byte, error) {
	if !p.IsPrivate() {
		return nil, ErrPathNamespace
	}
	var data []byte
	err := l.c.run(repo, func(t *tree) error {
		var err error
		data, err = t.readAllBounded(p.String(), limit)
		return err
	})
	return data, err
}

// ErrNotDeletable: a recovery item the receipt does not allow to be deleted, or
// whose bytes are a directory.
var ErrNotDeletable = errors.New("repofs: not a deletable recovery item")

// DeleteRecoveryItem removes the bytes of one recovery item (9.3); the caller
// marks the item deleted in its receipt. Whether the item may go is its class
// and disposition (RecoveryItem.Deletable, legacy `deletable`); the removal is
// a plain Remove of where the bytes are now. Only a private path that is not a
// directory is removed. Already gone is not an error.
func (l LifecycleFS) DeleteRecoveryItem(repo Repo, item RecoveryItem) error {
	if !item.Deletable() {
		return fmt.Errorf("%w: %s is %s", ErrNotDeletable, item.Class, item.Disposition)
	}
	p, err := ParsePrivate(item.CurrentPath())
	if err != nil {
		return err
	}
	s := p.String()
	return l.c.run(repo, func(t *tree) error {
		info, err := t.root.Lstat(s)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if info.IsDir() {
			return fmt.Errorf("%w: %s is a directory", ErrNotDeletable, p)
		}
		return t.root.Remove(s)
	})
}

// WorkRecovery is the input of the start-up `work/` recovery (DESIGN 8.2 step 5).
type WorkRecovery struct {
	Now     time.Time                // recorded_at, from the generation's clock
	Pending func(session id.ID) bool // a pending staging commit names the session; nil is refused
}

// WorkRecovered is what one RecoverWork did.
type WorkRecovered struct {
	ReceiptID string   // "" when no receipt was written
	Listed    int      // files the new receipt moves (items plus items_truncated)
	Finished  int      // moves of earlier receipts this call finished
	Repaired  []string // layout entries step (0) created, in Init order
}

// ErrWorkRecovery: RecoverWork refused its input or found an entry under
// `work/` it cannot list; nothing was written.
var ErrWorkRecovery = errors.New("repofs: work recovery refused")

type workMove struct {
	from, to string
	finished bool // an earlier receipt planned it
}

// RecoverWork moves every `work/` file nothing can finish to the recovery area
// under a start-up receipt, and finishes the moves earlier receipts planned
// (DESIGN 8.2 step 5, contract 9). The order is plan, receipt, moves, so a
// crash between the receipt and the moves is finished by the next call. A file
// of an upload session stays when Pending(session) or the session has a
// `session.json`; an entry that is not a regular file or not a portable path
// fails the call before anything is written.
func (l LifecycleFS) RecoverWork(repo Repo, in WorkRecovery) (WorkRecovered, error) {
	var out WorkRecovered
	if in.Pending == nil {
		return out, fmt.Errorf("%w: no Pending", ErrWorkRecovery)
	}
	err := l.c.run(repo, func(t *tree) error {
		// (0) the layout: validate, refuse what is not repairable, create what
		// is missing (legacy recovery/startup.go:72-85). The private walks'
		// directories are checked before anything is written.
		rep, err := validateTree(repo.Dir)
		if err != nil {
			return fmt.Errorf("%w: %w", ErrTreeUnrepairable, err)
		}
		if !rep.Repairable() {
			return fmt.Errorf("%w: wrong kind %v, inaccessible %v", ErrTreeUnrepairable, rep.WrongKind, rep.Inaccessible)
		}
		for _, d := range []string{path.Join(PrivateRoot, string(ClassWork)), RecoveryDir().String()} {
			if err := t.requireRealDirs(d); err != nil {
				return err
			}
		}
		if len(rep.Missing) > 0 {
			if err := initTree(repo.Dir); err != nil {
				return err
			}
			out.Repaired = rep.Missing
		}
		receipts, _, err := t.listReceipts()
		if err != nil {
			return err
		}
		// (a) later receipts replace earlier ones' plans for a path.
		planned := map[string]string{}
		workPrefix := path.Join(PrivateRoot, string(ClassWork)) + "/"
		recPrefix := RecoveryDir().String() + "/"
		for _, rc := range receipts {
			for _, it := range rc.Items {
				if it.Disposition == DispMoved && it.MovedTo != "" &&
					strings.HasPrefix(it.Path, workPrefix) && strings.HasPrefix(it.MovedTo, recPrefix) {
					planned[it.Path] = it.MovedTo
				}
			}
		}
		// (b) the walk, in lexical order.
		receiptUUID := l.c.env.ids().New()
		rid := receiptUUID.String()
		rc := Receipt{Format: ReceiptFormat, ReceiptID: rid, Event: EventStartup, RecordedAt: in.Now.UTC(), Actor: "system",
			SourceRepositoryID: repo.ID.String(), RepositoryID: repo.ID.String(), Items: []RecoveryItem{}}
		var moves []workMove
		newItems := 0
		walkErr := fs.WalkDir(t.root.FS(), strings.TrimSuffix(workPrefix, "/"), func(name string, de fs.DirEntry, err error) error {
			if errors.Is(err, fs.ErrNotExist) && name == strings.TrimSuffix(workPrefix, "/") {
				return fs.SkipAll
			}
			if err != nil {
				return err
			}
			if de.IsDir() {
				return nil
			}
			info, err := de.Info()
			if err != nil {
				return err
			}
			if !info.Mode().IsRegular() {
				return fmt.Errorf("%w: %s is not a regular file", ErrWorkRecovery, name)
			}
			parsed, perr := ParsePrivate(name)
			if perr != nil {
				return fmt.Errorf("%w: %s: %w", ErrWorkRecovery, name, perr)
			}
			if to, ok := planned[name]; ok {
				moves = append(moves, workMove{from: name, to: to, finished: true})
				return nil
			}
			if staged, serr := ParseStaged(name); serr == nil {
				if session, ok := StagedSession(staged); ok {
					if in.Pending(session) {
						return nil
					}
					if mp, merr := UploadManifestPath(session); merr == nil {
						if ok, err := t.exists(mp.String()); err != nil {
							return err
						} else if ok {
							return nil
						}
					}
				}
			}
			dest, derr := RecoveryMovedPath(receiptUUID, parsed)
			if derr != nil {
				return fmt.Errorf("%w: %s: %w", ErrWorkRecovery, name, derr)
			}
			moves = append(moves, workMove{from: name, to: dest.String()})
			newItems++
			if len(rc.Items) >= RecoveryItemLimit {
				rc.ItemsTruncated++
				return nil
			}
			rc.Items = append(rc.Items, RecoveryItem{ItemID: RecoveryItemID(rid, name), Class: workFileClass(parsed), Path: name,
				Size: info.Size(), MtimeNs: info.ModTime().UnixNano(), Disposition: DispMoved, MovedTo: dest.String()})
			return nil
		})
		if walkErr != nil {
			return fmt.Errorf("walk work: %w", walkErr)
		}
		// (c) the receipt first, only for a new item.
		if newItems > 0 {
			if err := t.writeReceipt(rc, l.c.env.ids()); err != nil {
				return fmt.Errorf("write startup receipt: %w", err)
			}
			out.ReceiptID, out.Listed = rid, newItems
		}
		// (d) the moves.
		for _, mv := range moves {
			if err := t.mkdirs(path.Dir(mv.to), privateDir); err != nil {
				return err
			}
			if err := t.moveFinishing(mv.from, mv.to); err != nil {
				return fmt.Errorf("recover work %s: %w", mv.from, err)
			}
			if mv.finished {
				out.Finished++
			}
			if _, err := ParseStaged(mv.from); err == nil {
				_ = t.root.Remove(path.Dir(mv.from)) // only if empty
			}
		}
		return nil
	})
	return out, err
}
