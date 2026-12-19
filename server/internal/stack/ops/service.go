// Package ops is the operations of the stack unit: the five routes of
// presentation stacks and logical media items. Every transaction body is a
// function of stack/store; this package decides who may ask (the old
// authorizedAsset of the stack routes), which scope a request runs in, on which
// lane and under which budget, and which refusal each failure is. The
// pipeline's stack stage calls store.Stacks.Detect from its own composition
// (pipeline/compose), not from here.
package ops

import (
	"errors"

	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/stack"
	"lumilio.dev/server/internal/stack/store"
)

// Catalog is what the operations ask of the catalog: one method for each read
// and each write of stack/store (and the one unscoped read of an Asset's
// owner) that a request makes. Its production form (NewCatalog) puts each on
// its lane and under its budget; a test gives the operations a fake, so what
// is tested is the operations' own decisions and the transaction bodies are
// tested in stack/store.
type Catalog interface {
	// OwnerOf reads the owner of an Asset, active only or in any lifecycle
	// state, on the given reader (the request path's one unscoped read,
	// DESIGN 9.3); assetstore.ErrNotFound when there is none.
	OwnerOf(r *catalog.Reader, dl wait.Deadline, aid id.ID, anyState bool) (owner.UserID, error)
	// Stack reads the stack of an Asset (reader).
	Stack(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, aid id.ID) (store.Info, error)
	// MediaItem reads the media item of an Asset (reader).
	MediaItem(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, aid id.ID) (store.MediaItemInfo, error)
	// CreateManual makes a manual stack (foreground writer).
	CreateManual(dl wait.Deadline, sc owner.Scope, assets []id.ID) (store.Info, error)
	// RemoveMember takes an Asset's media item out of its stack (foreground writer).
	RemoveMember(dl wait.Deadline, sc owner.Scope, aid id.ID) (bool, error)
	// Detect runs the stack projection of a Repository (foreground writer).
	Detect(dl wait.Deadline, sc owner.Scope, repository id.ID) (store.Detected, error)
}

// NewCatalog is the Catalog over the generation's catalog: reads on the
// reader, a request's write on the foreground writer (DESIGN 6.1).
func NewCatalog(reader *catalog.Reader, foreground *catalog.Writer) Catalog {
	return liveCatalog{reader: reader, fg: foreground}
}

type liveCatalog struct {
	reader *catalog.Reader
	fg     *catalog.Writer
}

// errNoReader refuses a request read that was given no reader: the wiring's
// own is never a silent substitute (DESIGN 9.3).
var errNoReader = errors.New("stack: request read without a reader")

var (
	stacks = store.Stacks{}
	assets = assetstore.Assets{}
)

func (c liveCatalog) OwnerOf(r *catalog.Reader, dl wait.Deadline, aid id.ID, anyState bool) (owner.UserID, error) {
	if r == nil {
		return 0, errNoReader
	}
	return catalog.View(r, dl.Within(wait.ReadSnapshot), assets.OwnerOf(aid, anyState))
}

func (c liveCatalog) Stack(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, aid id.ID) (store.Info, error) {
	if r == nil {
		return store.Info{}, errNoReader
	}
	return catalog.View(r, dl.Within(wait.ReadSnapshot), stacks.ByAsset(sc, aid))
}

func (c liveCatalog) MediaItem(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, aid id.ID) (store.MediaItemInfo, error) {
	if r == nil {
		return store.MediaItemInfo{}, errNoReader
	}
	return catalog.View(r, dl.Within(wait.ReadSnapshot), stacks.MediaItem(sc, aid))
}

func (c liveCatalog) CreateManual(dl wait.Deadline, sc owner.Scope, assets []id.ID) (store.Info, error) {
	return catalog.Transact(c.fg, dl.Within(wait.WriteForeground), stacks.CreateManual(sc, assets))
}

func (c liveCatalog) RemoveMember(dl wait.Deadline, sc owner.Scope, aid id.ID) (bool, error) {
	return catalog.Transact(c.fg, dl.Within(wait.WriteForeground), stacks.RemoveMember(sc, aid))
}

func (c liveCatalog) Detect(dl wait.Deadline, sc owner.Scope, repository id.ID) (store.Detected, error) {
	return catalog.Transact(c.fg, dl.Within(wait.WriteForeground), stacks.Detect(sc, repository))
}

// Config is what New needs.
type Config struct {
	Catalog Catalog
	// Reader is the generation's own reader, used by the write routes' owner
	// lookup: a Write route carries no request reader.
	Reader *catalog.Reader
}

// Service is the stack unit's operations.
type Service struct{ cfg Config }

// New returns the service.
func New(cfg Config) *Service { return &Service{cfg: cfg} }

// authorize is the old authorizedAsset (legacy: api/stacks/stacks.go:226-249):
// the Asset's owner is read without a scope (about/not-found when there is
// none), asset.Authorize decides the caller (auth/authentication-required for
// nobody, auth/permission-denied for another user) and gives the Asset's own
// scope. anyState reads an Asset in any lifecycle state (the two reads); a
// change needs an active one.
func (s *Service) authorize(r *catalog.Reader, dl wait.Deadline, who asset.Caller, aid id.ID, anyState bool) (owner.Scope, error) {
	user, err := s.cfg.Catalog.OwnerOf(r, dl, aid, anyState)
	if errors.Is(err, assetstore.ErrNotFound) {
		return owner.Scope{}, problem.Refuse(problem.AboutNotFound, err)
	}
	if err != nil {
		return owner.Scope{}, err
	}
	return asset.Authorize(user, who)
}

// Stack answers GET /api/v1/assets/{id}/stack on the request's reader. An
// Asset in no stack, and any other failure of the stack read, is
// about/not-found, as the old service turned every stack lookup error into
// ErrStackNotFound (legacy: stacks/service.go:820-823, :1037-1040). DESIGN
// names busy answers for the writer (U2), not for a read.
func (s *Service) Stack(r *catalog.Reader, dl wait.Deadline, who asset.Caller, aid id.ID) (store.Info, error) {
	sc, err := s.authorize(r, dl, who, aid, true)
	if err != nil {
		return store.Info{}, err
	}
	info, err := s.cfg.Catalog.Stack(r, dl, sc, aid)
	if err != nil {
		return store.Info{}, problem.Refuse(problem.AboutNotFound, err)
	}
	return info, nil
}

// MediaItem answers GET /api/v1/assets/{id}/media-item on the request's
// reader. Any failure of the read itself is about/not-found, as the old
// route answered.
func (s *Service) MediaItem(r *catalog.Reader, dl wait.Deadline, who asset.Caller, aid id.ID) (store.MediaItemInfo, error) {
	sc, err := s.authorize(r, dl, who, aid, true)
	if err != nil {
		return store.MediaItemInfo{}, err
	}
	item, err := s.cfg.Catalog.MediaItem(r, dl, sc, aid)
	if err != nil {
		return store.MediaItemInfo{}, problem.Refuse(problem.AboutNotFound, err)
	}
	return item, nil
}

// Create answers POST /api/v1/assets/stacks: every Asset must be the caller's
// (an administrator may stack any), in the order asked, before anything is
// written. The scope of the write is the caller's: an administrator's is
// everyone's, which is what lets stacking two owners' Assets reach the
// answer of the old server (stack/owners-differ, 500, B7): its normalize
// dissolves the stack, the write commits, and the answer is the refusal. An
// Asset already in a stack is about/conflict. Fewer than two distinct media
// items, and an Asset with no media item, are internal errors, as the old
// server's.
// TODO(port): no registry row names these two client errors answered 500
// (an administrator's stack of two owners has one, B7); they stay plain errors
// until the designer adds rows. MatchLivePhotoStack and DeleteStack of the old
// service have no caller there and are not built (E53).
func (s *Service) Create(dl wait.Deadline, who asset.Caller, assets []id.ID) (store.Info, error) {
	for _, a := range assets {
		if _, err := s.authorize(s.cfg.Reader, dl, who, a, false); err != nil {
			return store.Info{}, err
		}
	}
	sc := owner.Of(who.User)
	if who.Admin {
		// Documented administrator power (INV-08), as the old nil owner.
		sc = owner.Everyone()
	}
	info, err := s.cfg.Catalog.CreateManual(dl, sc, assets)
	switch {
	case errors.Is(err, stack.ErrAlreadyStacked):
		return store.Info{}, problem.Refuse(problem.AboutConflict, err)
	case err == nil && !info.Kind.Valid():
		// The normalize after the create dissolved the stack: committed,
		// as the old transaction was, and then the old answer, which failed
		// to read the stack (service.go:813-816, B7).
		return store.Info{}, problem.Refuse(problem.StackOwnersDiffer, stack.ErrScopeDiffers)
	}
	return info, err
}

// Remove answers DELETE /api/v1/assets/{id}/stack: the Asset's media item
// leaves its stack. An Asset in no stack is a success that writes nothing.
func (s *Service) Remove(dl wait.Deadline, who asset.Caller, aid id.ID) error {
	sc, err := s.authorize(s.cfg.Reader, dl, who, aid, false)
	if err != nil {
		return err
	}
	_, err = s.cfg.Catalog.RemoveMember(dl, sc, aid)
	return err
}

// Detect answers POST /api/v1/repositories/{id}/stacks/detect, an
// administrator's: the stack projection of the Repository over every owner's
// photos, answering how many burst stacks it created.
func (s *Service) Detect(dl wait.Deadline, repository id.ID) (int, error) {
	d, err := s.cfg.Catalog.Detect(dl, owner.Everyone(), repository)
	return d.Created, err
}
