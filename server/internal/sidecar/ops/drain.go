package ops

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"lumilio.dev/server/internal/kernel/cell"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/sidecar"
	"lumilio.dev/server/internal/sidecar/compose"
	"lumilio.dev/server/internal/sidecar/store"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
	"lumilio.dev/server/internal/work"
)

// UnknownArguments is the key of a delivery this handler does not serve.
type UnknownArguments string

func (u UnknownArguments) Error() string {
	return fmt.Sprintf("sidecar drain: unknown delivery arguments %q", string(u))
}

// Drain is the handler of the group asset_sidecar (machine asset-sidecar-outbox
// E3 and E4, asset-sidecar-removal E3 and E4; legacy: pipelineRuntime
// prepareProjection kind asset_sidecar, app/pipeline_runtime.go:569-583):
// one bounded pass publishes the due Assets and removes the queued sidecars,
// then one write transaction records it. A pass that found nothing is stale; a
// pass that left more due asks to run again after the continuation delay.
func (s *Service) Drain(dl wait.Deadline, d work.Delivery) work.Outcome {
	if d.Key != compose.DrainKey {
		return work.Cancel(UnknownArguments(d.Key))
	}
	pass, more, err := s.Publish(dl, sidecar.DefaultBatchSize)
	if err != nil {
		return work.Retry(err)
	}
	if pass.Empty() {
		return work.Stale()
	}
	if _, err := s.cfg.Catalog.Acknowledge(dl, pass); err != nil {
		return work.Retry(err)
	}
	if more {
		return work.More(0)
	}
	return work.Done()
}

// repoCache reads a Repository row once per pass, with the cutover of the
// access.View that read it.
type repoCache map[id.ID]access.Stamped[storagestore.Repo]

// Publish runs one bounded pass over at most limit due Assets and limit queued
// removals. It returns an empty Pass when another pass is running. An error is
// a catalog read or a generation that ended; a Repository that fails is a
// retry, not an error. The disk work holds no catalog transaction: the reads are
// finished before it and the acknowledgement follows it.
func (s *Service) Publish(dl wait.Deadline, limit int) (compose.Pass, bool, error) {
	if limit < 1 {
		limit = sidecar.DefaultBatchSize
	}
	if !cell.Do(s.running, func(b *bool) bool { was := *b; *b = true; return !was }) {
		return compose.Pass{}, false, nil
	}
	defer cell.Do(s.running, func(b *bool) struct{} { *b = false; return struct{}{} })

	repos := repoCache{}
	// Removals go first: a path one of them frees may be written again by an
	// Asset later in the same pass, never the other way round.
	removed, more, err := s.removeSidecars(dl, limit, repos)
	if err != nil {
		return compose.Pass{}, false, err
	}
	// The revision and the facts come from one statement, so the facts are at
	// least as new as the revision acknowledged for them.
	page, err := s.cfg.Catalog.DueAssets(dl, s.cfg.Clock.Now(), limit)
	if err != nil {
		return compose.Pass{}, false, fmt.Errorf("list queued asset sidecars: %w", err)
	}
	pass := compose.Pass{Removals: removed}
	for _, due := range page.Assets {
		done, err := s.publishAsset(dl, due, repos)
		if err != nil {
			return compose.Pass{}, false, err
		}
		pass.Assets = append(pass.Assets, done)
	}
	return pass, more || page.More, nil
}

func (s *Service) repository(dl wait.Deadline, rid id.ID, repos repoCache) (access.Stamped[storagestore.Repo], error) {
	if r, ok := repos[rid]; ok {
		return r, nil
	}
	f, err := s.cfg.Catalog.Repository(s.cfg.Stamper, dl, rid)
	if err != nil {
		return access.Stamped[storagestore.Repo]{}, fmt.Errorf("read repository %s: %w", rid, err)
	}
	if !f.Value.Found {
		return access.Stamped[storagestore.Repo]{}, fmt.Errorf("read repository %s: %w", rid, storage.ErrRepositoryNotFound)
	}
	r := access.Stamped[storagestore.Repo]{Value: f.Value.Repo, Cutover: f.Cutover}
	repos[rid] = r
	return r, nil
}

// rulesOf is the volume rule of a Repository row.
func rulesOf(r storagestore.Repo) repofs.VolumeRules {
	return repofs.VolumeRules{Case: repofs.CaseMode(r.Rules.Case), Norm: repofs.Normalization(r.Rules.Norm)}
}

// handle is the Repository as repofs opens it: its row, and the cutover of
// the access.View that read the row. Admission is refused at once when a
// barrier covers the Repository or committed a change after that read (INV-52).
func handle(r storagestore.Repo, cutover repofs.Cutover) repofs.Repo {
	return repofs.Repo{ID: r.ID, Location: r.Location, Dir: r.Path, Rules: rulesOf(r),
		Cutover: cutover, Reachability: string(r.Reachability)}
}

// retryOf is the wait before the next try after a failed disk step: busy when
// admission refused the handle, a minute for any other failure.
func retryOf(err error) time.Duration {
	if errors.Is(err, repofs.ErrBusy) {
		return sidecar.BusyRetry
	}
	return sidecar.FailureRetry
}

// stopped is a generation that ended under the pass: nothing was touched, and
// nothing may be acknowledged as a failure of the Repository.
func stopped(err error) bool { return errors.Is(err, repofs.ErrStopped) }

// holders reports which file entries other than except hold path in the
// Repository, compared by the keys of the Repository's volume rule. A path the
// rule cannot key counts as held, so the sidecar there stays.
func (s *Service) holders(dl wait.Deadline, r storagestore.Repo, path string, except id.ID) (store.Holders, error) {
	unkeyed := store.Holders{Occupied: true, Held: true}
	rules := rulesOf(r)
	key, err := rules.PathKey(path)
	if err != nil {
		return unkeyed, nil //nolint:nilerr // a path the volume rule cannot key is held: the sidecar stays (legacy: holders)
	}
	parent := ""
	if i := strings.LastIndexByte(path, '/'); i >= 0 {
		if parent, err = rules.PathKey(path[:i]); err != nil {
			return unkeyed, nil //nolint:nilerr // as above
		}
	}
	h, err := s.cfg.Catalog.Holders(dl, r.ID, parent, key, except)
	if err != nil {
		return h, fmt.Errorf("read the entries at %s: %w", path, err)
	}
	return h, nil
}

// removeSidecars runs the removals of one pass: the sidecars the catalog queued
// when it deleted a bound entry or rebound one to an Asset it never queued. A
// sidecar another entry holds now, or whose entry has been published to again,
// is that entry's: the removal is dropped and the file stays. Which paths are
// held is read before any file is touched; a busy or failing Repository defers
// its removals.
func (s *Service) removeSidecars(dl wait.Deadline, limit int, repos repoCache) ([]compose.RemovalDone, bool, error) {
	page, err := s.cfg.Catalog.DueRemovals(dl, s.cfg.Clock.Now(), limit)
	if err != nil {
		return nil, false, fmt.Errorf("list queued asset sidecar removals: %w", err)
	}
	var done []compose.RemovalDone
	pending := map[id.ID][]compose.RemovalDone{}
	var order []id.ID
	for _, row := range page.Rows {
		removal := compose.RemovalDone{Repository: row.Repository, Path: row.Path, UpdatedAt: row.UpdatedAt}
		if row.Superseded {
			done = append(done, removal)
			continue
		}
		r, err := s.repository(dl, row.Repository, repos)
		if err != nil {
			return nil, false, err
		}
		h, err := s.holders(dl, r.Value, row.Path, row.Entry)
		if err != nil {
			return nil, false, err
		}
		if h.Held {
			done = append(done, removal)
			continue
		}
		if _, seen := pending[row.Repository]; !seen {
			order = append(order, row.Repository)
		}
		pending[row.Repository] = append(pending[row.Repository], removal)
	}
	for _, rid := range order {
		out, err := s.removeInRepository(repos[rid], pending[rid])
		if err != nil {
			return nil, false, err
		}
		done = append(done, out...)
	}
	return done, page.More, nil
}

// removeInRepository removes the sidecars of one Repository. The Repository is
// opened once first, as the old drain's OpenContext did before any removal
// (legacy: assetsidecar/removal.go:73-87): a Repository that refuses that
// handle defers every removal of the pass, busy for the busy retry and any
// other refusal for a minute, a path with no sidecar included. Then a
// Repository that refuses a handle as busy defers this removal and the ones
// after it; a removal that fails otherwise is retried in a minute, and the
// others go on.
func (s *Service) removeInRepository(stamped access.Stamped[storagestore.Repo], removals []compose.RemovalDone) ([]compose.RemovalDone, error) {
	r := stamped.Value
	h := handle(r, stamped.Cutover)
	if err := s.cfg.Reads.WithHandle(h, func(repofs.Handle) error { return nil }); err != nil {
		if stopped(err) {
			return nil, err
		}
		s.log.Info("asset sidecar removals wait for their repository", "repository", r.ID.String(), "err", err)
		retry := retryOf(err)
		for i := range removals {
			removals[i].Retry = retry
		}
		return removals, nil
	}
	for i := range removals {
		// A path that is no media path has no sidecar to remove.
		entry, err := repofs.ParseMedia(removals[i].Path)
		if err != nil {
			continue
		}
		if _, err := s.cfg.Sidecars.DeleteSidecar(h, entry); err != nil {
			if stopped(err) {
				return nil, err
			}
			s.log.Warn("asset sidecar not removed", "repository", r.ID.String(), "path", removals[i].Path, "err", err)
			retry := retryOf(err)
			removals[i].Retry = retry
			if retry == sidecar.BusyRetry {
				for j := i + 1; j < len(removals); j++ {
					removals[j].Retry = retry
				}
				break
			}
		}
	}
	return removals, nil
}

// reached reports an entry that already holds the Asset's revision at its
// current path.
func reached(t store.Target, due store.Due) bool {
	return t.Record != nil && t.Record.Asset == due.Asset && t.Record.Revision >= due.Revision && t.Record.Path == t.Path
}

// plan is one entry's disk work, decided before any file is touched.
// releaseOld: the sidecar a rename left at the entry's old path is no other
// entry's, so it goes. pathHeld: another live or trashed entry is at a missing
// entry's path, so the missing one leaves it alone.
type plan struct {
	target     store.Target
	releaseOld bool
	pathHeld   bool
}

func (s *Service) publishAsset(dl wait.Deadline, due store.Due, repos repoCache) (compose.AssetDone, error) {
	done := compose.AssetDone{Asset: due.Asset, Revision: due.Revision}
	targets, err := s.cfg.Catalog.Targets(dl, due.Asset)
	if err != nil {
		return compose.AssetDone{}, fmt.Errorf("list entries of asset %s: %w", due.Asset, err)
	}
	pending := map[id.ID][]store.Target{}
	var order []id.ID
	for _, t := range targets {
		if reached(t, due) {
			continue
		}
		if _, seen := pending[t.Repository]; !seen {
			order = append(order, t.Repository)
		}
		pending[t.Repository] = append(pending[t.Repository], t)
	}
	for _, rid := range order {
		r, err := s.repository(dl, rid, repos)
		if err != nil {
			return compose.AssetDone{}, err
		}
		// An entry in a Repository that is not active is left for when it is.
		if r.Value.Reachability != storage.ReachActive {
			continue
		}
		outcomes, retry, err := s.publishInRepository(dl, r, due, pending[rid])
		if err != nil {
			return compose.AssetDone{}, err
		}
		done.Entries = append(done.Entries, outcomes...)
		if retry > 0 && (done.Retry == 0 || retry < done.Retry) {
			done.Retry = retry
		}
	}
	return done, nil
}

// publishInRepository does the disk work of one Asset's entries in one
// Repository.
func (s *Service) publishInRepository(dl wait.Deadline, stamped access.Stamped[storagestore.Repo], due store.Due, targets []store.Target) ([]compose.EntryDone, time.Duration, error) {
	r := stamped.Value
	// Which paths other entries hold is read before any file is touched.
	plans := make([]plan, 0, len(targets))
	for _, t := range targets {
		p := plan{target: t}
		if rec := t.Record; rec != nil && rec.Path != "" && rec.Path != t.Path && rec.Skip != sidecar.SkipNameTooLong {
			h, err := s.holders(dl, r, rec.Path, t.Entry)
			if err != nil {
				return nil, 0, err
			}
			p.releaseOld = !h.Held
		}
		if t.State != "present" {
			h, err := s.holders(dl, r, t.Path, t.Entry)
			if err != nil {
				return nil, 0, err
			}
			p.pathHeld = h.Occupied
		}
		plans = append(plans, p)
	}
	h := handle(r, stamped.Cutover)
	var out []compose.EntryDone
	var retry time.Duration
	for _, p := range plans {
		skip, err := s.publishEntry(h, due, p)
		if err != nil {
			if stopped(err) {
				return nil, 0, err
			}
			if errors.Is(err, repofs.ErrBusy) {
				// The Repository refused a handle: this entry and the ones after
				// it wait for the busy retry; the ones before it are written.
				s.log.Info("asset sidecars wait for their repository",
					"asset", due.Asset.String(), "repository", r.ID.String(), "retry_after", sidecar.BusyRetry, "err", err)
				return out, sidecar.BusyRetry, nil
			}
			s.log.Warn("asset sidecar not written", "asset", due.Asset.String(), "entry", p.target.Entry.String(), "err", err)
			retry = sidecar.FailureRetry
			continue
		}
		out = append(out, compose.EntryDone{Entry: p.target.Entry, Path: p.target.Path, Skip: skip})
	}
	return out, retry, nil
}

// publishEntry brings one entry's sidecar to the Asset's facts: it removes the
// sidecar a rename left at the entry's old path, then writes the current facts,
// or removes the sidecar of facts that are now empty. A missing entry may come
// back, so it keeps a sidecar like a present one; only the deletion of the entry
// removes it. A present entry owns its path; a missing one leaves a path another
// entry holds alone. A name over the portable limit is decided by the path
// alone, so it is not tried again until the path changes.
func (s *Service) publishEntry(h repofs.Repo, due store.Due, p plan) (sidecar.Skip, error) {
	t := p.target
	target, err := repofs.ParseMedia(t.Path)
	if err != nil {
		return "", err
	}
	if p.releaseOld {
		if old, err := repofs.ParseMedia(t.Record.Path); err == nil {
			if _, err := s.cfg.Sidecars.DeleteSidecar(h, old); err != nil {
				return "", err
			}
		}
	}
	if p.pathHeld {
		return "", nil
	}
	if due.Facts.Empty() {
		skip, err := s.cfg.Sidecars.DeleteSidecar(h, target)
		return sidecar.Skip(skip), err
	}
	if t.Record != nil && t.Record.Skip == sidecar.SkipNameTooLong && t.Record.Path == t.Path {
		return sidecar.SkipNameTooLong, nil
	}
	skip, err := s.cfg.Sidecars.WriteSidecar(h, target, recordOf(t, due))
	return sidecar.Skip(skip), err
}

// recordOf is the sidecar to write: the entry's content identity and the
// Asset's facts, stamped with when the facts changed (the trigger's stamp), so
// a later pass at the same revision writes the same bytes.
func recordOf(t store.Target, due store.Due) repofs.SidecarRecord {
	return repofs.SidecarRecord{
		SidecarContent: repofs.SidecarContent{HashAlgorithm: t.Content.HashAlgorithm, ContentHash: t.Content.ContentHash, Size: t.Content.Size},
		SidecarFacts:   repofs.SidecarFacts{Rating: due.Facts.Rating, Liked: due.Facts.Liked, Tags: due.Facts.Tags},
		UpdatedAt:      due.UpdatedAt,
	}
}
