package ops

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"
	"time"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/receipt"
	"lumilio.dev/server/internal/repofs"
	scanstore "lumilio.dev/server/internal/scan/store"
	"lumilio.dev/server/internal/sidecar"
	"lumilio.dev/server/internal/upload"
	"lumilio.dev/server/internal/upload/compose"
	"lumilio.dev/server/internal/work"
	"lumilio.dev/server/internal/work/states"
)

// KindIngest is the delivery kind of an accepted upload (DESIGN 7.2).
const KindIngest = compose.KindIngest

// DeriveBatch is how many pending ingest receipts one pass derives (legacy:
// ingest/queue/scheduler.go batch size).
const DeriveBatch = 100

// maxTargetAttempts bounds the re-picks of an inbox target (legacy:
// maxCommitTargetAttempts).
const maxTargetAttempts = 16

// IngestKey is the arguments of an ingest delivery (compose.IngestKey).
func IngestKey(receipt, commit id.ID) string { return compose.IngestKey(receipt, commit) }

// ParseIngestKey reads the arguments of an ingest delivery.
func ParseIngestKey(key string) (receipt, commit id.ID, err error) {
	r, c, ok := strings.Cut(key, "/")
	if !ok {
		return id.ID{}, id.ID{}, fmt.Errorf("ingest delivery key %q", key)
	}
	if receipt, err = id.Parse(r); err != nil {
		return id.ID{}, id.ID{}, err
	}
	if commit, err = id.Parse(c); err != nil {
		return id.ID{}, id.ID{}, err
	}
	if receipt.IsZero() || commit.IsZero() {
		return id.ID{}, id.ID{}, errors.New("ingest delivery has an invalid receipt fence")
	}
	return receipt, commit, nil
}

// IngestRegistration is the route of the unit's one delivery kind.
func (s *Service) IngestRegistration() work.Registration {
	return work.Registration{Kind: KindIngest, Budget: wait.DeliveryIngest, Handler: s.ingest}
}

// IngestSource is the deriver's read: one delivery for every pending ingest
// receipt, oldest first.
func (s *Service) IngestSource() work.Source {
	return work.Source{Name: "ingest-receipts", Read: func(time.Time) db.Read[states.Plan] { return compose.PendingIngest(DeriveBatch) }}
}

// errCommitMissing is a staging commit whose row went with its Repository
// (operation-receipt E8; amendment 103).
var errCommitMissing = errors.New("load staging commit: no such commit")

// quarantined is a staging commit that reached its durable quarantined state.
type quarantined struct {
	Code, Detail string
	Cause        error
}

func (q *quarantined) Error() string {
	return fmt.Sprintf("staging commit is quarantined (%s): %s", q.terminal(), q.Detail)
}
func (q *quarantined) Unwrap() error { return q.Cause }

// terminal is the code the ingest receipt records.
func (q *quarantined) terminal() string {
	if q.Code != "" {
		return q.Code
	}
	return receipt.CodeStagingQuarantined
}

// ingest is the delivery (legacy: pipelineRuntime.ingest): the materialize of
// one staging commit under the governor's ingest demand, then the settle of its
// ingest receipt, fenced by the commit. A quarantined commit settles the receipt
// failed; a busy Repository snoozes; any other error is retried.
func (s *Service) ingest(dl wait.Deadline, d work.Delivery) work.Outcome {
	rid, cid, err := ParseIngestKey(d.Key)
	if err != nil {
		return work.Cancel(err)
	}
	err = s.step(dl, func() error { return s.materialize(dl, cid) })
	var q *quarantined
	switch {
	case err == nil:
		return s.settleIngest(dl, rid, cid, "")
	case errors.Is(err, errCommitMissing):
		return s.settleIngest(dl, rid, cid, receipt.CodeCommitMissing)
	case errors.As(err, &q):
		return s.settleIngest(dl, rid, cid, q.terminal())
	case isBusy(err):
		return work.Snooze(s.snoozeFor(wait.BusySnooze))
	}
	return work.Retry(err)
}

func (s *Service) settleIngest(dl wait.Deadline, rid, cid id.ID, code string) work.Outcome {
	if _, err := s.cfg.Catalog.SettleIngest(dl, rid, cid, code); err != nil {
		return work.Retry(fmt.Errorf("settle ingest receipt: %w", err))
	}
	return work.Done()
}

// step runs fn as the ingest step of the delivery under the governor.
func (s *Service) step(dl wait.Deadline, fn func() error) error {
	if s.cfg.Admission == nil {
		return fn()
	}
	res, err := s.cfg.Admission.Demands().Demand(states.StepIngestCompute, states.MediaUnknown)
	if err != nil {
		return err
	}
	class, err := states.ClassFromQoS(states.Interactive)
	if err != nil {
		return err
	}
	return s.cfg.Admission.Run(dl, work.Demand{Class: class, Resources: res}, fn)
}

// snoozeFor is the length of a budget on a clock that does not move.
func (s *Service) snoozeFor(b wait.Budget) time.Duration {
	at := s.cfg.Clock.Now()
	return b.Start(frozenClock{s.cfg.Clock, at}).At().Sub(at)
}

// placement is the Repository's placement strategy and duplicate mode, from the
// marker config the catalog caches (`repositories.config`); the creation
// defaults when it holds none.
func placement(cfg db.JSON) (repofs.Strategy, repofs.DuplicateMode) {
	var m struct {
		Strategy string `json:"storage_strategy"`
		Local    struct {
			Duplicate string `json:"handle_duplicate_filenames"`
		} `json:"local_settings"`
	}
	_ = json.Unmarshal(cfg, &m)
	strategy, duplicate := repofs.Strategy(m.Strategy), repofs.DuplicateMode(m.Local.Duplicate)
	switch strategy {
	case repofs.StrategyDate, repofs.StrategyCAS, repofs.StrategyFlat:
	default:
		strategy = repofs.StrategyDate
	}
	switch duplicate {
	case repofs.DuplicateRename, repofs.DuplicateUUID:
	default:
		duplicate = repofs.DuplicateRename
	}
	return strategy, duplicate
}

// materialize resumes one staging commit by its identifier (legacy:
// SourceMaterializer.MaterializeCommit): claim it, choose the inbox target,
// move the staged bytes there, record that they are on disk, bind the entry and
// the Asset in the catalog and complete the commit. It is safe after a crash
// before or after the move, the bind or the completion.
func (s *Service) materialize(dl wait.Deadline, cid id.ID) error {
	c, err := s.cfg.Catalog.Commit(dl, cid)
	if err != nil {
		return err
	}
	if c == nil {
		return errCommitMissing
	}
	switch {
	case c.State == upload.StagingCompleted && !c.Asset.IsZero():
		return nil
	case c.State == upload.StagingQuarantined:
		return &quarantined{Code: c.FailureCode, Detail: c.FailureDetail}
	}
	previous := c.State
	claimed, err := s.cfg.Catalog.Claim(dl, cid)
	if err != nil {
		return fmt.Errorf("claim staging commit: %w", err)
	}
	row, err := s.rowOf(dl, claimed.Repository)
	if err != nil {
		return err
	}
	// Only the Repository's upload admission is checked here, with no bytes asked
	// for: an unsupported file, a move already made and a missing source settle on
	// a Repository too full for the file. The capacity of the move is checked just
	// before the move (legacy: materializer.go:170-172, 263-265).
	t, err := s.Open(Within(dl), row.Value, row.Cutover, 0)
	if err != nil {
		return err
	}
	m := &materializing{s: s, dl: dl, t: t, commit: claimed, previous: previous}
	return m.run()
}

// materializing is one attempt at a staging commit.
type materializing struct {
	s        *Service
	dl       wait.Deadline
	t        Target
	commit   upload.StagingCommit
	previous upload.StagingState
	staged   repofs.Path
	session  id.ID
	// completed is set when a verdict took `complete`: the attempt ends there.
	completed bool
}

func (m *materializing) run() error {
	s, c, cat := m.s, m.commit, m.s.cfg.Catalog
	// The staged handle is read first so that every verdict can move it; its own
	// refusal is the verdict after the media rules (legacy: the old order).
	staged, perr := repofs.ParseStaged(c.StagingPath)
	if perr == nil {
		m.staged = staged
		if session, ok := repofs.StagedSession(staged); ok {
			m.session = session
		} else {
			perr = fmt.Errorf("%s names no session", c.StagingPath)
		}
	}
	media, err := ValidateFile(c.OriginalFilename)
	if err != nil {
		return m.quarantine(upload.FailUnsupportedMedia, err)
	}
	if perr != nil {
		return m.quarantine(upload.FailInvalidStagingHandle, perr)
	}
	strategy, duplicate := placement(m.t.Row.Config)
	resolve := func() (repofs.Path, error) {
		return repofs.ResolveTarget(repofs.Placement{
			Strategy: strategy, Duplicate: duplicate, CommitTime: s.now(), OriginalFilename: c.OriginalFilename, ContentHash: c.FullHash,
		}, s.exists(m.t), s.cfg.IDs)
	}
	var target repofs.Path
	if c.TargetPath != "" {
		if target, err = repofs.ParseMedia(c.TargetPath); err != nil {
			// A stored path that does not parse is no verdict of its own: the staged
			// bytes are checked first, so a change of them wins, and the attempt is
			// retried (legacy: materializer.go:177-180, 219-221, 379-381).
			if _, verr := m.verifyStaged(); verr != nil || m.completed {
				return verr
			}
			return fmt.Errorf("stored inbox target %q: %w", c.TargetPath, err)
		}
	} else {
		if target, err = resolve(); err != nil {
			return err
		}
		if err = cat.SetTarget(m.dl, c.ID, target.String()); err != nil {
			return err
		}
	}

	stagingExists, err := m.verifyStaged()
	if err != nil || m.completed {
		return err
	}
	for attempt := 0; ; attempt++ {
		onDisk, err := s.observe(m.t, target)
		if err != nil {
			return err
		}
		if onDisk.exists {
			if onDisk.same(c) {
				if stagingExists {
					if err := s.cfg.Upload.RemoveStaged(m.t.Handle, m.staged); err != nil {
						return err
					}
				}
				break
			}
			// Another upload claimed the resolved path with other bytes before this
			// commit moved: while the staging bytes exist and nothing was marked on
			// disk, a fresh target is chosen.
			if !stagingExists || m.previous == upload.StagingCommitted {
				return m.quarantine(upload.FailTargetConflict, errors.New("inbox target contains different bytes"))
			}
			next, err := resolve()
			if err != nil {
				return err
			}
			if next == target {
				return m.quarantine(upload.FailTargetConflict, errors.New("inbox target contains different bytes"))
			}
			if attempt+1 >= maxTargetAttempts {
				return fmt.Errorf("resolve non-conflicting inbox target for %s: %w", c.OriginalFilename, fs.ErrExist)
			}
			if err := cat.SetTarget(m.dl, c.ID, next.String()); err != nil {
				return err
			}
			target = next
			continue
		}
		if !stagingExists {
			return m.quarantine(upload.FailSourceMissing, errors.New("neither staged nor committed source exists"))
		}
		mover, err := s.Open(Within(m.dl), m.t.Row, m.t.Handle.Cutover, c.FileSize)
		if err != nil {
			return err
		}
		_, cerr := s.cfg.Upload.Commit(mover.Handle, mover.Admission, m.staged, target)
		if cerr == nil {
			break
		}
		if isBusy(cerr) {
			return cerr
		}
		if errors.Is(cerr, repofs.ErrDestinationExists) {
			if attempt+1 >= maxTargetAttempts {
				return cerr
			}
			continue
		}
		// The move failed for another reason: look at both ends again (amendment
		// 102, remedy a): the row's bytes at the target are a finished move.
		source, _ := s.observe(m.t, m.staged)
		after, _ := s.observe(m.t, target)
		code, finished := upload.MoveFailureCode(source.exists, after.exists, after.same(c))
		if finished {
			break
		}
		return m.quarantine(code, cerr)
	}

	if err := cat.MarkOnDisk(m.dl, c.ID, target.String()); err != nil {
		return err
	}
	final, err := s.cfg.Scan.Lstat(m.t.Handle, target)
	if err != nil || final.Size != c.FileSize {
		return fmt.Errorf("verify committed source stability: %w", errors.Join(err, errSizeChanged))
	}
	key, err := m.t.Handle.Rules.Key(target)
	if err != nil {
		return err
	}
	parent, err := m.t.Handle.Rules.ParentKey(target)
	if err != nil {
		return err
	}
	// The tuple the entry records is that of the final file (amendment 471);
	// CheckedNS stays zero, BindKnownContent sets it.
	stat := asset.Stat{Size: final.Size, MtimeNS: final.MtimeNs, CtimeNS: final.CtimeNs, FileID: final.FileID}
	if c.QuickFingerprint != "" {
		q, v := c.QuickFingerprint, c.QuickFingerprintVersion
		stat.QuickFingerprint, stat.QuickFingerprintVersion = &q, &v
	}
	known := scanstore.KnownContent{
		Repository: c.Repository, Owner: c.Owner, Path: target.String(), PathKey: key, ParentKey: parent,
		Type: media.Type, MimeType: c.MimeType, FullHash: c.FullHash,
		Stat:   stat,
		Commit: c.ID,
	}
	facts := s.sidecarAt(m.t, target, sidecar.Content{HashAlgorithm: sidecar.HashAlgorithm, ContentHash: strings.ToLower(c.FullHash), Size: final.Size})
	if err := cat.Bind(m.dl, known, facts); err != nil {
		return fmt.Errorf("activate materialized asset: %w", err)
	}
	return nil
}

// sidecarAt reads the sidecar of the file now at target for the content just
// proven for it (legacy: storage/scan/known.go:62-69, readSidecarAt): a file
// may land where an earlier catalog left its sidecar. Only a sidecar written
// for exactly that content is returned; none, one for other bytes, one this
// build cannot read and a read that fails are nil, and never fail the bind.
func (s *Service) sidecarAt(t Target, target repofs.Path, content sidecar.Content) *sidecar.Record {
	if s.cfg.Sidecars == nil {
		return nil
	}
	rec, err := s.cfg.Sidecars.ReadSidecar(t.Handle, target, repofs.SidecarContent{
		HashAlgorithm: content.HashAlgorithm, ContentHash: content.ContentHash, Size: content.Size,
	})
	if err != nil {
		s.log.Debug("upload: sidecar not applied", "path", target.String(), "error", err)
		return nil
	}
	return &sidecar.Record{
		Content:   content,
		Facts:     sidecar.Facts{Rating: rec.Rating, Liked: rec.Liked, Tags: rec.Tags},
		UpdatedAt: rec.UpdatedAt,
	}
}

var errSizeChanged = errors.New("the committed file is not the size of its content")

// verifyStaged reports whether the staged bytes exist, and that they are the
// bytes the commit recorded (staging_content_changed otherwise).
func (m *materializing) verifyStaged() (bool, error) {
	got, err := m.s.observe(m.t, m.staged)
	if err != nil {
		return false, err
	}
	if !got.exists {
		return false, nil
	}
	if !got.same(m.commit) {
		return false, m.quarantine(upload.FailStagingContentChange, errors.New("staging bytes no longer match their durable identity"))
	}
	return true, nil
}

// quarantine is the verdict of a failed attempt (amendment 101): a failure other
// than unsupported_media is preceded by one View for an entry recorded in the
// Repository for the content hash; when there is one the commit's bytes were
// imported and the attempt takes `complete`, leaving work/ to the sweep.
// Otherwise the staged session moves to `quarantine/uploads` and the row is
// quarantined with its durable code.
func (m *materializing) quarantine(code string, cause error) error {
	s, c, cat := m.s, m.commit, m.s.cfg.Catalog
	var recorded *compose.RecordedEntry
	if code != upload.FailUnsupportedMedia {
		var err error
		if recorded, err = cat.Recorded(m.dl, c.Repository, c.FullHash); err != nil {
			return errors.Join(cause, err)
		}
	}
	if upload.VerdictFor(code, recorded != nil) == upload.StagingOnComplete {
		if err := cat.Complete(m.dl, c.ID, recorded.Entry, recorded.Asset); err != nil {
			return errors.Join(cause, err)
		}
		m.completed = true
		return nil
	}
	failed := c.StagingPath
	if !m.session.IsZero() {
		if err := s.cfg.Upload.Quarantine(m.t.Handle, m.t.Admission, m.session); err != nil {
			cause = errors.Join(cause, fmt.Errorf("quarantine staging bytes: %w", err))
		} else if dir, derr := repofs.QuarantineUploadPath(m.session); derr == nil && !m.staged.IsZero() {
			failed = path.Join(dir.String(), m.staged.Base())
		}
	}
	if err := cat.Quarantine(m.dl, c.ID, failed, code, cause.Error()); err != nil {
		return errors.Join(cause, err)
	}
	s.log.Warn("staging commit quarantined", "commit", c.ID.String(), "code", code, "error", cause)
	return &quarantined{Code: code, Detail: cause.Error(), Cause: cause}
}

// observed is a path as the attempt saw it.
type observed struct {
	exists bool
	size   int64
	hash   string
}

func (o observed) same(c upload.StagingCommit) bool {
	return o.exists && o.size == c.FileSize && strings.EqualFold(o.hash, c.FullHash)
}

// observe is the existence of a regular file and, when it is one, its size and
// full hash (legacy: inspectFinal and hashStaging).
func (s *Service) observe(t Target, p repofs.Path) (observed, error) {
	e, err := s.cfg.Scan.Lstat(t.Handle, p)
	if errors.Is(err, fs.ErrNotExist) {
		return observed{}, nil
	}
	if err != nil {
		return observed{}, err
	}
	if e.Kind != repofs.KindFile {
		return observed{exists: true}, nil
	}
	h, err := s.cfg.Scan.Hash(t.Handle, p)
	if err != nil {
		return observed{}, err
	}
	return observed{exists: true, size: h.Size, hash: h.Hash}, nil
}

// exists is the predicate of repofs.ResolveTarget.
func (s *Service) exists(t Target) func(repofs.Path) (bool, error) {
	return func(p repofs.Path) (bool, error) {
		_, err := s.cfg.Scan.Lstat(t.Handle, p)
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		return err == nil, err
	}
}
