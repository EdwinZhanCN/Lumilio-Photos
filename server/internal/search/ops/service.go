// Package ops is the operations of the search unit: the deliveries of the two
// projections it owns (the groups ocr and asset_reindex of
// rebuild_projection_batch, DESIGN 7.4 "Routing"), their deriver sources and
// repair, the OCR text index the generation opens at step 7.2 and closes at
// shutdown (amendments 006, 453), the rebuild request, the searches of the
// search routes and the gallery's semantic list (amendment 465), and the
// reads of the indexing statistics and of a rebuild receipt. Every
// transaction body is a function of search/store or search/compose; this
// package decides when, on which lane and for how long.
package ops

import (
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/blevesearch/bleve/v2"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
	lumenops "lumilio.dev/server/internal/lumen/ops"
	"lumilio.dev/server/internal/pipeline"
	"lumilio.dev/server/internal/search"
	"lumilio.dev/server/internal/search/compose"
	"lumilio.dev/server/internal/settings"
	"lumilio.dev/server/internal/statefs"
	"lumilio.dev/server/internal/work"
	"lumilio.dev/server/internal/work/states"
)

// Settings is the ML configuration's read (settings/ops).
type Settings interface {
	ML(r *catalog.Reader, dl wait.Deadline) (settings.ML, error)
}

// Config is what New needs.
type Config struct {
	Catalog Catalog
	// Reader is the generation's reader: the settings' reads and the reads of
	// the search routes, which are Write operations (they embed a query).
	Reader   *catalog.Reader
	Settings Settings
	Lumen    lumenops.Client
	// Index is the generation's OCR index handle; IndexPath its directory.
	Index     *Index
	IndexPath string
	// PostRestore says the catalog was just restored: the index is rebuilt.
	PostRestore bool
	Clock       clock.Clock
	Log         *slog.Logger
}

// Service is the search unit's operations.
type Service struct {
	cfg Config
	log *slog.Logger
}

// New returns the service. A nil Index is a closed one; a nil Lumen client is
// the disabled one.
func New(cfg Config) *Service {
	if cfg.Index == nil {
		cfg.Index = &Index{}
	}
	if cfg.Lumen == nil {
		cfg.Lumen = lumenops.Disabled{Clock: cfg.Clock}
	}
	log := cfg.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Service{cfg: cfg, log: log}
}

// mlOf is the part of the ML configuration the search unit reads.
func mlOf(m settings.ML) search.ML {
	return search.ML{
		SemanticEnabled: m.SemanticEnabled, BioCLIPEnabled: m.BioCLIPEnabled, OCREnabled: m.OCREnabled,
		FaceEnabled: m.FaceEnabled, VideoSemanticEnabled: m.VideoSemanticEnabled,
	}
}

func (s *Service) ml(dl wait.Deadline) (search.ML, error) {
	m, err := s.cfg.Settings.ML(s.cfg.Reader, dl)
	if err != nil {
		return search.ML{}, fmt.Errorf("read ML settings: %w", err)
	}
	return mlOf(m), nil
}

// ---------------------------------------------------------------------------
// The deliveries

// Registrations are the two routes the search unit serves, each with the
// budget of a projection (DESIGN 7.4; sweep 437).
func (s *Service) Registrations() []work.Registration {
	return []work.Registration{
		{Kind: search.Kind, Group: search.GroupOCR, Budget: wait.DeliveryProjection, Handler: s.OCR},
		{Kind: search.Kind, Group: search.GroupReindex, Budget: wait.DeliveryProjection, Handler: s.Reindex},
	}
}

// Sources are the deriver's two reads: the running OCR pass, and the reindex
// requests that have a page to do (DESIGN 7.3).
func (s *Service) Sources() []work.Source {
	return []work.Source{
		{Name: "ocr-projection", Read: func(time.Time) db.Read[states.Plan] { return ocrPass.Derive() }},
		{Name: "asset-reindex", Read: func(time.Time) db.Read[states.Plan] { return reindexRows.Derive(search.DeriveBatch) }},
	}
}

// Repairs are the deriver's writes at the start of every pass: the OCR pass's
// E1 (searchstore.OCRPass.Open).
func (s *Service) Repairs() []work.Repair {
	return []work.Repair{{Name: "ocr-projection-open", Write: compose.OpenPass()}}
}

// outcomeOf maps an error of a delivery step: a stale plan or commit is a
// delivery nobody wants any more, anything else is retried.
func outcomeOf(err error) work.Outcome {
	if errors.Is(err, search.ErrStale) {
		return work.Stale()
	}
	return work.Retry(err)
}

// OCR is one batch of the OCR pass (legacy: app/pipeline_runtime.go:551-568):
// the outbox's next batch, the documents of its Assets (an Asset with none is
// removed from the index), written to the index first (the fence of amendment
// 006: a closed index refuses), then the batch's commit, complete when no row
// is left beyond it.
func (s *Service) OCR(dl wait.Deadline, d work.Delivery) work.Outcome {
	key, err := search.ParseOCRKey(d.Key)
	if err != nil {
		return work.Cancel(err)
	}
	page, err := s.cfg.Catalog.OCRBatch(dl, search.OutboxBatch)
	if err != nil {
		return outcomeOf(err)
	}
	assets := make([]id.ID, 0, len(page.Entries))
	for _, e := range page.Entries {
		assets = append(assets, e.Asset)
	}
	docs, err := s.cfg.Catalog.OCRDocuments(dl, assets)
	if err != nil {
		return outcomeOf(err)
	}
	if err := s.cfg.Index.Apply(mutations(page.Entries, docs)); err != nil {
		return outcomeOf(err)
	}
	res, err := s.cfg.Catalog.OCRCommit(dl, search.PassClaim{Source: key.Source, Version: key.Version, Complete: !page.More}, page.Entries)
	if err != nil {
		return outcomeOf(err)
	}
	if page.More {
		return work.More(0)
	}
	if res.Outcome == search.CommitApplied {
		return work.Done()
	}
	return work.Stale()
}

// mutations is the index's change for a batch: each Asset's document, or its
// removal when it has none (legacy: bleveocr PrepareBatch).
func mutations(entries []search.OutboxEntry, docs map[id.ID]search.OCRSource) []Mutation {
	out := make([]Mutation, 0, len(entries))
	for _, e := range entries {
		src, ok := docs[e.Asset]
		if !ok {
			out = append(out, Mutation{Asset: e.Asset})
			continue
		}
		d := search.BuildDocument(src)
		out = append(out, Mutation{Asset: e.Asset, Document: &d})
	}
	return out
}

// Reindex is one page of a rebuild request (legacy:
// app/pipeline_runtime.go:583-599): the page planned under the ML
// configuration read now, then its transaction. A page whose request moved on
// or finished, or whose commit was stale or a duplicate, is stale.
func (s *Service) Reindex(dl wait.Deadline, d work.Delivery) work.Outcome {
	key, err := search.ParseReindexKey(d.Key)
	if err != nil {
		return work.Cancel(err)
	}
	ml, err := s.ml(dl)
	if err != nil {
		return outcomeOf(err)
	}
	planned, err := s.cfg.Catalog.PlanPage(dl, key.Receipt, key.Revision, ml)
	if err != nil {
		return outcomeOf(err)
	}
	if !planned.OK {
		return work.Stale()
	}
	dec, err := s.cfg.Catalog.ReindexPage(dl, planned.Page)
	if err != nil {
		return outcomeOf(err)
	}
	if dec.Outcome != search.CommitApplied {
		return work.Stale()
	}
	if planned.Page.More {
		return work.More(0)
	}
	return work.Done()
}

// ---------------------------------------------------------------------------
// Step 7.2 and shutdown

// OpenStores is the search unit's entry of step 7.2 (DESIGN 8.2, amendment
// 453): the OCR index opened for this generation, and rebuilt from the
// catalog first when it is missing, does not open, is of another mapping, or
// the catalog was just restored (ocr-index-outbox E4, ocr-projection-pass
// E9); then the semantic vector index's E3 once.
func (s *Service) OpenStores(dl wait.Deadline) error {
	if err := s.openIndex(dl); err != nil {
		return err
	}
	// TODO(port): the old server reconciled the vector index at every catalog
	// open, and a failure there failed the open (legacy:
	// catalog/vectorindex Reconcile); no design entry places it, so it runs
	// once per generation here and its error ends startup.
	if _, err := s.cfg.Catalog.Reconcile(dl); err != nil {
		return fmt.Errorf("reconcile the semantic vector index: %w", err)
	}
	return nil
}

func (s *Service) openIndex(dl wait.Deadline) error {
	path := s.cfg.IndexPath
	if path == "" {
		return errors.New("search: no OCR index path")
	}
	if !s.cfg.PostRestore {
		raw, err := openHealthy(path)
		if err == nil {
			return s.cfg.Index.set(path, raw)
		}
		exists, xerr := statefs.Exists(path)
		if xerr != nil {
			return fmt.Errorf("inspect OCR Bleve index: %w", xerr)
		}
		if exists {
			s.log.Warn("OCR index unusable; rebuilding", "path", path, "error", err)
		}
	}
	raw, err := s.rebuild(dl, path)
	if err != nil {
		return fmt.Errorf("rebuild OCR Bleve index: %w", err)
	}
	return s.cfg.Index.set(path, raw)
}

// rebuild fills a new index from the catalog's documents in id order and
// installs it, then clears the outbox rows at or below the revision read of
// each Asset (legacy: bleveocr rebuild, QUESTIONS E155).
func (s *Service) rebuild(dl wait.Deadline, path string) (bleve.Index, error) {
	b, err := newBuilder(path)
	if err != nil {
		return nil, err
	}
	var read []search.OutboxEntry
	var after id.ID
	for {
		batch, err := s.cfg.Catalog.DocumentsAfter(dl, after, search.RebuildBatch)
		if err != nil {
			return nil, errors.Join(fmt.Errorf("read OCR rebuild batch: %w", err), b.Abort())
		}
		if len(batch) == 0 {
			break
		}
		if err := b.Add(batch); err != nil {
			return nil, errors.Join(err, b.Abort())
		}
		for _, src := range batch {
			if src.Revision > 0 {
				read = append(read, search.OutboxEntry{Asset: src.Asset, Revision: src.Revision})
			}
		}
		after = batch[len(batch)-1].Asset
		if len(batch) < search.RebuildBatch {
			break
		}
	}
	ix, err := b.Install()
	if err != nil {
		return nil, err
	}
	if _, err := s.cfg.Catalog.Rebuilt(dl, read); err != nil {
		return nil, errors.Join(fmt.Errorf("clear OCR index outbox: %w", err), ix.Close())
	}
	return ix, nil
}

// CloseStores closes the OCR index at shutdown; a delivery that outlived the
// generation then has its writes refused (amendment 006).
func (s *Service) CloseStores(wait.Deadline) error { return s.cfg.Index.Close() }

// ---------------------------------------------------------------------------
// The rebuild request

// RebuildRequest is a rebuild request as the route read it: the Repository
// text trimmed ("" for every one), the tasks parsed, the limit (0 for the
// default), and the flags.
type RebuildRequest struct {
	Repository    string
	Tasks         []search.Task
	Limit         int
	MissingOnly   bool
	ResetSemantic bool
}

// Rebuilt is what a rebuild request came to: the receipt (zero when nothing
// was queued) and the plan.
type Rebuilt struct {
	Receipt id.ID
	Plan    search.ReindexPlan
}

// Rebuild is POST /api/v1/assets/indexing/rebuild after the route's own
// refusals (legacy: indexing.EnqueueReindexAssets, IX:321-383): a semantic
// reset of one Repository is refused before anything is read; the ML
// configuration decides the tasks; a request whose every task is off writes
// nothing; any other writes its request row and receipt, at the interactive
// priority the old handler gave it.
func (s *Service) Rebuild(dl wait.Deadline, in RebuildRequest) (Rebuilt, error) {
	var repository id.ID
	if in.Repository != "" {
		v, err := id.Parse(in.Repository)
		if err != nil {
			return Rebuilt{}, fmt.Errorf("%w: invalid repository ID: %w", search.ErrInvalid, err)
		}
		repository = v
	}
	input := search.ReindexInput{
		Repository: repository, Tasks: in.Tasks, Limit: in.Limit, MissingOnly: in.MissingOnly, ResetSemantic: in.ResetSemantic,
	}
	if in.ResetSemantic && !repository.IsZero() {
		return Rebuilt{}, search.ErrResetNeedsGlobalScope
	}
	ml, err := s.ml(dl)
	if err != nil {
		return Rebuilt{}, err
	}
	plan, err := search.PlanReindex(input, ml)
	if err != nil {
		return Rebuilt{}, err
	}
	if !plan.Create {
		return Rebuilt{Plan: plan}, nil
	}
	rid, err := s.cfg.Catalog.Request(dl, search.ReindexRequest{
		Repository: repository, Tasks: plan.Requested, Limit: plan.Limit, MissingOnly: plan.MissingOnly,
		ResetSemantic: in.ResetSemantic, Priority: int(pipeline.Interactive),
	})
	if err != nil {
		return Rebuilt{}, fmt.Errorf("queue reindex request: %w", err)
	}
	return Rebuilt{Receipt: rid, Plan: plan}, nil
}
