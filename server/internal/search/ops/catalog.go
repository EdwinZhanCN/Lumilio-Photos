package ops

import (
	"errors"

	"lumilio.dev/server/internal/browse"
	browsestore "lumilio.dev/server/internal/browse/store"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	meaningstore "lumilio.dev/server/internal/meaning/store"
	"lumilio.dev/server/internal/place"
	"lumilio.dev/server/internal/search"
	"lumilio.dev/server/internal/search/compose"
	searchstore "lumilio.dev/server/internal/search/store"
)

// Catalog is what the operations ask of the catalog: one method for each read
// and each write of search/store and search/compose that a delivery, a step or
// a request makes. Its production form (NewCatalog) puts each on its lane and
// under its budget; a test gives the operations a fake, so what is tested is
// the operations' own decisions and the transaction bodies are tested where
// they are written.
type Catalog interface {
	// The OCR delivery: the outbox's next batch, the documents of its Assets,
	// and the batch's commit (background lane).
	OCRBatch(dl wait.Deadline, limit int) (searchstore.OutboxPage, error)
	OCRDocuments(dl wait.Deadline, assets []id.ID) (map[id.ID]search.OCRSource, error)
	OCRCommit(dl wait.Deadline, claim search.PassClaim, entries []search.OutboxEntry) (searchstore.CommitResult, error)
	// The reindex delivery: the page planned, then its transaction
	// (background lane).
	PlanPage(dl wait.Deadline, receipt id.ID, revision uint64, ml search.ML) (compose.Planned, error)
	ReindexPage(dl wait.Deadline, p compose.Page) (search.PageDecision, error)
	// The OCR index's rebuild at step 7.2: the documents after an Asset, in id
	// order, and the outbox rows at or below what was read cleared.
	DocumentsAfter(dl wait.Deadline, after id.ID, batch int) ([]search.OCRSource, error)
	Rebuilt(dl wait.Deadline, read []search.OutboxEntry) (int, error)
	// Reconcile is the semantic vector index's E3 at step 7.2; a step that
	// trains is left to the vector-index loop.
	Reconcile(dl wait.Deadline) (search.Reconcile, error)
	// The vector-index loop: the row, a training on the reader, and the policy
	// step with its outcome (background lane).
	VectorRow(dl wait.Deadline) (search.VectorRow, error)
	TrainVectors(dl wait.Deadline, threads int) (search.Training, error)
	MaintainVectors(dl wait.Deadline, t search.Training) (search.Maintenance, error)
	// Request writes a rebuild request and its receipt (foreground lane).
	Request(dl wait.Deadline, req search.ReindexRequest) (id.ID, error)

	// The reads of a search, each on the reader it is given.
	DefaultSpace(r *catalog.Reader, dl wait.Deadline) (*search.Space, error)
	QueryAsset(r *catalog.Reader, dl wait.Deadline, a id.ID) (owner.UserID, error)
	EventAssets(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, event string) ([]id.ID, error)
	RegionAssets(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, region string) ([]id.ID, error)
	PlaceAssets(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, repository *string, key place.Key) ([]id.ID, error)
	Items(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, p browse.Params, assets []id.ID) (browsestore.ItemsPage, error)
	Admitted(r *catalog.Reader, dl wait.Deadline, f compose.Filter, assets []id.ID) (map[id.ID]bool, error)
	Text(r *catalog.Reader, dl wait.Deadline, q compose.TextQuery) (compose.Fused, error)
	Visual(r *catalog.Reader, dl wait.Deadline, q compose.VisualQuery) ([]compose.Ref, error)
	List(r *catalog.Reader, dl wait.Deadline, q compose.ListQuery) (browsestore.ItemsPage, error)
}

// NewCatalog is the Catalog over the generation's catalog: a delivery's and a
// step's reads on the generation's reader and its commits on the background
// writer, a request on the foreground writer (DESIGN 6.1, amendment 413).
func NewCatalog(reader *catalog.Reader, foreground, background *catalog.Writer) Catalog {
	return liveCatalog{reader: reader, fg: foreground, bg: background}
}

type liveCatalog struct {
	reader *catalog.Reader
	fg, bg *catalog.Writer
}

var (
	reindexRows = searchstore.Reindex{}
	ocrOutbox   = searchstore.OCROutbox{}
	ocrResults  = searchstore.OCRResults{}
	ocrPass     = searchstore.OCRPass{}
	embeddings  = searchstore.Embeddings{}
	vectorIndex = searchstore.VectorIndex{}
	browseRows  = browsestore.Browse{}
	searchReads = compose.Search{}
	errNoReader = errors.New("search: read without a reader")
)

func view[T any](r *catalog.Reader, dl wait.Deadline, x db.Read[T]) (T, error) {
	if r == nil {
		var zero T
		return zero, errNoReader
	}
	return catalog.View(r, dl.Within(wait.ReadSnapshot), x)
}

func (c liveCatalog) OCRBatch(dl wait.Deadline, limit int) (searchstore.OutboxPage, error) {
	return view(c.reader, dl, ocrOutbox.Batch(limit))
}

// OCRDocuments reads in the system scope: the index holds every owner's text,
// and the queries filter by owner.
func (c liveCatalog) OCRDocuments(dl wait.Deadline, assets []id.ID) (map[id.ID]search.OCRSource, error) {
	return view(c.reader, dl, ocrResults.Documents(owner.System(), assets))
}

func (c liveCatalog) OCRCommit(dl wait.Deadline, claim search.PassClaim, entries []search.OutboxEntry) (searchstore.CommitResult, error) {
	return catalog.Transact(c.bg, dl.Within(wait.WriteBackground), ocrPass.Commit(claim, entries))
}

func (c liveCatalog) PlanPage(dl wait.Deadline, receipt id.ID, revision uint64, ml search.ML) (compose.Planned, error) {
	return view(c.reader, dl, compose.PlanPage(receipt, revision, ml))
}

func (c liveCatalog) ReindexPage(dl wait.Deadline, p compose.Page) (search.PageDecision, error) {
	return catalog.Transact(c.bg, dl.Within(wait.WriteBackground), compose.ReindexPage(p))
}

func (c liveCatalog) DocumentsAfter(dl wait.Deadline, after id.ID, batch int) ([]search.OCRSource, error) {
	return view(c.reader, dl, ocrResults.DocumentsAfter(owner.System(), after, batch))
}

func (c liveCatalog) Rebuilt(dl wait.Deadline, read []search.OutboxEntry) (int, error) {
	return catalog.Transact(c.bg, dl.Within(wait.WriteBackground), ocrOutbox.Rebuilt(read))
}

// Reconcile defers a step that trains: a training reads up to 100 000 vectors
// and runs on the reader, not inside the startup's write transaction.
func (c liveCatalog) Reconcile(dl wait.Deadline) (search.Reconcile, error) {
	return catalog.Transact(c.bg, dl.Within(wait.WriteBackground), vectorIndex.Reconcile(search.Training{Outcome: search.TrainDeferred}))
}

func (c liveCatalog) VectorRow(dl wait.Deadline) (search.VectorRow, error) {
	return view(c.reader, dl, vectorIndex.Row())
}

func (c liveCatalog) TrainVectors(dl wait.Deadline, threads int) (search.Training, error) {
	if c.reader == nil {
		return search.Training{}, errNoReader
	}
	return catalog.View(c.reader, dl.Within(wait.VectorTraining), vectorIndex.Train(threads))
}

func (c liveCatalog) MaintainVectors(dl wait.Deadline, t search.Training) (search.Maintenance, error) {
	return catalog.Transact(c.bg, dl.Within(wait.WriteBackground), vectorIndex.Maintain(t))
}

func (c liveCatalog) Request(dl wait.Deadline, req search.ReindexRequest) (id.ID, error) {
	return catalog.Transact(c.fg, dl, reindexRows.Request(req))
}

func (liveCatalog) DefaultSpace(r *catalog.Reader, dl wait.Deadline) (*search.Space, error) {
	return view(r, dl, embeddings.Default(search.EmbeddingSemantic))
}

func (liveCatalog) QueryAsset(r *catalog.Reader, dl wait.Deadline, a id.ID) (owner.UserID, error) {
	return view(r, dl, searchReads.QueryAsset(a))
}

func (liveCatalog) EventAssets(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, event string) ([]id.ID, error) {
	return view(r, dl, browseRows.EventAssets(sc, event))
}

func (liveCatalog) RegionAssets(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, region string) ([]id.ID, error) {
	return view(r, dl, meaningstore.Maps{}.RegionAssets(sc, region))
}

func (liveCatalog) PlaceAssets(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, repository *string, key place.Key) ([]id.ID, error) {
	return view(r, dl, browseRows.PlaceAssets(sc, repository, key))
}

func (liveCatalog) Items(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, p browse.Params, assets []id.ID) (browsestore.ItemsPage, error) {
	return view(r, dl, browseRows.Items(sc, p, assets))
}

func (liveCatalog) Admitted(r *catalog.Reader, dl wait.Deadline, f compose.Filter, assets []id.ID) (map[id.ID]bool, error) {
	return view(r, dl, searchReads.Admitted(f, assets))
}

func (liveCatalog) Text(r *catalog.Reader, dl wait.Deadline, q compose.TextQuery) (compose.Fused, error) {
	return view(r, dl, searchReads.Text(q))
}

func (liveCatalog) Visual(r *catalog.Reader, dl wait.Deadline, q compose.VisualQuery) ([]compose.Ref, error) {
	return view(r, dl, searchReads.Visual(q))
}

func (liveCatalog) List(r *catalog.Reader, dl wait.Deadline, q compose.ListQuery) (browsestore.ItemsPage, error) {
	return view(r, dl, searchReads.List(q))
}
