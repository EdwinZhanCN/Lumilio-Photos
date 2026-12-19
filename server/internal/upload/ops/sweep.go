package ops

import (
	"errors"
	"io/fs"
	"time"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
	"lumilio.dev/server/internal/upload"
)

// RunStagingSweep is the loop `upload-staging-sweep` (DESIGN 6.4, 8.2): it ends
// the sessions idle past upload.SessionIdleTimeout every upload.ExpiryEvery
// and sweeps the orphaned staging of every active Repository every
// upload.SweepEvery, both at once when it starts (legacy: StartCleanupTasks).
func (s *Service) RunStagingSweep(stop wait.Deadline) {
	var tick wait.Signal
	w := tick.Waiter()
	var swept time.Time
	for {
		now := s.now()
		s.Expire(Within(stop))
		if swept.IsZero() || now.Sub(swept) >= upload.SweepEvery {
			if err := s.Sweep(stop.Within(wait.Quiesce)); err != nil && stop.Err() == nil {
				s.log.Warn("upload staging sweep", "error", err)
			}
			swept = now
		}
		if err := w.Wait(stop.Until(s.cfg.Clock.Now().Add(upload.ExpiryEvery))); !errors.Is(err, wait.ErrTimeout) {
			return
		}
	}
}

// Expire is `expire`: every pending or uploading session idle longer than
// upload.SessionIdleTimeout ends and its directory is removed by the writer,
// not waited for. The loop runs it every upload.ExpiryEvery and every batch
// request that reaches its results runs it once more (amendment 522).
func (s *Service) Expire(rq Request) int {
	ops, err := s.sessions.Expired(s.now())
	if err != nil {
		s.log.Error("upload: expire sessions", "error", err)
	}
	for _, op := range ops {
		if err := s.Enqueue(rq, op); err != nil {
			s.log.Warn("upload: expire a session", "session", op.ID, "error", err)
		}
	}
	if len(ops) > 0 {
		s.log.Info("cleaned up expired upload sessions", "count", len(ops))
	}
	return len(ops)
}

// Sweep removes, from every active Repository, the upload sessions idle longer
// than upload.StagingMaxAge that nothing will finish: no live session owns them
// and no pending staging commit needs their file (amendment 114). The ids it may
// remove are claimed in the cell step that reads the live sessions, so a create
// for one is refused busy until they are returned.
func (s *Service) Sweep(dl wait.Deadline) error {
	repos, err := s.cfg.Catalog.Repositories(dl)
	if err != nil {
		return err
	}
	var errs []error
	for _, r := range repos {
		// An offline Repository has no reachable work directory.
		if r.Reachability != storage.ReachActive {
			continue
		}
		if err := s.sweepRepository(dl, r); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (s *Service) sweepRepository(dl wait.Deadline, r storagestore.Repo) error {
	repo, err := s.reachable(dl, r.ID)
	if err != nil {
		return err
	}
	dirs, err := s.sessionDirs(repo)
	if err != nil {
		return err
	}
	if len(dirs) == 0 {
		return nil
	}
	pending, err := s.cfg.Catalog.PendingPaths(dl, r.ID)
	if err != nil {
		return err
	}
	named := map[string]bool{}
	for _, stored := range pending {
		if staged, err := repofs.ParseStaged(stored); err == nil {
			if session, ok := repofs.StagedSession(staged); ok {
				named[session.String()] = true
			}
		}
	}
	for i := range dirs {
		dirs[i].Pending = named[dirs[i].ID]
	}
	claimed := s.sessions.SweepClaim(dirs, s.now())
	removed := map[string]bool{}
	var errs []error
	for _, sid := range claimed {
		session, perr := id.Parse(sid)
		if perr != nil {
			continue
		}
		if err := s.cfg.Upload.RemoveSession(repo, session); err != nil {
			errs = append(errs, err)
			continue
		}
		removed[sid] = true
	}
	if err := s.sessions.SweepRelease(claimed, removed); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// sessionDirs lists the session directories of `work/uploads` that hold a file,
// each with the instant of its newest file (legacy: CleanupStaging; a session's
// age is the age of its newest file).
func (s *Service) sessionDirs(repo repofs.Repo) ([]Directory, error) {
	entries, err := s.cfg.Scan.ReadDir(repo, repofs.UploadsDir())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Directory
	for _, e := range entries {
		if e.Kind != repofs.KindDir {
			continue
		}
		session, err := id.Parse(e.Name)
		if err != nil {
			continue
		}
		dir, err := repofs.UploadSessionPath(session)
		if err != nil {
			continue
		}
		files, err := s.cfg.Scan.ReadDir(repo, dir)
		if err != nil {
			continue
		}
		var newest int64
		for _, f := range files {
			if f.Kind == repofs.KindFile && f.MtimeNs > newest {
				newest = f.MtimeNs
			}
		}
		if newest == 0 {
			continue
		}
		out = append(out, Directory{ID: session.String(), Newest: time.Unix(0, newest)})
	}
	return out, nil
}
