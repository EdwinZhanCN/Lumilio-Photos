package ops

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"time"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/trash"
	"lumilio.dev/server/internal/trash/store"
)

// PurgeResult is what an irreversible step removed (legacy: trash.PurgeResult).
type PurgeResult struct {
	Entries int64
	Files   int
	Bytes   int64
	// Assets are the Assets deleted because no entry was left for them.
	Assets int
}

func (r *PurgeResult) add(o PurgeResult) {
	r.Entries += o.Entries
	r.Files += o.Files
	r.Bytes += o.Bytes
	r.Assets += o.Assets
}

// Purge unlinks the trashed files of the listed entries from their Repository
// trash, inside one pass over the opened Repositories, and then purges their
// entries and the Assets they leave without any in one transaction, with the
// audit row (legacy: unlinkAndPurge; trash-purge P5, P6, P7). It is the only
// function of this server that removes a trashed file (INV-29): `repofs.TrashFS`
// gives it the one removal, and every explicit or automatic purge comes here. A
// file already gone counts as unlinked, so a crash between the unlink and the
// transaction leaves trashed entries whose files are gone, which the next
// expiry or Delete permanently purges.
//
// A failed unlink costs its own entry (amendment 035, G7): the call goes on with
// the rest of the batch, the batch's purge transaction takes the entries whose
// unlink completed, and only those, and the call reports the failures when it
// returns (an *UnlinkFailures). Each unlink's end is P5 or P6 by
// trash.DecideUnlink: an entry whose file was removed and whose directory or
// record was not is `unlinked_pending_purge` and is taken by a later pass,
// whose unlink finds the file gone and completes. The stop is checked between
// two unlinks (amendment 070): the entries unlinked before it are purged and
// the call answers ErrStopped.
func Purge(s *Service, dl wait.Deadline, l Lane, listed []store.Listed, action string, m Meta, expiry *store.Expiry) (PurgeResult, error) {
	var res PurgeResult
	ids := make([]id.ID, 0, len(listed))
	for _, e := range listed {
		ids = append(ids, e.Repository)
	}
	repos, err := s.openAll(dl, trash.UniqueIDs(ids))
	if err != nil {
		return res, err
	}
	// unlink is P5 or P6 for one listed trashed entry: its file, directory
	// and record are removed, and the state the entry is in afterwards is
	// trash.DecideUnlink's, from how far the removal went. A failed unlink is
	// an *UnlinkError carrying that state (the entry stays out of the purge);
	// a refusal of the table is its own error. It is a literal of Purge, the
	// one caller of TrashFS.Unlink (amendment 303).
	unlink := func(h repofs.Repo, e store.Listed) (trash.PurgeState, error) {
		if e.TrashID.IsZero() {
			return trash.PurgeTrashedIntact, fmt.Errorf("unlink trashed %s: entry is not in the trash", e.Path)
		}
		name := path.Base(e.Path)
		uerr := s.cfg.Trash.Unlink(h, e.TrashID, name)
		end := trash.UnlinkDone
		if uerr != nil {
			// The removal stops at its first failure (file, then directory,
			// then record): the file is gone when the stat finds nothing.
			end = trash.UnlinkFileKept
			if _, serr := s.cfg.Trash.StatTrashed(h, e.TrashID, name); errors.Is(serr, fs.ErrNotExist) {
				end = trash.UnlinkFileGone
			}
		}
		to, err := trash.DecideUnlink(trash.PurgeTrashedIntact, end)
		if err != nil {
			return trash.PurgeTrashedIntact, fmt.Errorf("unlink trashed %s: %w", e.Path, err)
		}
		if uerr != nil {
			return to, &UnlinkError{Entry: e.Candidate.Entry, Path: e.Path, State: to, Err: uerr}
		}
		return to, nil
	}
	var (
		unlinked []store.Listed
		failed   []error
		stopped  error
	)
	for _, e := range listed {
		if err := dl.Err(); err != nil {
			return res, err
		}
		if s.claims.Stopped() {
			stopped = ErrStopped
			break
		}
		to, err := unlink(repos[e.Repository], e)
		if err != nil {
			failed = append(failed, err)
		}
		if to == trash.PurgeUnlinkedPendingPurge && err == nil {
			unlinked = append(unlinked, e)
			res.Files++
			res.Bytes += e.Size
		}
	}
	if len(unlinked) > 0 {
		out, err := s.commitPurge(dl, l, unlinked, action, m, res.Files, res.Bytes, expiry)
		res.Entries, res.Assets = out.Entries, out.Assets
		if err != nil {
			return res, err
		}
	}
	if stopped != nil {
		return res, stopped
	}
	if len(failed) > 0 {
		return res, &UnlinkFailures{Errs: failed}
	}
	return res, nil
}

// UnlinkError is one entry whose unlink failed, and the state it is left in:
// `trashed_intact` when its file stays, `unlinked_pending_purge` when the file
// was removed and its directory or record was not (P6, amendment 500).
type UnlinkError struct {
	Entry id.ID
	Path  string
	State trash.PurgeState
	Err   error
}

func (u *UnlinkError) Error() string {
	return fmt.Sprintf("unlink trashed %s (%s): %v", u.Path, u.State, u.Err)
}

func (u *UnlinkError) Unwrap() error { return u.Err }

// UnlinkFailures are the unlinks of one purge call that failed: each entry stays
// trashed for a later pass, and the entries whose unlink completed were purged
// (amendment 035, G7).
type UnlinkFailures struct{ Errs []error }

func (u *UnlinkFailures) Error() string { return errors.Join(u.Errs...).Error() }

// Unwrap is every failure, so errors.Is and errors.As see each one.
func (u *UnlinkFailures) Unwrap() []error { return u.Errs }

// goesOn reports whether a purge call goes on after err: nil, or only
// unlinks that failed, which cost their own entries (G7). failures collects
// them.
func goesOn(err error, failures *[]error) bool {
	var u *UnlinkFailures
	if errors.As(err, &u) {
		*failures = append(*failures, u.Errs...)
		return true
	}
	return err == nil
}

// joined is the failures a call met, reported when it returns.
func joined(failures []error) error {
	if len(failures) == 0 {
		return nil
	}
	return &UnlinkFailures{Errs: failures}
}

// commitPurge is the transaction half of a purge: the batch of entries, the
// audit row of its action and nothing on disk.
func (s *Service) commitPurge(dl wait.Deadline, l Lane, listed []store.Listed, action string, m Meta, files int, bytes int64, expiry *store.Expiry) (PurgeResult, error) {
	cands := make([]trash.Candidate, 0, len(listed))
	for _, e := range listed {
		cands = append(cands, e.Candidate)
	}
	out, err := s.cfg.Catalog.Purge(l, dl, store.PurgeIn{
		Entries: cands, Action: action, Actor: actorOf(m), Confirmation: m.Confirmation, Files: files, Bytes: bytes, Expiry: expiry,
	})
	return PurgeResult{Entries: int64(len(out.Purged)), Assets: len(out.Assets)}, err
}

// claimEntries claims entries and their trash records. With skipHeld, an entry
// another action holds is left out instead of refusing the batch.
func (s *Service) claimEntries(listed []store.Listed, skipHeld bool) ([]store.Listed, func(), error) {
	var held releases
	claimed := make([]store.Listed, 0, len(listed))
	for _, e := range listed {
		release, err := s.claims.Claim(trash.EntryKey(e.Candidate.Entry), trash.TrashKey(e.TrashID))
		if err != nil {
			if skipHeld {
				continue
			}
			held.release()
			return nil, func() {}, err
		}
		held = append(held, release)
		claimed = append(claimed, e)
	}
	return claimed, held.release, nil
}

// purgeBatches purges claimed entries in batches of trash.PurgeBatch. A failed
// unlink costs its own entry: the later batches still run (G7).
func (s *Service) purgeBatches(dl wait.Deadline, l Lane, claimed []store.Listed, action string, m Meta, res *PurgeResult) error {
	var failures []error
	for start := 0; start < len(claimed); start += trash.PurgeBatch {
		end := min(start+trash.PurgeBatch, len(claimed))
		batch, err := Purge(s, dl, l, claimed[start:end], action, m, nil)
		res.add(batch)
		if !goesOn(err, &failures) {
			return err
		}
	}
	return joined(failures)
}

// DeletePermanently unlinks the trashed files of the selected Assets and
// purges them (legacy: trash.Service.DeletePermanently). It is the Trash view's
// explicit, confirmed action; it refuses the request when a Repository holding
// one of the files is offline.
func (s *Service) DeletePermanently(dl wait.Deadline, sel Selected, m Meta) (PurgeResult, error) {
	var res PurgeResult
	if len(sel.IDs) == 0 {
		return res, nil
	}
	leave, err := s.claims.Enter()
	if err != nil {
		return res, err
	}
	defer leave()
	releaseAssets, err := s.claims.Claim(assetKeys(sel.IDs)...)
	if err != nil {
		return res, err
	}
	defer releaseAssets()
	listed, err := s.trashedOf(dl, sel)
	if err != nil {
		return res, err
	}
	has := map[id.ID]bool{}
	var repositories []id.ID
	for _, e := range listed {
		has[e.Candidate.Asset] = true
		repositories = append(repositories, e.Repository)
	}
	for _, a := range sel.IDs {
		if !has[a] {
			return res, &trash.Rejection{Reason: trash.ReasonNotTrashed, Asset: a, Cause: errors.New("the Asset has no file in the trash")}
		}
	}
	claimed, release, err := s.claimEntries(listed, false)
	if err != nil {
		return res, err
	}
	defer release()
	// Every Repository must be reachable before the first file is unlinked.
	if _, err := s.openAll(dl, trash.UniqueIDs(repositories)); err != nil {
		return res, err
	}
	err = s.purgeBatches(dl, Foreground, claimed, store.ActionDeletePermanently, m, &res)
	return res, err
}

// EmptyTrash removes only trashed entries in the authorized scope, preserving
// copies in other Repositories (legacy: trash.Service.Empty). repository is
// the zero id for every Repository.
func (s *Service) EmptyTrash(dl wait.Deadline, sc owner.Scope, repository id.ID, m Meta) (PurgeResult, error) {
	var res PurgeResult
	leave, err := s.claims.Enter()
	if err != nil {
		return res, err
	}
	defer leave()
	// Every affected Repository must be reachable before the first file is
	// unlinked.
	rows, err := s.cfg.Catalog.Repositories(s.cfg.Reader, dl)
	if err != nil {
		return res, err
	}
	var affected []id.ID
	for _, r := range rows {
		if !repository.IsZero() && repository != r.ID {
			continue
		}
		one, err := s.cfg.Catalog.Trashed(s.cfg.Reader, dl, sc, r.ID, store.Cursor{}, 1)
		if err != nil {
			return res, err
		}
		if len(one) > 0 {
			affected = append(affected, r.ID)
		}
	}
	if _, err := s.openAll(dl, affected); err != nil {
		return res, err
	}
	var (
		after    store.Cursor
		failures []error
	)
	for {
		if err := dl.Err(); err != nil {
			return res, err
		}
		listed, err := s.cfg.Catalog.Trashed(s.cfg.Reader, dl, sc, repository, after, trash.PurgeBatch)
		if err != nil {
			return res, err
		}
		if len(listed) == 0 {
			return res, joined(failures)
		}
		after = store.After(listed[len(listed)-1])
		claimed, release, err := s.claimEntries(listed, false)
		if err != nil {
			return res, err
		}
		batch, err := Purge(s, dl, Foreground, claimed, store.ActionEmptyTrash, m, nil)
		release()
		res.add(batch)
		if !goesOn(err, &failures) {
			return res, err
		}
	}
}

// RemoveMissing purges missing entries: those of the selection, or every missing
// file of one Repository (legacy: trash.Service.RemoveMissing). The files are
// already gone, so no file is touched; an Asset left without an entry is
// deleted with its metadata. A file that comes back later is imported as new.
// It moves no file, so it claims nothing: no trash action moves a missing entry.
func (s *Service) RemoveMissing(dl wait.Deadline, sel Selected, repository id.ID, sc owner.Scope, m Meta) (PurgeResult, error) {
	var res PurgeResult
	leave, err := s.claims.Enter()
	if err != nil {
		return res, err
	}
	defer leave()
	if !repository.IsZero() {
		var after id.ID
		for {
			listed, err := s.cfg.Catalog.MissingIn(s.cfg.Reader, dl, sc, repository, after, trash.PurgeBatch)
			if err != nil {
				return res, err
			}
			if len(listed) == 0 {
				return res, nil
			}
			after = listed[len(listed)-1].Candidate.Entry
			batch, err := s.commitPurge(dl, Foreground, listed, store.ActionRemoveMissing, m, 0, 0, nil)
			res.add(batch)
			if err != nil {
				return res, err
			}
		}
	}
	if len(sel.IDs) == 0 {
		return res, nil
	}
	var listed []store.Listed
	for _, g := range sel.groups() {
		got, err := s.cfg.Catalog.MissingOf(s.cfg.Reader, dl, g.scope, g.ids)
		if err != nil {
			return res, err
		}
		listed = append(listed, got...)
	}
	sortListed(listed)
	for start := 0; start < len(listed); start += trash.PurgeBatch {
		end := min(start+trash.PurgeBatch, len(listed))
		batch, err := s.commitPurge(dl, Foreground, listed[start:end], store.ActionRemoveMissing, m, 0, 0, nil)
		res.add(batch)
		if err != nil {
			return res, err
		}
	}
	return res, nil
}

// AcceptRetention lifts the hold on inherited trashed files: the selected
// Assets' files, or every held file of one Repository, in the caller's scope sc
// (legacy: trash.Service.AcceptRetention). The files then follow the configured
// retention counted from this acceptance; nothing is unlinked here. One catalog
// transaction with at most one audit row, whatever owners the selection spans
// (legacy: storage/trash/hold.go:52-99): the selection was authorized Asset by
// Asset before, and sc is the scope the old call read in (httpx.OwnerScope).
// It moves no file: it claims nothing.
func (s *Service) AcceptRetention(dl wait.Deadline, sel Selected, repository id.ID, sc owner.Scope, m Meta) (int64, error) {
	leave, err := s.claims.Enter()
	if err != nil {
		return 0, err
	}
	defer leave()
	if len(sel.IDs) == 0 && repository.IsZero() {
		return 0, fmt.Errorf("%w: retention acceptance needs a selection or a repository", trash.ErrInvalid)
	}
	if len(sel.IDs) == 0 {
		got, err := s.cfg.Catalog.Accept(Foreground, dl, sc, store.AcceptIn{Repository: repository, Actor: actorOf(m), Confirmation: m.Confirmation})
		return got.Entries, err
	}
	got, err := s.cfg.Catalog.Accept(Foreground, dl, sc, store.AcceptIn{Assets: sel.IDs, Actor: actorOf(m), Confirmation: m.Confirmation})
	return got.Entries, err
}

// Expire deletes permanently every trashed file older than the retention that
// no hold keeps (legacy: trash.Service.Expire; trash-retention H5): each file is
// unlinked from its Repository trash, then its entry is purged, taking its Asset
// with it when no other entry is left. A Repository that is offline keeps its
// trash until it is back. An entry another action holds is left for the next
// pass. The stop is checked between two batches.
func (s *Service) Expire(dl wait.Deadline) (PurgeResult, error) {
	leave, err := s.claims.Enter()
	if err != nil {
		return PurgeResult{}, err
	}
	defer leave()
	return s.expire(dl)
}

func (s *Service) expire(dl wait.Deadline) (PurgeResult, error) {
	var res PurgeResult
	now := s.cfg.Clock.Now().UTC()
	cutoff, err := trash.Cutoff(now, s.cfg.RetentionDays)
	if err != nil {
		return res, errors.New("trash retention must be positive")
	}
	rows, err := s.cfg.Catalog.Repositories(nil, dl)
	if err != nil {
		return res, fmt.Errorf("list repositories for trash expiry: %w", err)
	}
	var failures []error
	for _, r := range rows {
		if r.Reachability != storage.ReachActive {
			continue
		}
		if _, _, err := s.open(dl, r.ID); err != nil {
			s.log.Info("trash expiry waits for an unavailable repository", "repository_id", r.ID.String(), "error", err)
			continue
		}
		if err := s.expireRepository(dl, r.ID, now, cutoff, &res); err != nil {
			failures = append(failures, err)
		}
	}
	return res, errors.Join(failures...)
}

func (s *Service) expireRepository(dl wait.Deadline, rid id.ID, now, cutoff time.Time, res *PurgeResult) error {
	var (
		after    store.Cursor
		failures []error
	)
	for {
		if err := dl.Err(); err != nil {
			return err
		}
		if s.claims.Stopped() {
			return ErrStopped
		}
		listed, err := s.cfg.Catalog.Expired(nil, dl, owner.System(), rid, cutoff, after, trash.PurgeBatch)
		if err != nil {
			return err
		}
		if len(listed) == 0 {
			return joined(failures)
		}
		after = store.After(listed[len(listed)-1])
		claimed, release, err := s.claimEntries(listed, true)
		if err != nil {
			return err
		}
		if len(claimed) == 0 {
			release()
			continue
		}
		batch, err := Purge(s, dl, Background, claimed, store.ActionExpire, Meta{Actor: "server"}, &store.Expiry{Now: now, Days: s.cfg.RetentionDays})
		release()
		res.add(batch)
		if !goesOn(err, &failures) {
			return err
		}
	}
}
