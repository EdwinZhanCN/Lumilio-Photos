package ops

import (
	"errors"
	"time"

	"lumilio.dev/server/internal/browse"
	browsestore "lumilio.dev/server/internal/browse/store"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	mediastore "lumilio.dev/server/internal/media/store"
	"lumilio.dev/server/internal/pipeline"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/share"
	"lumilio.dev/server/internal/share/compose"
	"lumilio.dev/server/internal/share/store"
)

// ReadCatalog is what the operations ask of the catalog on a read: one method
// for each read, each on the reader it is given and in a snapshot of it. The
// reads of a public share take the store.Grant a token read made, never a
// scope: a grant is the authority, and the Assets a read may reach are the ones
// its link names, whatever their owner (DESIGN 6.3 "Token access", U22).
type ReadCatalog interface {
	// List and Get are the owner's reads of share_links; scope is Of the caller.
	List(r *catalog.Reader, dl wait.Deadline, sc owner.Scope) ([]share.Link, error)
	Get(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, link id.ID) (share.Link, error)
	// Resolve is the token read.
	Resolve(r *catalog.Reader, dl wait.Deadline, hash []byte, now time.Time) (store.Grant, error)

	// Page is one page of the grant's snapshot, in date order.
	Page(r *catalog.Reader, dl wait.Deadline, g store.Grant, limit, offset int) (browsestore.ItemsPage, error)
	// Locate and Thumbnail read an Asset the grant's link names, in any
	// lifecycle state; share.ErrNotFound for one it does not name. Each reads
	// through access.View: a handle on a place carries the Stamped cutover
	// (DESIGN 11, amendment 530).
	Locate(r *catalog.Reader, st access.Stamper, dl wait.Deadline, g store.Grant, aid id.ID) (access.Stamped[mediastore.Located], error)
	Thumbnail(r *catalog.Reader, st access.Stamper, dl wait.Deadline, g store.Grant, aid id.ID, size pipeline.ThumbnailSize) (access.Stamped[mediastore.ThumbnailPlace], error)

	// Explicit keeps, of ids, the active Assets the scope sees, in the order of
	// their identifiers (legacy: GetAssetsByIDs, which has no ORDER BY).
	Explicit(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, ids []id.ID) ([]id.ID, error)
	// Collect is the Assets a query of a source names, newest capture first
	// (legacy: QueryAssets).
	Collect(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, p browse.Params) ([]id.ID, error)
}

// Catalog is ReadCatalog and the writes of share/store, each on the foreground
// lane under its budget (DESIGN 6.1).
type Catalog interface {
	ReadCatalog
	Create(dl wait.Deadline, sc owner.Scope, in store.NewLink) (share.Link, error)
	Patch(dl wait.Deadline, sc owner.Scope, link id.ID, in store.Settings) (share.Link, error)
	Revoke(dl wait.Deadline, sc owner.Scope, link id.ID) (share.Link, error)
	Delete(dl wait.Deadline, sc owner.Scope, link id.ID) error
	RecordView(dl wait.Deadline, g store.Grant) error
}

// errNoReader refuses a request read that was given no reader: the wiring's own
// is never a silent substitute (DESIGN 9.3).
var errNoReader = errors.New("share: request read without a reader")

var (
	links = store.Links{}
)

func read[T any](r *catalog.Reader, dl wait.Deadline, x db.Read[T]) (T, error) {
	if r == nil {
		var zero T
		return zero, errNoReader
	}
	return catalog.View(r, dl.Within(wait.ReadSnapshot), x)
}

// stamped is read through access.View, for the rows a handle is made from.
func stamped[T any](r *catalog.Reader, st access.Stamper, dl wait.Deadline, x db.Read[T]) (access.Stamped[T], error) {
	if r == nil {
		return access.Stamped[T]{}, errNoReader
	}
	return access.View(st, r, dl.Within(wait.ReadSnapshot), x)
}

// NewReadCatalog is the ReadCatalog of a read value: it holds nothing and has
// no writer (DESIGN 9.3, amendment 468).
func NewReadCatalog() ReadCatalog { return liveReads{} }

// NewCatalog is the Catalog over the generation's foreground writer.
func NewCatalog(foreground *catalog.Writer) Catalog { return liveCatalog{fg: foreground} }

type liveReads struct{}

func (liveReads) List(r *catalog.Reader, dl wait.Deadline, sc owner.Scope) ([]share.Link, error) {
	return read(r, dl, links.List(sc))
}

func (liveReads) Get(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, link id.ID) (share.Link, error) {
	return read(r, dl, links.Get(sc, link))
}

func (liveReads) Resolve(r *catalog.Reader, dl wait.Deadline, hash []byte, now time.Time) (store.Grant, error) {
	return read(r, dl, links.Resolve(hash, now))
}

// Page, Locate and Thumbnail are the reads of a token: each takes the Grant, and
// no scope is made for them (DESIGN 6.3 "Token access", U22; amendment 478).
func (liveReads) Page(r *catalog.Reader, dl wait.Deadline, g store.Grant, limit, offset int) (browsestore.ItemsPage, error) {
	return read(r, dl, browsestore.Browse{}.Shared(g, limit, offset))
}

func (liveReads) Locate(r *catalog.Reader, st access.Stamper, dl wait.Deadline, g store.Grant, aid id.ID) (access.Stamped[mediastore.Located], error) {
	return stamped(r, st, dl, compose.Public{}.Locate(g, aid))
}

func (liveReads) Thumbnail(r *catalog.Reader, st access.Stamper, dl wait.Deadline, g store.Grant, aid id.ID, size pipeline.ThumbnailSize) (access.Stamped[mediastore.ThumbnailPlace], error) {
	return stamped(r, st, dl, compose.Public{}.Thumbnail(g, aid, size))
}

func (liveReads) Explicit(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, ids []id.ID) ([]id.ID, error) {
	return read(r, dl, compose.Sources{}.Explicit(sc, ids))
}

func (liveReads) Collect(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, p browse.Params) ([]id.ID, error) {
	items, err := read(r, dl, browsestore.Browse{}.Media(sc, p))
	if err != nil {
		return nil, err
	}
	out := make([]id.ID, 0, len(items))
	for _, m := range items {
		out = append(out, m.Primary.ID)
	}
	return out, nil
}

type liveCatalog struct {
	liveReads
	fg *catalog.Writer
}

func write[T any](w *catalog.Writer, dl wait.Deadline, x db.Write[T]) (T, error) {
	return catalog.Transact(w, dl.Within(wait.WriteForeground), x)
}

func (c liveCatalog) Create(dl wait.Deadline, sc owner.Scope, in store.NewLink) (share.Link, error) {
	return write(c.fg, dl, links.Create(sc, in))
}

func (c liveCatalog) Patch(dl wait.Deadline, sc owner.Scope, link id.ID, in store.Settings) (share.Link, error) {
	return write(c.fg, dl, links.Patch(sc, link, in))
}

func (c liveCatalog) Revoke(dl wait.Deadline, sc owner.Scope, link id.ID) (share.Link, error) {
	return write(c.fg, dl, links.Revoke(sc, link))
}

func (c liveCatalog) Delete(dl wait.Deadline, sc owner.Scope, link id.ID) error {
	_, err := write(c.fg, dl, links.Delete(sc, link))
	return err
}

func (c liveCatalog) RecordView(dl wait.Deadline, g store.Grant) error {
	_, err := write(c.fg, dl, links.RecordView(g))
	return err
}
