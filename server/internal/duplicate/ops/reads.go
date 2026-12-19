// Package ops is the operations of the duplicate unit: the three reads of
// groups, the summary, and the detect, merge and dismiss commands (legacy:
// server/internal/duplicates). Every transaction body is a function of
// duplicate/store; this package decides on which lane and under which budget a
// request runs, in which order the stages of a merge go (INV-36: the
// duplicates' files go to the trash first, the catalog merge follows), and
// which refusal each failure is. The decisions themselves are
// internal/duplicate's.
package ops

import (
	"errors"

	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/duplicate"
	"lumilio.dev/server/internal/duplicate/store"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
)

// errNoReader refuses a request read that was given no reader: the wiring's
// own is never a silent substitute (DESIGN 9.3).
var errNoReader = errors.New("duplicate: request read without a reader")

var groups = store.Groups{}

// ReadCatalog is what the read operations ask of the catalog: each method takes
// the request's reader first and runs on a snapshot of it. A test gives the
// operations a fake.
type ReadCatalog interface {
	Group(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, gid id.ID) (duplicate.Detail, error)
	List(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, q store.Query) (store.Page, error)
	Summary(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, repository id.ID) (duplicate.Summary, error)
	Members(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, details []duplicate.Detail) (map[id.ID]assetstore.Asset, error)
}

// NewReadCatalog is the ReadCatalog over the request's reader (DESIGN 9.3): it
// holds nothing, and each method reads on the reader it is given.
func NewReadCatalog() ReadCatalog { return liveReads{} }

type liveReads struct{}

func (liveReads) Group(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, gid id.ID) (duplicate.Detail, error) {
	if r == nil {
		return duplicate.Detail{}, errNoReader
	}
	return catalog.View(r, dl.Within(wait.ReadSnapshot), groups.Get(sc, gid))
}

func (liveReads) List(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, q store.Query) (store.Page, error) {
	if r == nil {
		return store.Page{}, errNoReader
	}
	return catalog.View(r, dl.Within(wait.ReadSnapshot), groups.List(sc, q))
}

func (liveReads) Summary(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, repository id.ID) (duplicate.Summary, error) {
	if r == nil {
		return duplicate.Summary{}, errNoReader
	}
	return catalog.View(r, dl.Within(wait.ReadSnapshot), groups.Summary(sc, repository))
}

func (liveReads) Members(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, details []duplicate.Detail) (map[id.ID]assetstore.Asset, error) {
	if r == nil {
		return nil, errNoReader
	}
	return catalog.View(r, dl.Within(wait.ReadSnapshot), groups.Members(sc, details))
}

// ReadsConfig is what NewReads needs: the store seam, and nothing else.
type ReadsConfig struct {
	Catalog ReadCatalog
}

// Reads is the unit's read operations; it holds no writer (DESIGN 9.3).
type Reads struct{ cfg ReadsConfig }

// NewReads returns the read operations.
func NewReads(cfg ReadsConfig) *Reads { return &Reads{cfg: cfg} }

// Group is a group with the Assets its members are, as the routes render it.
type Group struct {
	Detail duplicate.Detail
	// Assets holds the active Assets of the members; a member whose Asset is
	// gone has no entry and is left out of the answer.
	Assets map[id.ID]assetstore.Asset
}

// Filter is what a list asks for. Limit and Offset are as the caller read them;
// Groups normalizes them.
type Filter struct {
	// Repository is the zero id for every Repository.
	Repository    id.ID
	Status        duplicate.State
	Limit, Offset int64
}

// Listing is one page of groups with the page that was read.
type Listing struct {
	Groups        []Group
	Total         int64
	Limit, Offset int64
}

// Groups answers GET /api/v1/duplicates/groups in the caller's scope: a page of
// groups of one status (pending when the filter names none) with the Assets of
// their members (legacy: ListGroups, MemberAssets).
func (r *Reads) Groups(rd *catalog.Reader, dl wait.Deadline, sc owner.Scope, f Filter) (Listing, error) {
	limit, offset := duplicate.NormalizePage(f.Limit, f.Offset)
	status := f.Status
	if status == "" {
		status = duplicate.Pending
	}
	page, err := r.cfg.Catalog.List(rd, dl, sc, store.Query{Repository: f.Repository, Status: status, Limit: limit, Offset: offset})
	if err != nil {
		return Listing{}, err
	}
	out := Listing{Total: page.Total, Limit: limit, Offset: offset}
	if len(page.Groups) == 0 {
		return out, nil
	}
	assets, err := r.cfg.Catalog.Members(rd, dl, sc, page.Groups)
	if err != nil {
		return Listing{}, err
	}
	for _, d := range page.Groups {
		out.Groups = append(out.Groups, Group{Detail: d, Assets: assets})
	}
	return out, nil
}

// Group answers GET /api/v1/duplicates/groups/{id}: the group with its edges; a
// group that is absent or the scope's not is duplicate.ErrNotFound.
func (r *Reads) Group(rd *catalog.Reader, dl wait.Deadline, sc owner.Scope, gid id.ID) (Group, error) {
	d, err := r.cfg.Catalog.Group(rd, dl, sc, gid)
	if err != nil {
		return Group{}, err
	}
	assets, err := r.cfg.Catalog.Members(rd, dl, sc, []duplicate.Detail{d})
	if err != nil {
		return Group{}, err
	}
	return Group{Detail: d, Assets: assets}, nil
}

// Summary answers GET /api/v1/duplicates/summary, of one Repository when
// repository is not the zero id.
func (r *Reads) Summary(rd *catalog.Reader, dl wait.Deadline, sc owner.Scope, repository id.ID) (duplicate.Summary, error) {
	return r.cfg.Catalog.Summary(rd, dl, sc, repository)
}
