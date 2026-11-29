package scan

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"server/internal/catalog/catalogtx"
	"server/internal/catalog/dbtypes"
	"server/internal/catalog/repo"
	"server/internal/storage"
	"server/internal/storage/layout"
	"server/internal/storage/pathsemantics"
)

// MaxBatchRows bounds every writer transaction. The walk also bounds each
// batch in time: batchSizer keeps it near batchTarget, so a slow disk gets
// smaller batches instead of longer writer holds (the budget is 25 ms).
const (
	MaxBatchRows = 256
	minBatchRows = 16
	batchTarget  = 10 * time.Millisecond
)

// batchSizer adapts the walk's write batch to the measured cost per row:
// it halves after a transaction slower than the target and doubles after
// one well under it.
type batchSizer struct {
	mu   sync.Mutex
	rows int
}

func (b *batchSizer) size() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.rows == 0 {
		b.rows = 64
	}
	return b.rows
}

func (b *batchSizer) observe(rows int, took time.Duration) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.rows == 0 {
		b.rows = 64
	}
	switch {
	case took > batchTarget:
		b.rows = max(minBatchRows, b.rows/2)
	case took < batchTarget/2 && rows >= b.rows:
		b.rows = min(MaxBatchRows, b.rows*2)
	}
}

// RacyGranularity is the mtime resolution assumed when deciding whether an
// unchanged stat tuple can be trusted (Git's "racily clean" rule). Two
// seconds covers FAT and exFAT.
const RacyGranularity = 2 * time.Second

// Triggers and statuses stored in repository_scans.
const (
	TriggerManual   = "manual"
	TriggerPeriodic = "periodic"
	TriggerWatcher  = "watcher"
	TriggerStartup  = "startup"
	TriggerSettle   = "settle"

	StatusQueued    = "queued"
	StatusWalking   = "walking"
	StatusSweeping  = "sweeping"
	StatusCompleted = "completed"
	StatusOffline   = "offline"
	StatusFailed    = "failed"
	StatusCancelled = "cancelled"
)

// Entry states stored in repository_entries.
const (
	StatePendingHash = "pending_hash"
	StatePresent     = "present"
	StateMissing     = "missing"
	StateUnsupported = "unsupported"
	StateTrashed     = "trashed"

	KindFile      = "file"
	KindDirectory = "directory"
)

// Writer runs one named catalog write transaction. *db.DB satisfies it; the
// commit coordinator will in Phase 3.
type Writer interface {
	WithTx(ctx context.Context, operation catalogtx.Operation, fn func(*sql.Tx, *repo.Queries) error) error
}

// ActivateFunc runs inside the hash commit transaction after an entry is
// bound to an Asset, so downstream processing starts atomically with the
// binding.
type ActivateFunc func(ctx context.Context, tx *sql.Tx, queries *repo.Queries, repositoryID, entryID, assetID, contentID uuid.UUID) error

type Config struct {
	// Settle defers files modified more recently than this and schedules a
	// follow-up scan for them (repository_scan.settle_seconds).
	Settle time.Duration
	// TurnFiles and TurnDuration bound one walk turn; a turn always finishes
	// the directory it started.
	TurnFiles    int
	TurnDuration time.Duration
	Activate     ActivateFunc
	Now          func() time.Time
	// Logger records, at debug level, each sidecar a hash commit read or
	// restored; nil logs nothing.
	Logger *zap.Logger
}

type Scanner struct {
	reader *repo.Queries
	writer Writer
	files  *storage.RepositoryFSFactory
	config Config
	batch  batchSizer
}

func New(reader *repo.Queries, writer Writer, files *storage.RepositoryFSFactory, config Config) (*Scanner, error) {
	if reader == nil || writer == nil || files == nil {
		return nil, errors.New("scan requires a reader, a writer, and a repository filesystem factory")
	}
	if config.Settle < 0 {
		return nil, errors.New("settle window must not be negative")
	}
	if config.TurnFiles <= 0 {
		config.TurnFiles = 4096
	}
	if config.TurnDuration <= 0 {
		config.TurnDuration = 250 * time.Millisecond
	}
	if config.Now == nil {
		config.Now = func() time.Time { return time.Now().UTC() }
	}
	if config.Logger == nil {
		config.Logger = zap.NewNop()
	}
	return &Scanner{reader: reader, writer: writer, files: files, config: config}, nil
}

// PathKey maps a repository-relative path to the comparison key the index
// stores for it, under the rule persisted on the repository row. Lookups by
// path outside the scanner (the recovery service proving a Studio record's
// source) must key the same way.
func (s *Scanner) PathKey(ctx context.Context, repositoryID uuid.UUID, relative string) (string, error) {
	semantics, err := repositorySemantics(ctx, s.reader, repositoryID)
	if err != nil {
		return "", err
	}
	return pathKey(semantics, relative)
}

// repositoryReader is the one catalog read key derivation needs; *repo.Queries
// satisfies it inside and outside a transaction.
type repositoryReader interface {
	GetRepository(ctx context.Context, repoID uuid.UUID) (repo.Repository, error)
}

// repositorySemantics reads the name comparison rule the repository's entries
// are keyed under. It is the rule measured on the repository's volume when it
// was registered or reconnected, never the host's default: a case-insensitive
// disk on Linux and a case-sensitive one on macOS key by their own rules.
func repositorySemantics(ctx context.Context, reader repositoryReader, repositoryID uuid.UUID) (pathsemantics.Semantics, error) {
	repository, err := reader.GetRepository(ctx, repositoryID)
	if err != nil {
		return pathsemantics.Semantics{}, fmt.Errorf("read repository volume rule: %w", err)
	}
	return SemanticsOf(repository), nil
}

// SemanticsOf is the rule a repository row's entries are keyed under.
func SemanticsOf(repository repo.Repository) pathsemantics.Semantics {
	return storage.RepositoryVolumeRule(repository)
}

// pathKey maps a relative path to its comparison key under one rule.
func pathKey(semantics pathsemantics.Semantics, relative string) (string, error) {
	return semantics.PathKey(relative)
}

func parentOf(relative string) string {
	if index := strings.LastIndexByte(relative, '/'); index >= 0 {
		return relative[:index]
	}
	return ""
}

// commonAncestor is the deepest directory containing both scopes; the empty scope is the
// whole repository.
func commonAncestor(left, right string) string {
	if left == "" || right == "" {
		return ""
	}
	a, b := strings.Split(left, "/"), strings.Split(right, "/")
	shared := make([]string, 0, min(len(a), len(b)))
	for index := 0; index < len(a) && index < len(b) && a[index] == b[index]; index++ {
		shared = append(shared, a[index])
	}
	return strings.Join(shared, "/")
}

// ErrRepositoryGone reports a scan requested for a repository that was
// removed, for example by a watcher batch that closed after the removal.
var ErrRepositoryGone = errors.New("repository no longer exists")

// Request queues a scan of scope (empty for the whole repository). At most one
// scan per repository is queued: a new request joins it, widening its scope
// and keeping the earlier start time. notBefore delays a settle follow-up.
func (s *Scanner) Request(ctx context.Context, repositoryID uuid.UUID, trigger, scope, requestedBy string, notBefore time.Time) (repo.RepositoryScan, bool, error) {
	var scan repo.RepositoryScan
	var coalesced bool
	err := s.writer.WithTx(ctx, catalogtx.OperationRepositoryScanRequest, func(_ *sql.Tx, queries *repo.Queries) error {
		var err error
		scan, coalesced, err = s.requestTx(ctx, queries, repositoryID, trigger, scope, requestedBy, notBefore)
		return err
	})
	return scan, coalesced, err
}

func (s *Scanner) requestTx(ctx context.Context, queries *repo.Queries, repositoryID uuid.UUID, trigger, scope, requestedBy string, notBefore time.Time) (repo.RepositoryScan, bool, error) {
	switch trigger {
	case TriggerManual, TriggerPeriodic, TriggerWatcher, TriggerStartup, TriggerSettle:
	default:
		return repo.RepositoryScan{}, false, fmt.Errorf("unknown scan trigger %q", trigger)
	}
	scope = strings.Trim(scope, "/")
	if scope != "" {
		if _, err := layout.ParseMedia(scope); err != nil {
			return repo.RepositoryScan{}, false, err
		}
	}
	now := s.config.Now()
	start := dbtypes.Timestamp{}
	if !notBefore.IsZero() && notBefore.After(now) {
		start = dbtypes.NewTimestamp(notBefore)
	}
	queued, err := queries.GetQueuedRepositoryScan(ctx, repositoryID)
	switch {
	case err == nil:
		// NULL means "now", so it beats any delayed start.
		if queued.NotBefore.Valid && (!start.Valid || start.Time.Before(queued.NotBefore.Time)) {
			queued.NotBefore = start
		}
		joined, joinErr := queries.CoalesceQueuedRepositoryScan(ctx, repo.CoalesceQueuedRepositoryScanParams{
			ScopePath: commonAncestor(queued.ScopePath, scope), NotBefore: queued.NotBefore,
			UpdatedAt: dbtypes.NewTimestamp(now), ScanID: queued.ScanID,
		})
		return joined, true, joinErr
	case !errors.Is(err, sql.ErrNoRows):
		return repo.RepositoryScan{}, false, err
	}
	if _, err := queries.GetRepository(ctx, repositoryID); errors.Is(err, sql.ErrNoRows) {
		return repo.RepositoryScan{}, false, ErrRepositoryGone
	} else if err != nil {
		return repo.RepositoryScan{}, false, err
	}
	var by *string
	if requestedBy != "" {
		by = &requestedBy
	}
	created, err := queries.InsertRepositoryScan(ctx, repo.InsertRepositoryScanParams{
		ScanID: uuid.New(), RepositoryID: repositoryID, Trigger: trigger, ScopePath: scope,
		NotBefore: start, RequestedBy: by, CreatedAt: dbtypes.NewTimestamp(now),
	})
	return created, false, err
}
