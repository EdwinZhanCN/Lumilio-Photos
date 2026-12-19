package ops

import (
	"log/slog"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/search/compose"
	searchstore "lumilio.dev/server/internal/search/store"
)

// ReadCatalog is what the Read operations ask of the catalog, each on the
// request's reader.
type ReadCatalog interface {
	Stats(r *catalog.Reader, dl wait.Deadline, repository id.ID) (compose.Stats, error)
	Receipt(r *catalog.Reader, dl wait.Deadline, receipt id.ID) (searchstore.Status, error)
}

// NewReadCatalog is the ReadCatalog over the request's reader.
func NewReadCatalog() ReadCatalog { return liveReads{} }

type liveReads struct{}

func (liveReads) Stats(r *catalog.Reader, dl wait.Deadline, repository id.ID) (compose.Stats, error) {
	return view(r, dl, compose.ReadStats(repository))
}

func (liveReads) Receipt(r *catalog.Reader, dl wait.Deadline, receipt id.ID) (searchstore.Status, error) {
	return view(r, dl, reindexRows.Status(receipt))
}

// ReadsConfig is what NewReads needs: read-only sources only (DESIGN 9.3,
// amendment 468).
type ReadsConfig struct {
	Catalog ReadCatalog
	Log     *slog.Logger
}

// Reads is the read value of the search unit's Read operations: the indexing
// statistics and a rebuild receipt's state.
type Reads struct {
	cfg ReadsConfig
}

// NewReads returns the read value.
func NewReads(cfg ReadsConfig) *Reads { return &Reads{cfg: cfg} }

// Stats is GET /api/v1/assets/indexing/stats: the coverage of each task and
// the pending rebuilds, in one Repository or all (the zero id).
func (s *Reads) Stats(r *catalog.Reader, dl wait.Deadline, repository id.ID) (compose.Stats, error) {
	return s.cfg.Catalog.Stats(r, dl, repository)
}

// Receipt is GET /api/v1/assets/indexing/rebuild/{receipt_id}: the receipt's
// state; search.ErrNotFound when it is not a rebuild's.
func (s *Reads) Receipt(r *catalog.Reader, dl wait.Deadline, receipt id.ID) (searchstore.Status, error) {
	return s.cfg.Catalog.Receipt(r, dl, receipt)
}
