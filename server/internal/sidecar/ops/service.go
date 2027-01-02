// Package ops is the operations of the sidecar service unit: the drain that
// publishes the portable asset sidecars (the delivery of the group
// asset_sidecar of rebuild_projection_batch, DESIGN 7.4 "Routing"), its
// deriver source, the reads and writes of the Studio edit record of GET and PUT
// /api/v1/assets/{id}/sidecar, and the list of the Assets with one. Every transaction body is a
// function of sidecar/store; every file is changed through repofs.SidecarFS.
// This package decides when, on which lane and what the disk step is.
package ops

import (
	"errors"
	"io"
	"log/slog"
	"time"

	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/cell"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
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

// Catalog is what the operations ask of the catalog: one method for each read
// and each write of the stores that a delivery or a request makes. Its
// production form (NewCatalog) puts each on its lane and under its budget; a
// test gives the operations a fake, so what is tested is the operations' own
// decisions and the transaction bodies are tested in sidecar/store.
type Catalog interface {
	// DueAssets lists the Assets a pass publishes (reader).
	DueAssets(dl wait.Deadline, now time.Time, limit int) (store.DuePage, error)
	// DueRemovals lists the removals a pass makes (reader).
	DueRemovals(dl wait.Deadline, now time.Time, limit int) (store.DueRemovals, error)
	// Targets lists the file entries of an Asset with the drain's records (reader).
	Targets(dl wait.Deadline, asset id.ID) ([]store.Target, error)
	// Repository reads a Repository row (reader) through access.View: a handle
	// made from it carries the Stamped cutover (DESIGN 11, amendment 530).
	Repository(st access.Stamper, dl wait.Deadline, repository id.ID) (access.Stamped[storagestore.Found], error)
	// Holders reads which entries hold a path (reader).
	Holders(dl wait.Deadline, repository id.ID, parentKey, pathKey string, except id.ID) (store.Holders, error)
	// Acknowledge records a pass (background writer).
	Acknowledge(dl wait.Deadline, p compose.Pass) (compose.Acknowledged, error)
	// OwnerOf reads the owner of an active Asset, the request path's one
	// unscoped read, on the request's reader (DESIGN 9.3);
	// assetstore.ErrNotFound when there is none.
	OwnerOf(r *catalog.Reader, dl wait.Deadline, asset id.ID) (owner.UserID, error)
	// Locate reads an active Asset the scope sees for a Studio record
	// (the request's reader) through access.View, as Repository does;
	// compose.ErrNoAsset when it does not.
	Locate(r *catalog.Reader, st access.Stamper, dl wait.Deadline, sc owner.Scope, asset id.ID) (access.Stamped[compose.Located], error)
	// BeginStudio takes the processing activity of a Repository for a PUT
	// (foreground writer); a Repository that is not active and idle is busy.
	BeginStudio(dl wait.Deadline, repository id.ID, holder string) error
	// EndStudio releases it (foreground writer).
	EndStudio(dl wait.Deadline, repository id.ID, holder string) error
	// SaveStudioEdit lists the record a PUT wrote, or takes it from the list
	// (foreground writer).
	SaveStudioEdit(dl wait.Deadline, e sidecar.StudioEdit, edited bool) error
	// MirrorStudioEdits makes the list of a Repository say what its records do
	// (background writer).
	MirrorStudioEdits(dl wait.Deadline, repository id.ID, asked time.Time, found []sidecar.StudioEdit) error
	// EditedAssets reads a page of the list (the request's reader).
	EditedAssets(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, q store.EditedQuery) (store.EditedPage, error)
}

// NewCatalog is the Catalog over the generation's catalog: reads on the
// reader, a request's write on the foreground writer, the drain's
// acknowledgement on the background writer (DESIGN 6.1, amendment 413).
func NewCatalog(reader *catalog.Reader, foreground, background *catalog.Writer) Catalog {
	return liveCatalog{reader: reader, fg: foreground, bg: background}
}

type liveCatalog struct {
	reader *catalog.Reader
	fg, bg *catalog.Writer
}

// errNoReader refuses a request read that was given no reader: the wiring's
// own is never a silent substitute (DESIGN 9.3).
var errNoReader = errors.New("sidecar: request read without a reader")

var (
	outbox       = store.Outbox{}
	removals     = store.Removals{}
	entries      = store.Entries{}
	drainStore   = compose.Drain{}
	studio       = compose.Studio{}
	studioEdits  = store.Studio{}
	assetsOf     = assetstore.Assets{}
	repositories = storagestore.Repositories{}
)

func (c liveCatalog) DueAssets(dl wait.Deadline, now time.Time, limit int) (store.DuePage, error) {
	return catalog.View(c.reader, dl.Within(wait.ReadSnapshot), outbox.Due(now, limit))
}

func (c liveCatalog) DueRemovals(dl wait.Deadline, now time.Time, limit int) (store.DueRemovals, error) {
	return catalog.View(c.reader, dl.Within(wait.ReadSnapshot), removals.Due(now, limit))
}

func (c liveCatalog) Targets(dl wait.Deadline, asset id.ID) ([]store.Target, error) {
	return catalog.View(c.reader, dl.Within(wait.ReadSnapshot), entries.ForAsset(asset))
}

func (c liveCatalog) Repository(st access.Stamper, dl wait.Deadline, repository id.ID) (access.Stamped[storagestore.Found], error) {
	return access.View(st, c.reader, dl.Within(wait.ReadSnapshot), repositories.ByID(repository))
}

func (c liveCatalog) Holders(dl wait.Deadline, repository id.ID, parentKey, pathKey string, except id.ID) (store.Holders, error) {
	return catalog.View(c.reader, dl.Within(wait.ReadSnapshot), removals.Holders(repository, parentKey, pathKey, except))
}

func (c liveCatalog) Acknowledge(dl wait.Deadline, p compose.Pass) (compose.Acknowledged, error) {
	return catalog.Transact(c.bg, dl.Within(wait.WriteBackground), drainStore.Acknowledge(p))
}

func (c liveCatalog) OwnerOf(r *catalog.Reader, dl wait.Deadline, asset id.ID) (owner.UserID, error) {
	if r == nil {
		return 0, errNoReader
	}
	return catalog.View(r, dl.Within(wait.ReadSnapshot), assetsOf.OwnerOf(asset, false))
}

func (c liveCatalog) Locate(r *catalog.Reader, st access.Stamper, dl wait.Deadline, sc owner.Scope, asset id.ID) (access.Stamped[compose.Located], error) {
	if r == nil {
		return access.Stamped[compose.Located]{}, errNoReader
	}
	return access.View(st, r, dl.Within(wait.ReadSnapshot), studio.Locate(sc, asset))
}

func (c liveCatalog) BeginStudio(dl wait.Deadline, repository id.ID, holder string) error {
	_, err := catalog.Transact(c.fg, dl.Within(wait.WriteForeground), repositories.BeginActivity(repository, storage.ActivityProcessing, holder))
	return err
}

func (c liveCatalog) EndStudio(dl wait.Deadline, repository id.ID, holder string) error {
	_, err := catalog.Transact(c.fg, dl.Within(wait.WriteForeground), repositories.FinishActivity(repository, storage.ActivityProcessing, holder))
	return err
}

func (c liveCatalog) SaveStudioEdit(dl wait.Deadline, e sidecar.StudioEdit, edited bool) error {
	_, err := catalog.Transact(c.fg, dl.Within(wait.WriteForeground), studioEdits.Save(e, edited))
	return err
}

func (c liveCatalog) MirrorStudioEdits(dl wait.Deadline, repository id.ID, asked time.Time, found []sidecar.StudioEdit) error {
	_, err := catalog.Transact(c.bg, dl.Within(wait.WriteBackground), studioEdits.Mirror(repository, asked, found))
	return err
}

func (c liveCatalog) EditedAssets(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, q store.EditedQuery) (store.EditedPage, error) {
	if r == nil {
		return store.EditedPage{}, errNoReader
	}
	return catalog.View(r, dl.Within(wait.ReadSnapshot), studioEdits.List(sc, q))
}

// Config is what New needs.
type Config struct {
	Catalog Catalog
	// Reader is the generation's own reader, used by the PUT's locate only: a
	// Write route has no request reader.
	Reader *catalog.Reader
	Clock  clock.Clock
	IDs    id.Source
	// Sidecars writes and removes the portable sidecars and writes the Studio
	// record (repofs.SidecarFS); Reads opens a Repository's original
	// (repofs.Reads); Stamper stamps the reads of the rows a handle is made
	// from with the cutover sequence it carries (access.View, DESIGN 11,
	// amendment 530).
	Sidecars Sidecars
	Reads    Originals
	// Scan lists the Studio records of a Repository and Records reads them
	// (repofs.ScanFS, repofs.Reads), to mirror them into the catalog.
	Scan    Directory
	Records StudioReads
	Stamper access.Stamper
	// Activities registers the holder of a Repository activity for as long as
	// a function runs (access.Coordinator.WithActivity, DESIGN 6.6).
	Activities Activities
	Log        *slog.Logger
}

// Activities is the generation's registry of activity holders.
type Activities interface {
	WithActivity(holder string, fn func() error) error
}

// Sidecars is what the operations use of repofs.SidecarFS: the one capability
// that writes a sidecar or a Studio record. A test wraps it to refuse a handle.
type Sidecars interface {
	WriteSidecar(repo repofs.Repo, entry repofs.Path, rec repofs.SidecarRecord) (repofs.SidecarSkip, error)
	DeleteSidecar(repo repofs.Repo, entry repofs.Path) (repofs.SidecarSkip, error)
	WriteStudio(repo repofs.Repo, asset id.ID, data []byte) error
}

// StudioReads is what a request reads a Studio record with: the request's
// repofs.Reads (DESIGN 9.3).
type StudioReads interface {
	ReadAll(repo repofs.Repo, p repofs.Path, limit int64) ([]byte, error)
}

// Directory is what the operations use of repofs.ScanFS: the listing of a
// Repository's directory.
type Directory interface {
	ReadDir(repo repofs.Repo, dir repofs.Path) ([]repofs.Entry, error)
}

// Originals is what the operations use of repofs.Reads: the open of an Asset's
// original, to find the Repository that keeps its Studio record, and the open
// of a Repository's handle alone, which the drain's removals make first.
type Originals interface {
	WithStream(repo repofs.Repo, p repofs.Path, fn func(f io.ReadSeeker, size, mtimeNs int64) error) error
	WithHandle(repo repofs.Repo, fn func(h repofs.Handle) error) error
}

var (
	_ Sidecars    = repofs.SidecarFS{}
	_ Originals   = repofs.Reads{}
	_ StudioReads = repofs.Reads{}
	_ Directory   = repofs.ScanFS{}
)

// Service is the sidecar unit's operations.
type Service struct {
	cfg Config
	log *slog.Logger
	// running is true while a pass runs: passes never overlap, and a pass
	// handles one Asset at a time, so a removal's pruning of emptied mirror
	// directories never races a write (legacy: Drainer.running).
	running *cell.Cell[bool]
}

// New returns the service.
func New(cfg Config) *Service {
	log := cfg.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Service{cfg: cfg, log: log, running: cell.New(false)}
}

// Registrations is the one route the unit serves: the group asset_sidecar, with
// the budget of a projection (DESIGN 7.4).
func (s *Service) Registrations() []work.Registration {
	return []work.Registration{
		{Kind: compose.Kind, Group: compose.Group, Budget: wait.DeliveryProjection, Handler: s.Drain},
	}
}

// Sources is the deriver's read: one delivery while an Asset or a removal is
// due, with the earliest instant at which a deferred one becomes due (DESIGN 7.3).
func (s *Service) Sources() []work.Source {
	return []work.Source{{Name: "asset-sidecar", Read: compose.Drain{}.Plan}}
}

// Now is the clock's instant, for the edge's `updated_at`.
func (s *Service) Now() time.Time { return s.cfg.Clock.Now().UTC() }
