package ops

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/proof"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/receipt"
	"lumilio.dev/server/internal/repofs"
	scanstore "lumilio.dev/server/internal/scan/store"
	"lumilio.dev/server/internal/sidecar"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
	"lumilio.dev/server/internal/upload"
	"lumilio.dev/server/internal/upload/compose"
	uploadops "lumilio.dev/server/internal/upload/ops"
)

// maxTargetAttempts bounds the re-picks of an inbox target (legacy:
// maxCommitTargetAttempts).
const maxTargetAttempts = 16

// Target is a Repository an import writes to: its row, the handle repofs opens
// and the admission of the write.
type Target struct {
	Row       storagestore.Repo
	Handle    repofs.Repo
	Admission proof.Admission
}

// handle is the Repository as repofs opens it: its row, and the cutover of
// the access.View that read the row.
func handle(r storagestore.Repo, cutover repofs.Cutover) repofs.Repo {
	return repofs.Repo{ID: r.ID, Location: r.Location, Dir: r.Path,
		Rules:        repofs.VolumeRules{Case: repofs.CaseMode(r.Rules.Case), Norm: repofs.Normalization(r.Rules.Norm)},
		Cutover:      cutover,
		Reachability: string(r.Reachability)}
}

// open admits a write of size bytes to the Repository (legacy:
// CheckRepositoryWriteCapacity): the live facts of its directory decide, and the
// proof the file steps take is made here. cutover is that of the access.View
// that read row.
func (s *Service) open(dl wait.Deadline, row storagestore.Repo, cutover repofs.Cutover, size int64) (Target, error) {
	adm, err := s.cfg.Admit(s.cfg.Reader, dl, row.ID, uint64(max(size, 0)))
	if err != nil {
		return Target{}, err
	}
	return Target{Row: row, Handle: handle(row, cutover), Admission: adm}, nil
}

func isBusy(err error) bool {
	return errors.Is(err, repofs.ErrBusy) || errors.Is(err, storage.ErrRepositoryBusy) || errors.Is(err, upload.ErrBusy)
}

// errCommitMissing is a staging commit whose row went with its Repository.
var errCommitMissing = errors.New("load staging commit: no such commit")

// quarantined is a staging commit that reached its durable quarantined state
// (legacy: StagingQuarantinedError).
type quarantined struct {
	Code, Detail string
	Cause        error
}

func (q *quarantined) Error() string {
	code := q.Code
	if code == "" {
		code = receipt.CodeStagingQuarantined
	}
	return fmt.Sprintf("staging commit is quarantined (%s): %s", code, q.Detail)
}
func (q *quarantined) Unwrap() error { return q.Cause }

// placement is the Repository's placement strategy and duplicate mode, from the
// marker config the catalog caches (`repositories.config`); the creation
// defaults when it holds none.
func placement(cfg []byte) (repofs.Strategy, repofs.DuplicateMode) {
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

// Materialized is the Asset a staging commit became; Asset is zero when the
// commit completed without one.
type Materialized struct{ Asset id.ID }

// materialize resumes one staging commit by its identifier (legacy:
// SourceMaterializer.MaterializeCommit): claim it, choose the inbox target, move
// the staged bytes there, record that they are on disk, bind the entry and the
// Asset through the known-content bind and complete the commit. It is the
// materialize of upload-svc, run synchronously by the import so that the
// source cannot advance its cursor ahead of the catalog (legacy:
// CloudSyncConsumer.Run; DESIGN 6.4, 6.3).
func (s *Service) materialize(dl wait.Deadline, cid id.ID) (Materialized, error) {
	cat := s.cfg.Catalog
	c, err := cat.Commit(dl, cid)
	if err != nil {
		return Materialized{}, err
	}
	if c == nil {
		return Materialized{}, errCommitMissing
	}
	switch {
	case c.State == upload.StagingCompleted && !c.Asset.IsZero():
		return Materialized{Asset: c.Asset}, nil
	case c.State == upload.StagingQuarantined:
		return Materialized{}, &quarantined{Code: c.FailureCode, Detail: c.FailureDetail}
	}
	previous := c.State
	claimed, err := cat.Claim(dl, cid)
	if err != nil {
		return Materialized{}, fmt.Errorf("claim staging commit: %w", err)
	}
	stamped, err := cat.Repository(s.cfg.Stamper, dl, claimed.Repository)
	if err != nil {
		return Materialized{}, err
	}
	found := stamped.Value
	if !found.Found {
		return Materialized{}, storage.ErrRepositoryNotFound
	}
	// Only the Repository's upload admission is checked here, with no bytes asked
	// for; the capacity of the move is checked just before the move (legacy:
	// materializer.go:170-172, 263-265).
	t, err := s.open(dl, found.Repo, stamped.Cutover, 0)
	if err != nil {
		return Materialized{}, err
	}
	m := &materializing{s: s, dl: dl, t: t, commit: claimed, previous: previous}
	if err := m.run(); err != nil {
		return Materialized{}, err
	}
	return Materialized{Asset: m.asset}, nil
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
	asset    id.ID
	// completed is set when a verdict took `complete`: the attempt ends there.
	completed bool
}

func (m *materializing) run() error {
	s, c, cat := m.s, m.commit, m.s.cfg.Catalog
	staged, perr := repofs.ParseStaged(c.StagingPath)
	if perr == nil {
		m.staged = staged
		if session, ok := repofs.StagedSession(staged); ok {
			m.session = session
		} else {
			perr = fmt.Errorf("%s names no session", c.StagingPath)
		}
	}
	media, err := uploadops.ValidateFile(c.OriginalFilename)
	if err != nil {
		return m.quarantine(upload.FailUnsupportedMedia, err)
	}
	if perr != nil {
		return m.quarantine(upload.FailInvalidStagingHandle, perr)
	}
	strategy, duplicate := placement(m.t.Row.Config)
	resolve := func() (repofs.Path, error) {
		return repofs.ResolveTarget(repofs.Placement{
			Strategy: strategy, Duplicate: duplicate, CommitTime: s.cfg.Clock.Now().UTC(), OriginalFilename: c.OriginalFilename, ContentHash: c.FullHash,
		}, s.exists(m.t), s.cfg.IDs)
	}
	var target repofs.Path
	if c.TargetPath != "" {
		if target, err = repofs.ParseMedia(c.TargetPath); err != nil {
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
			// Another commit claimed the resolved path with other bytes before this
			// one moved: while the staging bytes exist and nothing was marked on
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
		mover, err := s.open(m.dl, m.t.Row, m.t.Handle.Cutover, c.FileSize)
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
	bound, err := cat.BindKnown(m.dl, known, facts)
	if err != nil {
		return fmt.Errorf("activate materialized asset: %w", err)
	}
	m.asset = bound.Asset
	return nil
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

// quarantine is the verdict of a failed attempt (upload amendment 101): a
// failure other than unsupported_media is preceded by one read for an entry
// recorded in the Repository for the content hash; when there is one the
// commit's bytes were imported and the attempt takes `complete`. Otherwise the
// staged session moves to `quarantine/uploads` and the row is quarantined with
// its durable code.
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
		m.asset = recorded.Asset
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
	if err := cat.QuarantineCommit(m.dl, c.ID, failed, code, cause.Error()); err != nil {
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
