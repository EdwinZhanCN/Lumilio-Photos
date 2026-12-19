package ops

import (
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"time"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/proof"
	"lumilio.dev/server/internal/kernel/table"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/scan"
	scanstore "lumilio.dev/server/internal/scan/store"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
	"lumilio.dev/server/internal/work"
	"lumilio.dev/server/internal/work/states"
)

// Turn is what one bounded walk turn did (legacy: scan.TurnResult).
type Turn struct {
	Scan id.ID
	// State is the scan's state after the turn; zero when there was no scan.
	State scan.ScanState
	// More is true while the scan is queued or running: a caller keeps turning,
	// or waits for NotBefore when it is not zero.
	More      bool
	NotBefore time.Time
}

// The reasons a name is reported rather than indexed (legacy: walk.go diff).
const nestedMarker = repofs.RepoMarkerName

// RunTurn advances a Repository's scan by one bounded turn (legacy: walk.go
// RunTurn): it starts the queued scan when none is running and it is due, walks
// directories until the turn's budget is spent, and finishes the scan when the
// walk is done. A Repository that cannot be opened now is a refusal the
// delivery snoozes on; one whose root or marker cannot be read ends the scan
// `offline`.
//
// A write of the turn's scan that the scan's own machine refuses because the
// scan is no longer running (a Repository relocation ended it, or a cancel, in
// the middle of the turn: `cancelled`, `completed`, `offline` or `failed` x
// `progress`, `sweep` or an ending) is not an error: nothing was written and the
// turn answers More, so the next turn starts the queued scan the relocation
// left (amendment 477; legacy: walk.go:183-191 ignored the zero rows its UPDATE
// matched).
func (s *Service) RunTurn(dl wait.Deadline, rid id.ID) (Turn, error) {
	turn, err := s.runTurn(dl, rid)
	if err != nil && scanRefused(err) {
		return Turn{More: true}, nil
	}
	return turn, err
}

// scanRefused reports a refusal of a cell of the machine repository-scan.
func scanRefused(err error) bool {
	var r *table.Refusal
	return errors.As(err, &r) && r.Machine == scan.ScanTable.Name()
}

func (s *Service) runTurn(dl wait.Deadline, rid id.ID) (Turn, error) {
	cat := s.cfg.Catalog
	begun, err := cat.Begin(dl, rid)
	if err != nil {
		return Turn{}, err
	}
	if begun.Scan == nil {
		return Turn{}, nil
	}
	sc := *begun.Scan
	if begun.Wait != nil {
		return Turn{Scan: sc.ID, State: scan.ScanQueued, More: true, NotBefore: *begun.Wait}, nil
	}
	result := Turn{Scan: sc.ID, State: sc.State, More: true}
	if sc.CancelRequested {
		return s.finish(dl, sc, scan.Cancelled, scan.Counters{}, nil)
	}
	stamped, err := cat.Repository(nil, s.cfg.Stamper, dl, rid)
	if err != nil {
		return result, err
	}
	found := stamped.Value
	if !found.Found {
		return result, storage.ErrRepositoryNotFound
	}
	// The row's reachability is not decided here: the handle carries it, and
	// the walk's first ScanFS call answers it after the barrier admitted the
	// handle (DESIGN 11, amendment 529; legacy: repository_fs.go:124-139). A
	// row that is not active is that call's ErrOffline, which ends the turn
	// `offline` below; a row in maintenance, or any row under a barrier, is
	// ErrBusy, a turn error the delivery snoozes.
	t := &walk{s: s, dl: dl, scan: sc, repo: found.Repo, handle: handle(found.Repo, stamped.Cutover), started: s.now()}
	if t.scope, err = t.resolveScope(sc.Scope); err != nil {
		return result, err
	}
	if t.pos, err = t.rebuild(); err != nil {
		if isOffline(err) {
			return s.finish(dl, sc, scan.WentOffline, scan.Counters{}, nil)
		}
		return result, err
	}
	for {
		directory, ok := t.pos.Next()
		if !ok {
			return s.finish(dl, sc, scan.Done, t.pending, scan.FollowUp(t.deferredDirs, t.latestSettle))
		}
		if err := t.directory(directory); err != nil {
			switch {
			case isOffline(err):
				return s.finish(dl, sc, scan.WentOffline, t.pending, nil)
			case errors.Is(err, scan.ErrInvalid):
				// A batch the plan could not have made fails every time: the
				// scan ends `failed` (E223).
				//
				// TODO(port): E223 finishes a scan `failed` on a non-retryable
				// catalog error, and the catalog classifies none as retryable or
				// not (no predicate exists). This is the one cause that is certain;
				// every other error leaves the scan as it is and the delivery
				// retries.
				s.log.Error("scan failed", "scan", sc.ID.String(), "repository", rid.String(), "error", err)
				return s.finish(dl, sc, scan.Failed, t.pending, nil)
			}
			return result, err
		}
		if t.files >= s.cfg.TurnFiles || s.now().Sub(t.started) >= s.cfg.TurnDuration {
			return result, t.flush()
		}
	}
}

func (s *Service) finish(dl wait.Deadline, sc scan.Scan, o scan.Outcome, pending scan.Counters, follow *scan.SettleFollowUp) (Turn, error) {
	ended, err := s.cfg.Catalog.Finish(dl, scanstore.Ending{Scan: sc.ID, Outcome: o, Pending: pending, FollowUp: follow})
	if err != nil {
		return Turn{}, err
	}
	return Turn{Scan: sc.ID, State: ended.State}, nil
}

// walk is one turn's state. It holds no Repository handle between its reads of
// the disk: each ScanFS call opens one and closes it before the turn waits for
// the catalog writer, so a maintenance barrier never waits for a turn that is
// itself waiting (legacy: walkTurn.observe).
type walk struct {
	s      *Service
	dl     wait.Deadline
	scan   scan.Scan
	repo   storagestore.Repo
	handle repofs.Repo
	// scope is the directory the walk starts at: the request's scope narrowed to
	// one the catalog knows.
	scope   string
	pos     *Position
	started time.Time
	files   int
	sizer   Sizer
	// cursor is the last directory whose diff is committed, or skipped.
	cursor *string
	// pending are the counters no commit has carried yet.
	pending      scan.Counters
	deferredDirs []string
	latestSettle time.Time
}

func (t *walk) key(relative string) (string, error) { return t.handle.Rules.PathKey(relative) }

// resolveScope narrows a subtree scope to a directory the catalog already
// knows, so every walked directory has catalog ancestors; the empty scope
// always works (legacy: walk.go resolveScope).
func (t *walk) resolveScope(scope string) (string, error) {
	for scope != "" {
		key, err := t.key(scope)
		if err != nil {
			return "", err
		}
		d, err := t.s.cfg.Catalog.LiveDirectory(nil, t.dl, t.scan.Repository, key)
		if err != nil {
			return "", err
		}
		if d.Found {
			return d.Row.Path, nil
		}
		scope = scan.ParentOf(scope)
	}
	return "", nil
}

// rebuild restores the walk position after the committed cursor from the disk.
func (t *walk) rebuild() (*Position, error) {
	cursor := t.scan.ResumeAfter
	if cursor != nil && scan.Within(t.scope, *cursor) {
		t.cursor = cursor
	}
	var refused error
	p := Resume(t.scope, cursor, func(directory string) []string {
		names, err := t.subdirectories(directory)
		if refused == nil && (isOffline(err) || errors.Is(err, repofs.ErrBusy)) {
			// The handle was refused, not the directory: the old rebuild opened
			// one handle for the whole chain and returned its open's error
			// (legacy: walk.go:279-298), so the position is not used.
			refused = err
		}
		return names
	})
	return p, refused
}

// subdirectories are the sorted names of the directories a walk descends into
// below a directory, without observing any file (legacy:
// ListUserMediaSubdirectories).
func (t *walk) subdirectories(directory string) ([]string, error) {
	entries, err := t.readDir(directory)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if e.Kind != repofs.KindDir {
			continue
		}
		child := scan.Join(directory, e.Name)
		if repofs.IsReserved(child) {
			continue
		}
		// legacy: repository_scan_fs.go:214 skips the directory unless the
		// marker is told absent (a Stat error other than ErrNotExist skips).
		nested, err := t.nestedRepository(child)
		if isOffline(err) || errors.Is(err, repofs.ErrBusy) {
			// A refused handle says nothing of the directory (each ScanFS call
			// is a handle of its own here, one handle for the old listing).
			return nil, err
		}
		if nested || err != nil {
			continue
		}
		if _, err := repofs.ParseMedia(child); err != nil {
			continue
		}
		names = append(names, e.Name)
	}
	sort.Strings(names)
	return names, nil
}

func (t *walk) readDir(directory string) ([]repofs.Entry, error) {
	var dir repofs.Path
	if directory != "" {
		p, err := repofs.ParseMedia(directory)
		if err != nil {
			return nil, err
		}
		dir = p
	}
	return t.s.cfg.Scan.ReadDir(t.handle, dir)
}

// nestedRepository reports a directory that holds a Repository marker of its
// own. A marker that cannot be told absent is an error: the directory is not
// listed.
func (t *walk) nestedRepository(directory string) (bool, error) {
	p, err := repofs.ParseMedia(scan.Join(directory, nestedMarker))
	if err != nil {
		return false, err
	}
	// TODO(port): legacy stats the marker (repository_scan_fs.go:85, :214), so a
	// symlink marker that dangles is an error there; ScanFS has no Stat.
	_, err = t.s.cfg.Scan.Lstat(t.handle, p)
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, fs.ErrNotExist):
		return false, nil
	}
	return false, err
}

func (t *walk) markCursor(directory string) {
	c := directory
	t.cursor = &c
}

// flush commits the turn's pending counters and cursor when no directory commit
// carried them (legacy: walkTurn.flush).
func (t *walk) flush() error {
	moved := t.cursor != nil && (t.scan.ResumeAfter == nil || *t.cursor != *t.scan.ResumeAfter)
	if t.pending.Empty() && !moved {
		return nil
	}
	if _, err := t.s.cfg.Catalog.Advance(t.dl, scanstore.Progress{Scan: t.scan.ID, Cursor: t.cursor, Counters: t.pending}); err != nil {
		return err
	}
	t.pending = scan.Counters{}
	t.scan.ResumeAfter = t.cursor
	return nil
}

// listing reads one directory of the user tree in a single pass, without
// descending: private and marker names are skipped, nested Repositories are
// reported and not listed, files with an unsupported extension are ignored and
// a symlink or special file is reported, never followed (legacy:
// ListUserMediaDirectory). An error means the directory itself could not be
// read: its catalog rows are unknown, not absent.
func (t *walk) listing(directory string) (scan.Listing, error) {
	var l scan.Listing
	entries, err := t.readDir(directory)
	if err != nil {
		return l, err
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name < entries[j].Name })
	for _, e := range entries {
		if err := t.dl.Err(); err != nil {
			return l, err
		}
		child := scan.Join(directory, e.Name)
		if repofs.IsReserved(child) {
			continue
		}
		key, keyErr := t.key(child)
		if e.Kind == repofs.KindDir {
			nested, err := t.nestedRepository(child)
			switch {
			case isOffline(err) || errors.Is(err, repofs.ErrBusy):
				return l, err
			case err != nil:
				l.Issues = append(l.Issues, scan.Issue{Key: keyOrEmpty(key, keyErr)})
				continue
			case nested:
				l.Issues = append(l.Issues, scan.Issue{Key: keyOrEmpty(key, keyErr), Benign: true})
				continue
			}
		}
		if _, err := repofs.ParseMedia(child); err != nil {
			l.Issues = append(l.Issues, scan.Issue{Key: keyOrEmpty(key, keyErr)})
			continue
		}
		if e.Kind != repofs.KindDir && !supported(e.Name) {
			continue
		}
		var kind asset.EntryKind
		switch e.Kind {
		case repofs.KindDir:
			kind = asset.Directory
		case repofs.KindFile:
			kind = asset.File
		case repofs.KindSymlink, repofs.KindOther:
			// A symlink, a socket, a device: expected, not an error.
			l.Issues = append(l.Issues, scan.Issue{Key: keyOrEmpty(key, keyErr), Benign: true})
			continue
		default:
			continue
		}
		l.Seen = append(l.Seen, scan.Seen{Path: child, Key: keyOrEmpty(key, keyErr), Kind: kind,
			Stat: asset.Stat{Size: e.Size, MtimeNS: e.MtimeNs, CtimeNS: e.CtimeNs, FileID: e.FileID}})
	}
	return l, nil
}

func keyOrEmpty(key string, err error) string {
	if err != nil {
		return ""
	}
	return key
}

// directory diffs one directory against its catalog rows and commits the
// difference (legacy: walkTurn.processDirectory).
func (t *walk) directory(directory string) error {
	cat := t.s.cfg.Catalog
	directoryKey, err := t.key(directory)
	if err != nil {
		return err
	}
	// Only a directory whose own row is live is walked, so every indexed entry
	// has an indexed parent. A directory that appeared behind the parent's diff
	// waits for the next scan.
	if directory != "" {
		d, err := cat.LiveDirectory(nil, t.dl, t.scan.Repository, directoryKey)
		if err != nil {
			return err
		}
		if !d.Found {
			t.markCursor(directory)
			return nil
		}
	}
	l, err := t.listing(directory)
	if err != nil {
		if isOffline(err) || errors.Is(err, repofs.ErrBusy) || t.dl.Err() != nil {
			return err
		}
		// An unreadable directory proves nothing about its children. Only a
		// directory that is positively gone takes its subtree with it.
		if directory != "" {
			if err := t.vanished(directory, directoryKey); err != nil {
				return err
			}
			t.markCursor(directory)
			return nil
		}
		t.pending.Errors++
		t.markCursor(directory)
		return nil
	}
	rows, err := cat.Children(nil, t.dl, t.scan.Repository, directoryKey)
	if err != nil {
		return err
	}
	plan := scan.PlanDirectory(scan.Policy{Settle: t.s.cfg.Settle, Now: t.s.now()}, directoryKey, rows, l)
	t.files += plan.Files
	t.pending = t.pending.Add(plan.Counters)
	if len(plan.Deferred) > 0 {
		if n := len(t.deferredDirs); n == 0 || t.deferredDirs[n-1] != directory {
			t.deferredDirs = append(t.deferredDirs, directory)
		}
		if plan.LatestSettle.After(t.latestSettle) {
			t.latestSettle = plan.LatestSettle
		}
	}
	units, err := t.prove(plan)
	if err != nil {
		return err
	}
	if err := t.apply(directory, units); err != nil {
		return err
	}
	t.pos.Descend(directory, plan.Subdirectories)
	return nil
}

// vanished handles a directory that could not be listed: when it is positively
// gone, its live subtree is swept (legacy: vanishedDirectory).
func (t *walk) vanished(directory, directoryKey string) error {
	p, err := repofs.ParseMedia(directory)
	if err != nil {
		return nil //nolint:nilerr // a name that is no media path proves nothing and sweeps nothing (legacy: vanishedDirectory)
	}
	absent, err := t.s.cfg.Scan.ProveAbsent(t.handle, p, repofs.KindDir)
	switch {
	case err == nil:
	case isOffline(err) || errors.Is(err, repofs.ErrBusy):
		return err
	default:
		// Not provably gone: nothing is swept, and the unreadable directory is
		// counted.
		t.pending.Errors++
		return nil
	}
	d, err := t.s.cfg.Catalog.LiveDirectory(nil, t.dl, t.scan.Repository, directoryKey)
	if err != nil || !d.Found {
		return err
	}
	_, err = t.sweep(d.Row, absent)
	return err
}

// unit is what one batch commits together: a row proven gone and the write at
// its key, which must not be applied apart from it (a stale vanish skips the
// write; an insert never meets the live row it was to replace).
type unit struct {
	gone  *scan.Gone
	write *scan.Write
}

// prove makes the proofs of absence the diff's vanishes need, right before the
// directory's commits, so the last marker read precedes them as the old
// re-check did (legacy: walk.go:679; DESIGN 11): every KindChanged and Absent
// row of the plan is proven gone on the disk. A vanished directory is swept
// first (legacy: walk.go:654-664). It returns the units of the batch: the
// vanishes of files with the writes at their keys, then the other writes.
func (t *walk) prove(plan scan.DirectoryPlan) ([]unit, error) {
	scanFS := t.s.cfg.Scan
	dropped := map[string]bool{}
	var gones []scan.Gone
	for _, group := range []struct {
		rows  []scan.Row
		event asset.EntryEvent
		moved bool
	}{
		{plan.KindChanged, asset.EntryOnA8KindChanged, true},
		{plan.Absent, asset.EntryOnA6VanishedSoleCopy, false},
	} {
		for _, row := range group.rows {
			p, err := repofs.ParseMedia(row.Path)
			if err != nil {
				t.pending.Errors++
				dropped[row.PathKey] = group.moved
				continue
			}
			kind := repofs.KindFile
			if row.Kind == asset.Directory {
				kind = repofs.KindDir
			}
			absent, err := scanFS.ProveAbsent(t.handle, p, kind)
			switch {
			case err == nil:
			case isOffline(err) || errors.Is(err, repofs.ErrBusy):
				return nil, err
			case errors.Is(err, repofs.ErrNotAbsent):
				// The row stays. An Absent row gets no write (the bare error is
				// the old probe's false; a wrapped Lstat error counts); a
				// KindChanged row also drops the write at its key, and the next
				// walk sees the path again.
				if group.moved || err != repofs.ErrNotAbsent { //nolint:errorlint // the bare sentinel is the old probe's false; a wrapped one carries an Lstat error
					t.pending.Errors++
				}
				dropped[row.PathKey] = group.moved
				continue
			default:
				t.pending.Errors++
				dropped[row.PathKey] = group.moved
				continue
			}
			if row.Kind == asset.Directory {
				complete, err := t.sweep(row, absent)
				if err != nil {
					return nil, err
				}
				if !complete && group.moved {
					dropped[row.PathKey] = true
				}
				continue
			}
			gones = append(gones, scan.Gone{Row: row, Event: group.event, Absent: absent})
		}
	}
	return t.units(plan, gones, dropped), nil
}

// units pairs each file vanish with the write at its key and drops the writes
// of the rows that stay.
func (t *walk) units(plan scan.DirectoryPlan, gones []scan.Gone, dropped map[string]bool) []unit {
	byKey := map[string]int{}
	for i, w := range plan.Writes {
		if w.Event == asset.EntryOnA1FileAppeared {
			byKey[w.Seen.Key] = i
		} else if w.Row != nil {
			byKey[w.Row.PathKey] = i
		}
	}
	used := make([]bool, len(plan.Writes))
	var out []unit
	for i := range gones {
		u := unit{gone: &gones[i]}
		if j, ok := byKey[gones[i].Row.PathKey]; ok && !used[j] {
			w := plan.Writes[j]
			u.write, used[j] = &w, true
		}
		out = append(out, u)
	}
	for j := range plan.Writes {
		if used[j] {
			continue
		}
		w := plan.Writes[j]
		key := w.Seen.Key
		if w.Row != nil {
			key = w.Row.PathKey
		}
		if dropped[key] {
			continue
		}
		out = append(out, unit{write: &w})
	}
	return out
}

// sweep marks every live row at or below a vanished directory, in pages of
// descending path order, each page under a proof of the directory minted again
// for it (legacy: walk.go sweep with the per-page verifyOnline). It reports
// whether the sweep reached the end: an ErrNotAbsent stops it and leaves the
// rest live, the directory row with it, for the next walk.
func (t *walk) sweep(directory scan.Row, absent proof.Absence) (bool, error) {
	cat := t.s.cfg.Catalog
	p, err := repofs.ParseMedia(directory.Path)
	if err != nil {
		t.pending.Errors++
		return false, nil //nolint:nilerr // the row is counted and left for the next walk
	}
	before := ""
	for first := true; ; first = false {
		limit := t.sizer.Size()
		page, err := cat.LiveUnder(nil, t.dl, t.scan.Repository, directory.Path, before, int64(limit))
		if err != nil {
			return false, err
		}
		if len(page) == 0 {
			return true, nil
		}
		if !first {
			if absent, err = t.s.cfg.Scan.ProveAbsent(t.handle, p, repofs.KindDir); err != nil {
				if errors.Is(err, repofs.ErrNotAbsent) {
					return false, nil
				}
				return false, err
			}
		}
		began := t.s.cfg.Clock.Now()
		if _, err := cat.Sweep(t.dl, scanstore.SweepCommit{
			Scan: t.scan.ID, Directory: directory, Absent: absent, Rows: page, Cursor: t.cursor,
		}); err != nil {
			return false, err
		}
		t.sizer.Observe(len(page), t.s.cfg.Clock.Now().Sub(began), scanstore.MaxBatchRows)
		before = page[len(page)-1].Path
		if len(page) < limit {
			return true, nil
		}
	}
}

// apply commits a directory's units in batches of at most the sizer's rows. The
// directory's cursor and counters ride in the last batch; a directory with no
// change only moves the in-memory cursor (legacy: walkTurn.apply).
func (t *walk) apply(directory string, units []unit) error {
	if len(units) == 0 {
		t.markCursor(directory)
		return nil
	}
	cat := t.s.cfg.Catalog
	for start := 0; start < len(units); {
		batch := units[start:min(start+t.sizer.Size(), len(units))]
		last := start+len(batch) == len(units)
		c := scanstore.DirectoryCommit{Scan: t.scan.ID, Cursor: t.cursor}
		for _, u := range batch {
			if u.gone != nil {
				c.Gone = append(c.Gone, *u.gone)
			}
			if u.write != nil {
				c.Writes = append(c.Writes, *u.write)
			}
		}
		if last {
			d := directory
			c.Cursor, c.Counters = &d, t.pending
		}
		began := t.s.cfg.Clock.Now()
		if _, err := cat.ApplyDirectory(t.dl, c); err != nil {
			return err
		}
		t.sizer.Observe(len(batch), t.s.cfg.Clock.Now().Sub(began), scanstore.MaxBatchRows)
		start += len(batch)
		if last {
			t.pending = scan.Counters{}
		}
	}
	t.markCursor(directory)
	t.scan.ResumeAfter = t.cursor
	return nil
}

// ---- the delivery ----

// KindScan is the delivery kind of a Repository's scan.
const KindScan = "scan_repository_batch"

// Registration is the delivery route of the unit: one handler for
// `scan_repository_batch`, whose key is the Repository id.
func (s *Service) Registration() work.Registration {
	return work.Registration{Kind: KindScan, Budget: wait.DeliveryScan, Handler: s.deliver}
}

// deliver advances one Repository's scan index (legacy:
// pipeline_runtime.go runRepositoryScanBatch): the walk goes first, in bounded
// turns run back to back until the walk is done or the delivery's budget is
// spent; only when no walk is due does the delivery hash pending entries, so a
// first import is indexed before its Assets start competing for the writer. The
// scan and the entry rows are the durable state, so a stale or repeated
// delivery is a harmless no-op.
//
// When the walk and the hash are done and nothing is left, the early recovery
// pass runs (DESIGN 8.2, amendment 476; legacy: pipeline_runtime.go:459-470,
// storage/recovery/service.go:243-256): the adoption of an inherited Trash when
// trash-svc registered one, then the Studio half (Config.Studio). It runs here,
// after batch returned, so no governor claim and no handle is held; an error of
// either is logged and never the delivery's, and an adoption error ends the pass
// before the Studio half, as Reconcile returned at the Trash rebuild's.
func (s *Service) deliver(dl wait.Deadline, d work.Delivery) work.Outcome {
	rid, err := id.Parse(d.Key)
	if err != nil {
		return work.Cancel(fmt.Errorf("scan delivery key %q: %w", d.Key, err))
	}
	more, err := s.batch(dl, rid)
	switch {
	case err == nil && more:
		return work.More(0)
	case err == nil:
		s.recover(dl, rid)
		return work.Done()
	case errors.Is(err, storage.ErrRepositoryNotFound):
		return work.Stale()
	case isBusy(err):
		return work.Snooze(s.snoozeFor(wait.BusySnooze))
	}
	return work.Retry(err)
}

// recover is the early recovery pass of a Repository after a complete scan.
func (s *Service) recover(dl wait.Deadline, rid id.ID) {
	halves := []func(wait.Deadline, id.ID) error{s.adopt(), s.cfg.Studio}
	for _, half := range halves {
		if half == nil {
			continue
		}
		if err := half(dl, rid); err != nil {
			if dl.Err() == nil {
				s.log.Warn("private recovery after scan", "repository", rid.String(), "error", err)
			}
			return
		}
	}
}

func (s *Service) batch(dl wait.Deadline, rid id.ID) (more bool, err error) {
	started := s.cfg.Clock.Now()
	spent := func() bool { return s.cfg.Clock.Now().Sub(started) >= DeliveryBudget }
	class := states.Background
	if cur, err := s.cfg.Catalog.Current(nil, dl, rid); err == nil {
		for _, c := range []*scan.Scan{cur.Running, cur.Queued} {
			if c != nil && c.Trigger == scan.TriggerManual {
				class = states.Interactive
			}
		}
	}
	for !spent() {
		var turn Turn
		if err := s.step(dl, class, states.StepScanRepositoryTurn, func() (err error) {
			turn, err = s.RunTurn(dl, rid)
			return err
		}); err != nil {
			return false, err
		}
		// A settle follow-up that is not due yet is not work; the deriver
		// derives a delivery once it is.
		if !turn.More || !turn.NotBefore.IsZero() {
			break
		}
	}
	if spent() {
		return true, nil
	}
	for !spent() {
		var hashed HashTurn
		if err := s.step(dl, class, states.StepScanRepositoryHash, func() (err error) {
			hashed, err = s.HashPending(dl, rid, HashBatch)
			return err
		}); err != nil {
			return false, err
		}
		if !hashed.More {
			return false, nil
		}
	}
	return true, nil
}

// step runs fn as one step of the delivery under the governor.
func (s *Service) step(dl wait.Deadline, class states.Class, step states.Step, fn func() error) error {
	if s.cfg.Admission == nil {
		return fn()
	}
	res, err := s.cfg.Admission.Demands().Demand(step, states.MediaUnknown)
	if err != nil {
		return err
	}
	c, err := states.ClassFromQoS(class)
	if err != nil {
		return err
	}
	return s.cfg.Admission.Run(dl, work.Demand{Class: c, Resources: res}, fn)
}

// Source is the deriver's read of the Repositories that have scan work.
func (s *Service) Source() work.Source { return source() }
