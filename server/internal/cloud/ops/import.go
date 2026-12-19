package ops

import (
	"errors"
	"fmt"

	"lumilio.dev/server/internal/cloud"
	cloudstore "lumilio.dev/server/internal/cloud/store"
	"lumilio.dev/server/internal/kernel/cell"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/table"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
	"lumilio.dev/server/internal/upload"
	uploadops "lumilio.dev/server/internal/upload/ops"
	uploadstore "lumilio.dev/server/internal/upload/store"
)

// activeRun is a run that has a goroutine: cancel ends dl, the deadline the
// provider's calls take, and done says the goroutine has ended and released its
// Repository (legacy: activeImport; DESIGN 6.5).
type activeRun struct {
	repository, credential id.ID
	dl                     wait.Deadline
	cancel                 func()
	done                   *wait.Gate
}

// errCancelled is the end of a run that was stopped.
var errCancelled = errors.New("cloud import cancelled")

// errSessionInvalid is a stored session the provider no longer accepts.
var errSessionInvalid = errors.New("cloud credential session is not valid; reconnect the credential")

// StartIn is an import to start: of Repository through the enabled binding of
// Credential (zero: the newest enabled binding of the Repository).
type StartIn struct {
	Repository id.ID
	Credential id.ID
	// ResumeOf is the run being resumed, zero for none.
	ResumeOf id.ID
	Access   Access
}

// BindIn binds a credential to a Repository with the remote scope to import and
// starts an import.
type BindIn struct {
	Repository  id.ID
	Credential  id.ID
	RemoteScope map[string]string
	Access      Access
}

// BindAndStart binds a connected credential to a Repository, restarts the
// source's paging and starts an import (legacy:
// BindRepositoryCredentialAndStartImport).
func (s *Service) BindAndStart(rq Request, in BindIn) (cloud.ImportRun, error) {
	scope := in.Access.Scope()
	cur, err := s.cfg.Catalog.Credential(rq.Deadline(wait.ReadSnapshot), scope, in.Credential)
	if err != nil {
		return cloud.ImportRun{}, err
	}
	if cur.Status != cloud.CredConnected {
		return cloud.ImportRun{}, cloud.ErrNotConnected
	}
	if _, err := s.cfg.Providers.Get(ProviderKind(cur.Provider)); err != nil {
		return cloud.ImportRun{}, err
	}
	if _, err := s.cfg.Catalog.Bind(rq.Deadline(wait.WriteForeground), scope, cloudstore.BindRequest{
		Repository: in.Repository, Credential: in.Credential, RemoteScope: in.RemoteScope,
	}); err != nil {
		return cloud.ImportRun{}, err
	}
	return s.StartImport(rq, StartIn{Repository: in.Repository, Credential: in.Credential, Access: in.Access})
}

// preflight is every refusal of a start that comes before the Repository's own
// admission, in the old order (sync_service.go:524-554): the binding, enabled,
// the owner, the credential, connected (cloud.DecideStart, with no active run
// yet), the provider. It returns the facts DecideStart read, for the
// single-flight decision after admission. StartRun decides them again in its
// own transaction.
func (s *Service) preflight(rq Request, in StartIn) (cloud.Binding, cloud.StartFacts, error) {
	dl := rq.Deadline(wait.ReadSnapshot)
	bs, err := s.cfg.Catalog.Bindings(dl, owner.System(), in.Repository)
	if err != nil {
		return cloud.Binding{}, cloud.StartFacts{}, err
	}
	var facts cloud.StartFacts
	var binding cloud.Binding
	for _, b := range bs {
		if b.Enabled && (in.Credential.IsZero() || b.Credential == in.Credential) {
			binding, facts.BindingFound, facts.BindingEnabled = b, true, true
			break
		}
	}
	var cred cloud.Credential
	facts.Credential = cloud.CredAbsent
	if facts.BindingFound {
		facts.Seen = in.Access.Scope().Sees(binding.Owner)
		switch c, err := s.cfg.Catalog.Credential(dl, owner.System(), binding.Credential); {
		case err == nil:
			cred, facts.Credential = c, c.Status
		case !errors.Is(err, cloud.ErrNotFound):
			return cloud.Binding{}, cloud.StartFacts{}, err
		}
	}
	if _, err := cloud.DecideStart(facts); err != nil {
		return cloud.Binding{}, cloud.StartFacts{}, err
	}
	if _, err := s.cfg.Providers.Get(ProviderKind(cred.Provider)); err != nil {
		return cloud.Binding{}, cloud.StartFacts{}, err
	}
	return binding, facts, nil
}

// startReq is what the goroutine of a run is given.
type startReq struct {
	run        id.ID
	holder     string
	repository id.ID
	credential id.ID
	resumeOf   id.ID
	access     Access
	// dl is the request's deadline: the activity and the run row are taken on it
	// before the request answers (legacy: StartRepositoryImport's ctx).
	dl wait.Deadline
}

// started is the answer of a goroutine's start to its request.
type started struct {
	run cloud.ImportRun
	err error
}

// StartImport starts an import run of a Repository (legacy:
// StartRepositoryImport): the refusals in the old order, the Repository's
// admission, the single flight (the Absent x start cell's fence, decided by
// cloud.DecideStart with the Repository's active run; amendment 526), the
// Repository's importing activity, then the run row `queued`, and the
// goroutine that runs it. The write decides the fence again in its own
// transaction.
func (s *Service) StartImport(rq Request, in StartIn) (cloud.ImportRun, error) {
	binding, facts, err := s.preflight(rq, in)
	if err != nil {
		return cloud.ImportRun{}, err
	}
	dl := rq.Deadline(wait.ReadSnapshot)
	stamped, err := s.cfg.Catalog.Repository(s.cfg.Stamper, dl, in.Repository)
	if err != nil {
		return cloud.ImportRun{}, err
	}
	found := stamped.Value
	if !found.Found {
		return cloud.ImportRun{}, storage.ErrRepositoryNotFound
	}
	if err := storage.Upload(found.Repo.Repository, storage.WriteFacts{}).Refusal(found.Repo.Name); err != nil {
		return cloud.ImportRun{}, err
	}
	active, err := s.cfg.Catalog.ActiveRun(dl, owner.System(), in.Repository)
	if err != nil {
		return cloud.ImportRun{}, err
	}
	if active != nil {
		facts.Active = *active
	}
	if _, err := cloud.DecideStart(facts); err != nil {
		return cloud.ImportRun{}, err
	}
	if s.cfg.Go == nil {
		return cloud.ImportRun{}, errors.New("cloud import: no goroutine group to run on")
	}
	startDL := rq.Deadline(wait.WriteForeground)
	req := startReq{run: s.cfg.IDs.New(), repository: in.Repository, credential: binding.Credential, resumeOf: in.ResumeOf, access: in.Access, dl: startDL}
	req.holder = "cloud-import:" + req.run.String()
	answer := wait.NewQueue[started](1)
	s.cfg.Go("cloud-import", func(stop wait.Deadline) { s.drive(stop, req, answer) })
	// The row is written by now or the start failed: either way the goroutine
	// answers, and a written row is reported even when the request's deadline
	// ended after the commit (DESIGN 6.5: the answer waits on its own budget).
	got, err := answer.Take(s.cleanup())
	if err != nil {
		return cloud.ImportRun{}, fmt.Errorf("start cloud import: %w", err)
	}
	if got.err != nil {
		return cloud.ImportRun{}, got.err
	}
	return s.cfg.Catalog.Run(rq.Deadline(wait.ReadSnapshot), in.Access.Scope(), got.run.ID)
}

// withActivity runs fn as the holder of the importing activity.
func (s *Service) withActivity(holder string, fn func() error) error {
	if s.cfg.Activities == nil {
		return fn()
	}
	return s.cfg.Activities.WithActivity(holder, fn)
}

// drive is the goroutine of a run: under the holder it registers (DESIGN 6.6: the
// registration is the goroutine's, so the token stays live for as long as the
// import holds the activity), it takes the Repository's importing activity and
// creates the run row on the request's deadline, answers its request, and only
// then runs the import until it ends. A start the request's deadline refuses
// leaves no row, no activity and no goroutine.
func (s *Service) drive(stop wait.Deadline, q startReq, answer *wait.Queue[started]) {
	err := s.withActivity(q.holder, func() error {
		if err := stop.Err(); err != nil {
			answer.TryPut(started{err: fmt.Errorf("start cloud import: %w", err)})
			return nil
		}
		// A failure is the request's answer, which is sent; only a run that
		// began is executed.
		run, ar, err := s.begin(stop, q)
		answer.TryPut(started{run: run, err: err})
		if err == nil {
			s.execute(stop, q, run, ar)
		}
		return nil
	})
	if err != nil {
		answer.TryPut(started{err: err})
	}
}

// cleanup is a deadline of its own for what an import must settle after it was
// stopped or cancelled (legacy: catalogtx.CleanupContext, DESIGN 6.5 `Cleanup`).
func (s *Service) cleanup() wait.Deadline { return wait.Cleanup.Start(s.cfg.Clock) }

// begin takes the activity and creates the run, with the binding's last run, on
// the request's deadline (legacy order: the activity is begun first, so a
// refused start leaves nothing behind).
func (s *Service) begin(stop wait.Deadline, q startReq) (cloud.ImportRun, *activeRun, error) {
	cat := s.cfg.Catalog
	if err := cat.BeginActivity(q.dl, q.repository, q.holder); err != nil {
		return cloud.ImportRun{}, nil, fmt.Errorf("repository is unavailable or busy: %w", err)
	}
	var run cloud.ImportRun
	var err error
	if q.resumeOf.IsZero() {
		run, err = cat.StartRun(q.dl, q.access.Scope(), cloudstore.StartRequest{
			Repository: q.repository, Credential: q.credential, Run: q.run,
		})
	} else {
		// The resume cell of the old run is stepped again in the transaction
		// that inserts the new one from Absent (cloud/store.ResumeRun).
		run, err = cat.ResumeRun(q.dl, q.access.Scope(), q.resumeOf, q.run)
	}
	if err != nil {
		if ferr := cat.FinishActivity(s.cleanup(), q.repository, q.holder); ferr != nil {
			s.log.Warn("cloud: release importing activity", "repository", q.repository.String(), "error", ferr)
		}
		return cloud.ImportRun{}, nil, err
	}
	dl, cancel := stop.WithCancel()
	ar := &activeRun{repository: q.repository, credential: run.Credential, dl: dl, cancel: cancel, done: wait.NewGate()}
	cell.Do(s.state, func(m *memory) struct{} { m.active[run.ID] = ar; return struct{}{} })
	return run, ar, nil
}

// execute runs an import and settles its bookkeeping: bookkeeping lands even
// after the import was cancelled, on the background lane (legacy: runImport).
func (s *Service) execute(stop wait.Deadline, q startReq, run cloud.ImportRun, ar *activeRun) {
	cat := s.cfg.Catalog
	defer func() {
		if err := cat.FinishActivity(s.cleanup(), q.repository, q.holder); err != nil {
			s.log.Error("cloud: clear repository importing activity", "repository", q.repository.String(), "error", err)
		}
		cell.Do(s.state, func(m *memory) struct{} { delete(m.active, run.ID); return struct{}{} })
		ar.cancel()
		ar.done.Open()
	}()
	if err := cat.MarkStarted(s.cleanup(), run.ID); err != nil {
		s.log.Error("cloud: mark import started", "run", run.ID.String(), "error", err)
		return
	}
	runErr := s.runImport(stop, run, ar)
	finish, text := cloud.FinishOK, ""
	switch {
	case ar.dl.Err() != nil:
		finish = cloud.FinishCancelled
	case runErr != nil:
		finish, text = cloud.FinishError, runErr.Error()
	}
	// A refused finish is a no-op: a cancel owns a `cancelling` row and only its
	// handler finalizes it; when that handler's drain wait gave up, the row is
	// left as it is (cell `finish x cancelling`; sync_service.go:820-826).
	if _, err := cat.FinishRun(s.cleanup(), run.ID, finish, text); err != nil {
		var refusal *table.Refusal
		if !errors.As(err, &refusal) {
			s.log.Error("cloud: finish import run", "run", run.ID.String(), "error", err)
		}
	}
}

// counter is the progress of a run, flushed after each remote file.
type counter struct{ cloudstore.Counts }

func (s *Service) flush(run id.ID, c *counter) {
	if c.IsZero() {
		return
	}
	d := c.Counts
	c.Counts = cloudstore.Counts{}
	if err := s.cfg.Catalog.AddCounts(s.cleanup(), run, d); err != nil {
		s.log.Warn("cloud: update import progress", "run", run.String(), "error", err)
	}
}

// runImport is the import itself (legacy: the body of runImport and
// CloudImportSource.ForEach with CloudSyncConsumer.Run): every remote file of
// the source is staged, hashed, recorded as a staging commit and materialized
// before the next one, and the cursor moves only after every file of its page.
func (s *Service) runImport(stop wait.Deadline, run cloud.ImportRun, ar *activeRun) error {
	cat := s.cfg.Catalog
	cred, err := cat.Credential(stop, owner.System(), run.Credential)
	if err != nil {
		return err
	}
	provider, err := s.cfg.Providers.Get(ProviderKind(cred.Provider))
	if err != nil {
		return err
	}
	importer, err := provider.NewImporter(ar.dl, cred)
	if err != nil {
		return err
	}
	if err := importer.ForceAuth(ar.dl); err != nil {
		// A run whose deadline ended during ForceAuth was cancelled; the provider
		// call ignores the context (legacy: provider_icloud.go ForceAuth), so
		// its failure is not a refused session.
		if ar.dl.Err() != nil {
			return errCancelled
		}
		if ferr := cat.ForceAuthFailed(stop, run.Credential); ferr != nil {
			s.log.Warn("cloud: mark credential error", "credential", run.Credential.String(), "error", ferr)
		}
		return errSessionInvalid
	}
	stamped, err := cat.Repository(s.cfg.Stamper, stop, run.Repository)
	found := stamped.Value
	if err == nil && !found.Found {
		err = storage.ErrRepositoryNotFound
	}
	if err != nil {
		return fmt.Errorf("get repository: %w", err)
	}
	bs, err := cat.Bindings(stop, owner.System(), run.Repository)
	if err != nil {
		return fmt.Errorf("get cloud source binding: %w", err)
	}
	var binding cloud.Binding
	var bound bool
	for _, b := range bs {
		if b.Credential == run.Credential {
			binding, bound = b, true
		}
	}
	if !bound {
		return fmt.Errorf("get cloud source binding: %w", cloud.ErrNotFound)
	}
	src := cloud.Source{Repository: run.Repository, Credential: run.Credential, Provider: cred.Provider}
	// TODO(port): the row and its stamp are read once per run, as the old run
	// read its Repository once (legacy: sync_service.go:898), and pair for every
	// handle of the run's files (DESIGN 11, amendment 530). The old OpenContext
	// re-read the row under each handle (repository_fs.go:128-133), so a path
	// change committed between two files was followed; here every handle after
	// such a commit is refused busy, the file fails and the run ends `failed`
	// (cloud-import-run running x finish-error; DESIGN 11, "No other caller maps
	// it"), and a resume reads a fresh stamp. Nothing decides a re-read per file;
	// the refusal is the conservative answer.
	im := &importing{s: s, stop: stop, run: run, ar: ar, importer: importer, row: found.Repo, cutover: stamped.Cutover, src: src, binding: binding}
	defer s.flush(run.ID, &im.count)
	return im.pages()
}

// importing is one run's loop.
type importing struct {
	s        *Service
	stop     wait.Deadline
	run      cloud.ImportRun
	ar       *activeRun
	importer Importer
	row      storagestore.Repo
	cutover  repofs.Cutover // of the access.View that read row
	src      cloud.Source
	binding  cloud.Binding
	count    counter
}

func (im *importing) cancelled() bool { return im.ar.dl.Err() != nil }

func (im *importing) pages() error {
	s := im.s
	cursor, err := s.cfg.Catalog.Cursor(im.stop, im.src)
	if err != nil {
		return fmt.Errorf("load cloud sync cursor: %w", err)
	}
	for {
		page, err := im.importer.List(im.ar.dl, cursor, im.binding.RemoteScope)
		if err != nil {
			return fmt.Errorf("list remote files: %w", err)
		}
		for _, remote := range page.Files {
			im.count.TotalSeen++
			if im.cancelled() {
				return errCancelled
			}
			err := im.file(remote)
			s.flush(im.run.ID, &im.count)
			if err != nil {
				return err
			}
		}
		if page.Cursor != "" {
			if err := s.cfg.Catalog.SaveCursor(im.stop, im.src, page.Cursor); err != nil {
				return fmt.Errorf("save cloud sync cursor: %w", err)
			}
		}
		if !page.HasMore || page.Cursor == "" {
			return nil
		}
		cursor = page.Cursor
	}
}

// file imports one remote file.
func (im *importing) file(remote RemoteFile) error {
	s := im.s
	if remote.Deleted {
		im.count.Skipped++
		return nil
	}
	t, err := s.open(im.stop, im.row, im.cutover, remote.Size)
	if err != nil {
		return fmt.Errorf("cloud import capacity preflight for %s: %w", remote.Key, err)
	}
	needs, err := s.cfg.Catalog.NeedsDownload(im.stop, im.src, remote.Key, remote.ETag)
	if err != nil {
		return fmt.Errorf("check cloud sync state for %s: %w", remote.Key, err)
	}
	if !needs {
		im.count.Skipped++
		return nil
	}
	session := s.cfg.IDs.New()
	staged, err := repofs.UploadFilePath(session, upload.PortableFilename(remote.Filename))
	if err == nil {
		err = s.cfg.Upload.Stage(t.Handle, t.Admission, staged, nil)
	}
	if err != nil {
		im.count.Failed++
		return fmt.Errorf("create cloud staging file for %s: %w", remote.Key, err)
	}
	// The download streams into the staged file a segment at a time; nothing is
	// held open while the network is waited on.
	sink := &stagingSink{im: im, t: t, path: staged, first: true}
	n, derr := im.importer.Download(im.ar.dl, remote.Key, sink)
	if derr == nil && remote.Size > 0 && n != remote.Size {
		derr = errors.New("cloud download size mismatch")
	}
	if derr != nil {
		im.fail(sink.target(), session)
		im.count.Failed++
		return fmt.Errorf("download cloud file %s: %w", remote.Key, derr)
	}
	im.count.Downloaded++
	return im.consume(sink.target(), session, staged, remote)
}

// fail moves the staged session to quarantine, whatever happened to the run
// (legacy: MoveStagingToFailed).
func (im *importing) fail(t Target, session id.ID) {
	if err := im.s.cfg.Upload.Quarantine(t.Handle, t.Admission, session); err != nil {
		im.s.log.Warn("cloud: quarantine staged session", "session", session.String(), "error", err)
	}
}

// consume records the staged file as a staging commit and materializes it, then
// records its etag so later runs skip it (legacy: SourceMaterializer.
// MaterializeStaged and CloudSyncConsumer.Run).
func (im *importing) consume(t Target, session id.ID, staged repofs.Path, remote RemoteFile) error {
	s := im.s
	media, err := uploadops.ValidateFile(remote.Filename)
	if err != nil {
		im.fail(t, session)
		im.count.Failed++
		return fmt.Errorf("materialize cloud asset: file validation failed: %w", err)
	}
	h, err := s.cfg.Scan.Hash(t.Handle, staged)
	if err != nil {
		im.fail(t, session)
		im.count.Failed++
		return fmt.Errorf("materialize cloud asset: %w", err)
	}
	// The commit is journalled only for a file the Repository still admits at
	// its real size (legacy: materializer.go admission before the commit).
	if _, err := s.open(im.stop, im.row, im.cutover, h.Size); err != nil {
		im.fail(t, session)
		im.count.Failed++
		return fmt.Errorf("materialize cloud asset: %w", err)
	}
	quick, version := h.Ingested()
	cid, err := s.cfg.Catalog.CreateCommit(im.stop, uploadstore.New{
		Repository: im.run.Repository, Owner: im.binding.Owner, SourceKind: upload.SourceCloud, StagingPath: staged.String(),
		OriginalFilename: remote.Filename, MimeType: media.Mime, FullHash: h.Hash, FileSize: h.Size,
		QuickFingerprint: quick, QuickVersion: version,
	})
	if err != nil {
		im.fail(t, session)
		im.count.Failed++
		return fmt.Errorf("journal source staging: %w", err)
	}
	got, err := s.materialize(im.stop, cid)
	if err != nil {
		im.count.Failed++
		return fmt.Errorf("materialize cloud asset: %w", err)
	}
	// The etag is recorded for a fresh Asset and for content the materialize
	// deduped away alike, or a deduped key is downloaded on every run.
	if err := s.cfg.Catalog.MarkSynced(im.stop, im.src, remote.Key, remote.ETag, got.Asset); err != nil {
		return fmt.Errorf("mark cloud file synced: %w", err)
	}
	if got.Asset.IsZero() {
		im.count.Skipped++
	} else {
		im.count.Imported++
	}
	return nil
}

// capacityResample is how many bytes are written between two checks of the
// Repository's capacity (legacy: capacityResampleBytes).
const capacityResample int64 = 16 << 20

// segment is the size of one append to a staged file.
const segment = 1 << 20

// stagingSink is where a download goes: the staged file, appended a segment at a
// time, with the run's cancellation and the Repository's capacity watched.
type stagingSink struct {
	im          *importing
	t           Target
	path        repofs.Path
	first       bool
	sinceSample int64
}

func (w *stagingSink) target() Target { return w.t }

func (w *stagingSink) Write(data []byte) (int, error) {
	total := 0
	for len(data) > 0 {
		if w.im.cancelled() {
			return total, errCancelled
		}
		if w.sinceSample >= capacityResample {
			t, err := w.im.s.open(w.im.stop, w.im.row, w.im.cutover, 0)
			if err != nil {
				return total, fmt.Errorf("continuous capacity check: %w", err)
			}
			w.t = t
			w.sinceSample = 0
		}
		chunk := data[:min(len(data), segment, int(capacityResample-w.sinceSample))]
		if err := w.im.s.cfg.Upload.Append(w.t.Handle, w.t.Admission, w.path, chunk); err != nil {
			return total, err
		}
		total += len(chunk)
		w.sinceSample += int64(len(chunk))
		data = data[len(chunk):]
	}
	return total, nil
}

// CancelRun cancels a run and waits for its goroutine to drain (legacy:
// CancelImportRun). The run is read whatever its owner and the cancel cell
// decides, in the old order (sync_service.go:701-710; amendment 526): another
// user's run is refused first, a cancelled run is answered as it is, a run
// that is not active is not cancellable (409, E77). A run that has no
// goroutine is finalized at once (questions.md E75); a repeated cancel
// resumes (E76).
func (s *Service) CancelRun(rq Request, run id.ID, access Access) (cloud.ImportRun, error) {
	scope := access.Scope()
	begun, err := s.cfg.Catalog.BeginCancel(rq.Deadline(wait.WriteForeground), scope, run)
	if err != nil {
		return cloud.ImportRun{}, err
	}
	if begun.Status == cloud.RunCancelled {
		return begun, nil
	}
	if ar := s.activeOf(run); ar != nil {
		ar.cancel()
		if err := ar.done.Wait(rq.Deadline(wait.ImportDrain)); err != nil {
			return cloud.ImportRun{}, fmt.Errorf("cloud import cancellation is still draining: %w", err)
		}
	}
	return s.cfg.Catalog.FinalizeCancel(rq.Deadline(wait.WriteForeground), scope, run)
}

func (s *Service) activeOf(run id.ID) *activeRun {
	return cell.Do(s.state, func(m *memory) *activeRun { return m.active[run] })
}

// ResumeRun starts a new run that resumes a failed, interrupted or cancelled
// one (legacy: ResumeImportRun). The run is read whatever its owner and the
// resume cell decides: another user's run is refused first, a run that is not
// failed, interrupted or cancelled is not resumable (409, E77; amendment 526).
// The previous run's goroutine is then waited for, at most ImportDrain, so the
// two never race across its cleanup; at that bound nothing is started and the
// old row is as it was (sync_service.go:762-774; DESIGN 6.5).
func (s *Service) ResumeRun(rq Request, run id.ID, access Access) (cloud.ImportRun, error) {
	prev, err := s.cfg.Catalog.Run(rq.Deadline(wait.ReadSnapshot), owner.System(), run)
	if err != nil {
		return cloud.ImportRun{}, err
	}
	if err := cloud.DecideResume(prev.Status, access.Scope().Sees(prev.Owner)); err != nil {
		return cloud.ImportRun{}, err
	}
	if ar := s.activeOf(run); ar != nil {
		if err := ar.done.Wait(rq.Deadline(wait.ImportDrain)); err != nil {
			return cloud.ImportRun{}, fmt.Errorf("previous cloud import is still draining: %w", err)
		}
	}
	return s.StartImport(rq, StartIn{Repository: prev.Repository, Credential: prev.Credential, ResumeOf: prev.ID, Access: access})
}
