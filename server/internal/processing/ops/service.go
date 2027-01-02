// Package ops is the operations of the processing unit: a person's own state,
// the monitor's summary,
// the delivery diagnostics, the item pages of a stage and the whole-stage
// retry (legacy: server/internal/work/processing, server/internal/api/system/processing.go).
// Every read is a function of processing/store over the request's own reader,
// with the ledger's snapshot beside it; the retry is one transaction of
// processing/store on the foreground lane. This package decides what a request
// asks, which done counts are fresh enough, and which refusal an error is.
package ops

import (
	"time"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/cell"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/pipeline"
	"lumilio.dev/server/internal/processing"
	"lumilio.dev/server/internal/processing/store"
	"lumilio.dev/server/internal/work/states"
)

// ReadCatalog is what the read operations ask of the catalog: each method
// takes the request's reader first and runs on a snapshot of it. A test gives
// the operations a fake, so what is tested is the operations' own decisions and
// the statements are tested in processing/store.
type ReadCatalog interface {
	Facts(r *catalog.Reader, dl wait.Deadline, now time.Time) (processing.Facts, error)
	Of(r *catalog.Reader, dl wait.Deadline, user owner.UserID) (processing.MediaFacts, error)
	AwaitingNode(r *catalog.Reader, dl wait.Deadline, hold pipeline.Hold, user owner.UserID) (int64, error)
	Done(r *catalog.Reader, dl wait.Deadline) (map[pipeline.Stage]int64, error)
	Items(r *catalog.Reader, dl wait.Deadline, id processing.StageID, state processing.ItemState, limit int, cursor *processing.Cursor, now time.Time) ([]processing.Item, error)
}

// Catalog is the one write of processing/store, on the foreground writer
// under its budget.
type Catalog interface {
	Retry(dl wait.Deadline, id processing.StageID) (processing.RetryResult, error)
}

// NewReadCatalog is the ReadCatalog over the request's reader (DESIGN 9.3).
func NewReadCatalog() ReadCatalog { return liveReads{} }

// NewCatalog is the Catalog over the generation's foreground writer (DESIGN 6.1).
func NewCatalog(foreground *catalog.Writer) Catalog { return liveCatalog{fg: foreground} }

var monitor = store.Monitor{}

type liveReads struct{}

func (liveReads) Facts(r *catalog.Reader, dl wait.Deadline, now time.Time) (processing.Facts, error) {
	return catalog.View(r, dl.Within(wait.ReadSnapshot), monitor.Facts(now))
}

func (liveReads) Of(r *catalog.Reader, dl wait.Deadline, user owner.UserID) (processing.MediaFacts, error) {
	return catalog.View(r, dl.Within(wait.ReadSnapshot), monitor.Of(user))
}

func (liveReads) AwaitingNode(r *catalog.Reader, dl wait.Deadline, hold pipeline.Hold, user owner.UserID) (int64, error) {
	return catalog.View(r, dl.Within(wait.ReadSnapshot), monitor.AwaitingNode(hold, user))
}

func (liveReads) Done(r *catalog.Reader, dl wait.Deadline) (map[pipeline.Stage]int64, error) {
	return catalog.View(r, dl.Within(wait.ReadSnapshot), monitor.Done())
}

func (liveReads) Items(r *catalog.Reader, dl wait.Deadline, id processing.StageID, state processing.ItemState, limit int, cursor *processing.Cursor, now time.Time) ([]processing.Item, error) {
	return catalog.View(r, dl.Within(wait.ReadSnapshot), monitor.Items(id, state, limit, cursor, now))
}

type liveCatalog struct{ fg *catalog.Writer }

func (c liveCatalog) Retry(dl wait.Deadline, id processing.StageID) (processing.RetryResult, error) {
	return catalog.Transact(c.fg, dl.Within(wait.WriteForeground), monitor.Retry(id))
}

// ReadsConfig is what NewReads needs. Ledger is the method value of the
// generation's ledger snapshot, Hold the pipeline's word on which Assets wait
// for a Lumi node.
type ReadsConfig struct {
	Catalog ReadCatalog
	Hold    func(r *catalog.Reader, dl wait.Deadline) (pipeline.Hold, error)
	Ledger  func() states.LedgerFacts
	Clock   clock.Clock
}

// Reads is the processing unit's read operations; it holds no writer.
type Reads struct {
	cfg  ReadsConfig
	done *cell.Cell[doneCache]
}

// Config is what New needs.
type Config struct {
	Catalog Catalog
}

// Service is the processing unit's write operations.
type Service struct {
	cfg Config
}

// doneCache is the per-stage done counts of the last full pass and when it ran.
type doneCache struct {
	counts map[pipeline.Stage]int64
	at     time.Time
	valid  bool
}

// NewReads returns the read operations.
func NewReads(cfg ReadsConfig) *Reads {
	return &Reads{cfg: cfg, done: cell.New(doneCache{})}
}

// New returns the service.
func New(cfg Config) *Service { return &Service{cfg: cfg} }

// Summary is the monitor: the catalog's counts read in one snapshot, then the
// ledger's snapshot, folded by processing.Summarize (legacy: Reader.Summary;
// not an atomic cross-source snapshot, as it was not). The done counts of the
// per-file stages are those of the last pass when it is under a minute old.
//
// TODO(port): the old read handlers ran under a 10 s timeout of their own
// (processing.go:21); the reads here take the design's ReadSnapshot budget.
func (s *Reads) Summary(r *catalog.Reader, dl wait.Deadline) (processing.Summary, error) {
	now := s.cfg.Clock.Now().UTC()
	facts, err := s.cfg.Catalog.Facts(r, dl, now)
	if err != nil {
		return processing.Summary{}, err
	}
	if facts.AwaitingNode, err = s.awaitingNode(r, dl, 0); err != nil {
		return processing.Summary{}, err
	}
	if facts.Stages == nil {
		facts.Stages = map[processing.StageID]processing.StageFacts{}
	}
	done, err := s.doneCounts(r, dl, now)
	if err != nil {
		return processing.Summary{}, err
	}
	for _, spec := range processing.Stages {
		if spec.AssetStage == "" {
			continue
		}
		n := done[spec.AssetStage]
		c := facts.Stages[spec.ID]
		c.Done = &n
		facts.Stages[spec.ID] = c
	}
	return processing.Summarize(facts, s.cfg.Ledger()), nil
}

// Of is how the processing of one person's own Assets stands. It is for every
// signed-in person, so it says nothing of anyone else's. Assets that only wait
// for a Lumi node are not being processed, and only an administrator can do
// something about them, so they are not counted.
func (s *Reads) Of(r *catalog.Reader, dl wait.Deadline, user owner.UserID) (processing.MediaFacts, error) {
	m, err := s.cfg.Catalog.Of(r, dl, user)
	if err != nil {
		return processing.MediaFacts{}, err
	}
	awaiting, err := s.awaitingNode(r, dl, user)
	if err != nil {
		return processing.MediaFacts{}, err
	}
	m.InProgress = max(0, m.InProgress-awaiting)
	return m, nil
}

// awaitingNode is how many Assets only wait for a Lumi node; it reads the
// catalog's rows only while some are held.
func (s *Reads) awaitingNode(r *catalog.Reader, dl wait.Deadline, user owner.UserID) (int64, error) {
	hold, err := s.cfg.Hold(r, dl)
	if err != nil || hold == (pipeline.Hold{}) {
		return 0, err
	}
	return s.cfg.Catalog.AwaitingNode(r, dl, hold, user)
}

// doneCounts returns the cached counts, recomputed at most once per
// processing.DoneRefreshInterval.
func (s *Reads) doneCounts(r *catalog.Reader, dl wait.Deadline, now time.Time) (map[pipeline.Stage]int64, error) {
	last := cell.Do(s.done, func(c *doneCache) doneCache { return *c })
	if last.valid && now.Sub(last.at) < processing.DoneRefreshInterval {
		return last.counts, nil
	}
	counts, err := s.cfg.Catalog.Done(r, dl)
	if err != nil {
		return nil, err
	}
	cell.Do(s.done, func(c *doneCache) struct{} {
		*c = doneCache{counts: counts, at: now, valid: true}
		return struct{}{}
	})
	return counts, nil
}

// Deliveries is the delivery diagnostics: the ledger's snapshot with up to
// errorSamples recent errors per queue, the request clamped (a negative one is
// 5, one above 20 is 20).
func (s *Reads) Deliveries(errorSamples int) processing.Deliveries {
	return processing.DeliveriesOf(s.cfg.Ledger(), processing.ClampErrorSamples(errorSamples))
}

// Items is one page of a stage's failed or queued subjects. A stage outside
// the catalog is processing.ErrUnknownStage, before anything is read.
func (s *Reads) Items(r *catalog.Reader, dl wait.Deadline, id processing.StageID, state processing.ItemState, limit int, cursor string) (processing.ItemsPage, error) {
	if _, ok := processing.Lookup(id); !ok {
		return processing.ItemsPage{}, processing.ErrUnknownStage
	}
	limit = processing.ClampLimit(limit)
	var cur *processing.Cursor
	if c, ok := processing.ParseCursor(cursor); ok {
		cur = &c
	}
	rows, err := s.cfg.Catalog.Items(r, dl, id, state, limit, cur, s.cfg.Clock.Now().UTC())
	if err != nil {
		return processing.ItemsPage{}, err
	}
	return processing.PageOf(rows, limit), nil
}

// Retry re-requests at most processing.MaxRetryBatch failed subjects of a
// stage. An unknown stage and a stage with no retry are refused before the
// writer is asked (processing.DecideRetry), in that order.
func (s *Service) Retry(dl wait.Deadline, id processing.StageID) (processing.RetryResult, error) {
	if _, err := processing.DecideRetry(id); err != nil {
		return processing.RetryResult{}, err
	}
	return s.cfg.Catalog.Retry(dl, id)
}
