// Package ops is the operations of the album unit: the routes of albums and
// their members, the album side of an Asset, and the administrator's user list
// that counts albums (amendment 456). Every transaction body is a function of
// album/store; this package decides who may ask (the old ownedAlbum, ownerAccess
// and sameOwner), in which scope a request runs, on which lane and under which
// budget, which refusal each failure is, and the best-effort queueing of BioCLIP
// that follows a command (legacy: server/internal/assets/albums/albums.go,
// server/internal/api/assets/albums.go, assets.go).
package ops

import (
	"errors"
	"fmt"
	"log/slog"

	"lumilio.dev/server/internal/album"
	"lumilio.dev/server/internal/album/store"
	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/lumen"
	"lumilio.dev/server/internal/settings"
)

// Catalog is what the operations ask of the catalog: one method for each read
// and each write of album/store that a request makes. Its production form
// (NewCatalog) puts each on its lane and under its budget; a test gives the
// operations a fake, so what is tested is the operations' own decisions and the
// transaction bodies are tested in album/store.
type Catalog interface {
	// AlbumOwner reads the owner of an album, unscoped (the request path's one
	// such read of albums); album.ErrNotFound when there is none.
	AlbumOwner(r *catalog.Reader, dl wait.Deadline, aid album.ID) (owner.UserID, error)
	// AssetOwner reads the owner of an active Asset (anyState false) or of an
	// Asset in any lifecycle state; assetstore.ErrNotFound when there is none.
	AssetOwner(r *catalog.Reader, dl wait.Deadline, a id.ID, anyState bool) (owner.UserID, error)
	Get(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, aid album.ID) (album.Album, error)
	Summary(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, aid album.ID, repository id.ID) (album.Summary, error)
	List(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, repository id.ID, limit, offset int64) (store.Page, error)
	Members(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, aid album.ID, repository id.ID) ([]store.Member, error)
	OfAsset(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, a id.ID) ([]album.Membership, error)
	BioCandidates(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, aid album.ID) ([]store.Candidate, error)
	EnrichCandidate(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, a id.ID) (store.Candidate, error)
	ListUsers(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, limit, offset int) (store.UserListing, error)

	Create(dl wait.Deadline, sc owner.Scope, n album.NewAlbum) (album.Summary, error)
	Update(dl wait.Deadline, sc owner.Scope, cur album.Album, ch album.Changes) (store.Updated, error)
	Delete(dl wait.Deadline, sc owner.Scope, cur album.Album) error
	Add(dl wait.Deadline, sc owner.Scope, aid album.ID, a id.ID, position int64) error
	Remove(dl wait.Deadline, sc owner.Scope, cur album.Album, a id.ID) error
	Move(dl wait.Deadline, sc owner.Scope, aid album.ID, a id.ID, position int64) error
	RequestEnrich(dl wait.Deadline, sc owner.Scope, batch []store.Candidate) (int, error)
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
var errNoReader = errors.New("album: request read without a reader")

var albums = store.Albums{}

func read[T any](r *catalog.Reader, dl wait.Deadline, x db.Read[T]) (T, error) {
	if r == nil {
		var zero T
		return zero, errNoReader
	}
	return catalog.View(r, dl.Within(wait.ReadSnapshot), x)
}

func write[T any](w *catalog.Writer, dl wait.Deadline, x db.Write[T]) (T, error) {
	return catalog.Transact(w, dl.Within(wait.WriteForeground), x)
}

func (c liveCatalog) AlbumOwner(r *catalog.Reader, dl wait.Deadline, aid album.ID) (owner.UserID, error) {
	return read(r, dl, albums.OwnerOf(aid))
}

func (c liveCatalog) AssetOwner(r *catalog.Reader, dl wait.Deadline, a id.ID, anyState bool) (owner.UserID, error) {
	return read(r, dl, assetstore.Assets{}.OwnerOf(a, anyState))
}

func (c liveCatalog) Get(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, aid album.ID) (album.Album, error) {
	return read(r, dl, albums.Get(sc, aid))
}

func (c liveCatalog) Summary(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, aid album.ID, repository id.ID) (album.Summary, error) {
	return read(r, dl, albums.Summary(sc, aid, repository))
}

func (c liveCatalog) List(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, repository id.ID, limit, offset int64) (store.Page, error) {
	return read(r, dl, albums.List(sc, repository, limit, offset))
}

func (c liveCatalog) Members(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, aid album.ID, repository id.ID) ([]store.Member, error) {
	return read(r, dl, albums.Members(sc, aid, repository))
}

func (c liveCatalog) OfAsset(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, a id.ID) ([]album.Membership, error) {
	return read(r, dl, albums.OfAsset(sc, a))
}

func (c liveCatalog) BioCandidates(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, aid album.ID) ([]store.Candidate, error) {
	return read(r, dl, albums.BioCandidates(sc, aid))
}

func (c liveCatalog) EnrichCandidate(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, a id.ID) (store.Candidate, error) {
	return read(r, dl, albums.EnrichCandidate(sc, a))
}

func (c liveCatalog) ListUsers(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, limit, offset int) (store.UserListing, error) {
	return read(r, dl, store.ListUsers(sc, limit, offset))
}

func (c liveCatalog) Create(dl wait.Deadline, sc owner.Scope, n album.NewAlbum) (album.Summary, error) {
	return write(c.fg, dl, albums.Create(sc, n))
}

func (c liveCatalog) Update(dl wait.Deadline, sc owner.Scope, cur album.Album, ch album.Changes) (store.Updated, error) {
	return write(c.fg, dl, albums.Update(sc, cur, ch))
}

func (c liveCatalog) Delete(dl wait.Deadline, sc owner.Scope, cur album.Album) error {
	_, err := write(c.fg, dl, albums.Delete(sc, cur))
	return err
}

func (c liveCatalog) Add(dl wait.Deadline, sc owner.Scope, aid album.ID, a id.ID, position int64) error {
	_, err := write(c.fg, dl, albums.Add(sc, aid, a, position))
	return err
}

func (c liveCatalog) Remove(dl wait.Deadline, sc owner.Scope, cur album.Album, a id.ID) error {
	_, err := write(c.fg, dl, albums.Remove(sc, cur, a))
	return err
}

func (c liveCatalog) Move(dl wait.Deadline, sc owner.Scope, aid album.ID, a id.ID, position int64) error {
	_, err := write(c.fg, dl, albums.Move(sc, aid, a, position))
	return err
}

func (c liveCatalog) RequestEnrich(dl wait.Deadline, sc owner.Scope, batch []store.Candidate) (int, error) {
	return write(c.fg, dl, albums.RequestEnrich(sc, batch))
}

// ML is what the operations ask of the settings: the ML switches. The settings
// service is it.
type ML interface {
	ML(r *catalog.Reader, dl wait.Deadline) (settings.ML, error)
}

// Inference is what the operations ask of the inference client: whether a node
// offers a task. The operations never run inference (a Read route holds no
// client, DESIGN 9.3).
type Inference interface {
	Available(task string) bool
}

// Config is what New needs.
type Config struct {
	Catalog Catalog
	// Reader is the generation's own reader, used by the write routes' reads: a
	// Write route carries no request reader.
	Reader    *catalog.Reader
	ML        ML
	Inference Inference
	Log       *slog.Logger
}

// Service is the album unit's operations.
type Service struct {
	cfg Config
	log *slog.Logger
}

// New returns the service.
func New(cfg Config) *Service {
	log := cfg.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Service{cfg: cfg, log: log}
}

// Edit is the body of an update as the route read it: a nil field keeps its
// value, and a cover is the raw text.
type Edit struct {
	Name        *string
	Description *string
	Type        *string
	Cover       *string
}

// NewAlbum is the body of a create as the route read it.
type NewAlbum struct {
	Name        string
	Description *string
	Type        *string
	Cover       *string
}

func bad(err error) error { return problem.Refuse(problem.AboutBadRequest, err) }

func notFound(err error) error { return problem.Refuse(problem.AboutNotFound, err) }

// refuse maps a refusal of the store or the model to its Problem; any other
// error is returned as it is (the router answers it about/internal-server-error).
func refuse(err error) error {
	switch {
	case errors.Is(err, album.ErrInvalid):
		// BUG(port): the old server answered an empty album type and a cover that
		// names no Asset with a plain 500 (B7, scenario albums-validation-refusals).
		return problem.Refuse(problem.AlbumInvalid, err)
	case errors.Is(err, album.ErrNotFound):
		return notFound(err)
	case errors.Is(err, album.ErrNotBio):
		return bad(err)
	case errors.Is(err, album.ErrBioCLIPUnavailable):
		return problem.Refuse(problem.AboutServiceUnavailable, err)
	case errors.Is(err, album.ErrCrossUser):
		return problem.Refuse(problem.AboutForbidden, err)
	}
	return err
}

// authorize is the old ownedAlbum (legacy: api/assets/albums.go:446-458): the
// album's owner is read without a scope (about/not-found when there is none),
// asset.Authorize decides the caller (auth/authentication-required for nobody,
// auth/permission-denied for another user, an administrator may) and gives the
// album's own scope, and the album is read in it. A read that races a delete
// finds nothing and is 404.
func (s *Service) authorize(r *catalog.Reader, dl wait.Deadline, who asset.Caller, aid album.ID) (owner.Scope, album.Album, error) {
	user, err := s.cfg.Catalog.AlbumOwner(r, dl, aid)
	if err != nil {
		return owner.Scope{}, album.Album{}, refuse(err)
	}
	sc, err := asset.Authorize(user, who)
	if err != nil {
		return owner.Scope{}, album.Album{}, err
	}
	a, err := s.cfg.Catalog.Get(r, dl, sc, aid)
	if err != nil {
		return owner.Scope{}, album.Album{}, refuse(err)
	}
	return sc, a, nil
}

// callerScope is the scope of the caller's own albums (legacy: signedInUser):
// one user's, an administrator's too.
func callerScope(who asset.Caller) (owner.Scope, error) {
	if !who.Signed {
		return owner.Scope{}, problem.Refuse(problem.AuthAuthenticationRequired, errors.New("user ID not found in token"))
	}
	return owner.Of(who.User), nil
}

// checkCover is the old coverAsset for a request that may carry none: no
// cover, or an empty one on create, is no cover.
func checkCover(raw *string) error {
	if raw == nil || *raw == "" {
		return nil
	}
	if _, err := album.ParseCover(*raw); err != nil {
		return bad(err)
	}
	return nil
}

// Create answers POST /api/v1/albums: the type and the cover are checked before
// anything is read (400), the album is made for the caller, an administrator
// too, and a type the catalog refuses (the empty one) or a cover that names no
// Asset is album/invalid (500, B7).
func (s *Service) Create(dl wait.Deadline, who asset.Caller, n NewAlbum) (album.Summary, error) {
	sc, err := callerScope(who)
	if err != nil {
		return album.Summary{}, err
	}
	if err := album.CheckType(n.Type); err != nil {
		return album.Summary{}, bad(err)
	}
	if err := checkCover(n.Cover); err != nil {
		return album.Summary{}, err
	}
	row := album.NewAlbum{Name: n.Name, Description: n.Description, Type: n.Type}
	if n.Cover != nil && *n.Cover != "" {
		row.Cover, _ = album.ParseCover(*n.Cover)
	}
	out, err := s.cfg.Catalog.Create(dl, sc, row)
	if err != nil {
		return album.Summary{}, refuse(err)
	}
	return out, nil
}

// List answers GET /api/v1/albums: the caller's own albums, an administrator's
// too (legacy: signedInUser). limit and offset are the page asked, already
// clamped (album.ClampPage).
func (s *Service) List(r *catalog.Reader, dl wait.Deadline, who asset.Caller, repository id.ID, limit, offset int64) (store.Page, error) {
	sc, err := callerScope(who)
	if err != nil {
		return store.Page{}, err
	}
	return s.cfg.Catalog.List(r, dl, sc, repository, limit, offset)
}

// Get answers GET /api/v1/albums/{id}: the album must be the caller's, or any
// for an administrator, and repositoryID, when it is not blank, a UUID (400); a failure of the summary read is about/not-found, as the
// old handler answered every one (legacy: albums.go:222-224).
func (s *Service) Get(r *catalog.Reader, dl wait.Deadline, who asset.Caller, aid album.ID, repositoryID string) (album.Summary, error) {
	sc, _, err := s.authorize(r, dl, who, aid)
	if err != nil {
		return album.Summary{}, err
	}
	// The old route parsed the Repository after it had read the album.
	repository, err := album.ParseRepository(repositoryID)
	if err != nil {
		return album.Summary{}, bad(err)
	}
	out, err := s.cfg.Catalog.Summary(r, dl, sc, aid, repository)
	if err != nil {
		return album.Summary{}, notFound(err)
	}
	return out, nil
}

// Update answers PUT /api/v1/albums/{id}, in the old order: the type, then the
// cover when it is not empty (400), the album (404, 403), then the cover again,
// where an empty one is refused (400: update cannot clear a cover), then the
// change. An album that becomes a bio album queues its photos without
// predictions for BioCLIP when it is available; a failure of that is logged.
func (s *Service) Update(dl wait.Deadline, who asset.Caller, aid album.ID, e Edit) (album.Summary, error) {
	if err := album.CheckType(e.Type); err != nil {
		return album.Summary{}, bad(err)
	}
	if err := checkCover(e.Cover); err != nil {
		return album.Summary{}, err
	}
	sc, cur, err := s.authorize(s.cfg.Reader, dl, who, aid)
	if err != nil {
		return album.Summary{}, err
	}
	ch := album.Changes{Name: e.Name, Description: e.Description, Type: e.Type}
	if e.Cover != nil {
		if ch.Cover, err = album.ParseCover(*e.Cover); err != nil {
			return album.Summary{}, bad(err)
		}
	}
	up, err := s.cfg.Catalog.Update(dl, sc, cur, ch)
	if err != nil {
		return album.Summary{}, refuse(err)
	}
	if up.Promoted {
		s.enqueueMissing(dl, sc, up.Summary.Album)
	}
	return up.Summary, nil
}

// Delete answers DELETE /api/v1/albums/{id}.
func (s *Service) Delete(dl wait.Deadline, who asset.Caller, aid album.ID) error {
	sc, cur, err := s.authorize(s.cfg.Reader, dl, who, aid)
	if err != nil {
		return err
	}
	return refuse(s.cfg.Catalog.Delete(dl, sc, cur))
}

// Assets answers GET /api/v1/albums/{id}/assets: the active Assets of an album
// the caller may read, narrowed to one Repository when it is not zero.
func (s *Service) Assets(r *catalog.Reader, dl wait.Deadline, who asset.Caller, aid album.ID, repository id.ID) ([]store.Member, error) {
	sc, _, err := s.authorize(r, dl, who, aid)
	if err != nil {
		return nil, err
	}
	ms, err := s.cfg.Catalog.Members(r, dl, sc, aid, repository)
	return ms, refuse(err)
}

// add is the end of both ways to add an Asset: the same-owner check, the
// membership, and the best-effort BioCLIP request of a photo joining a bio
// album.
func (s *Service) add(dl wait.Deadline, who asset.Caller, sc owner.Scope, cur album.Album, assetOwner owner.UserID, a id.ID, position int64) error {
	if err := album.DecideAdd(album.AddFacts{Admin: who.Admin, AssetOwner: assetOwner, AlbumOwner: cur.Owner}); err != nil {
		return refuse(err)
	}
	if err := s.cfg.Catalog.Add(dl, sc, cur.ID, a, position); err != nil {
		return refuse(err)
	}
	s.enqueueAdded(dl, who, sc, cur, assetOwner, a)
	return nil
}

// activeAsset is the old activeAsset: an Asset that is not there or not active is
// about/not-found, and one the caller may not use is auth/permission-denied.
func (s *Service) activeAsset(r *catalog.Reader, dl wait.Deadline, who asset.Caller, a id.ID) (owner.UserID, error) {
	user, err := s.cfg.Catalog.AssetOwner(r, dl, a, false)
	if errors.Is(err, assetstore.ErrNotFound) {
		return 0, notFound(err)
	}
	if err != nil {
		return 0, err
	}
	if _, err := asset.Authorize(user, who); err != nil {
		return 0, err
	}
	return user, nil
}

// AddAsset answers POST /api/v1/albums/{id}/assets/{assetId}, in the old order:
// the album (404, 403), the Asset (404, 403), the same-owner check (403), then
// the membership at position (none is 0).
func (s *Service) AddAsset(dl wait.Deadline, who asset.Caller, aid album.ID, a id.ID, position *int64) error {
	sc, cur, err := s.authorize(s.cfg.Reader, dl, who, aid)
	if err != nil {
		return err
	}
	assetOwner, err := s.activeAsset(s.cfg.Reader, dl, who, a)
	if err != nil {
		return err
	}
	var at int64
	if position != nil {
		at = *position
	}
	return s.add(dl, who, sc, cur, assetOwner, a, at)
}

// AddToAlbum answers POST /api/v1/assets/{id}/albums/{albumId}, in the order of
// that route: the Asset (404, 403), the album (404, 403), the same-owner check
// (403), then the membership at position 0.
func (s *Service) AddToAlbum(dl wait.Deadline, who asset.Caller, a id.ID, aid album.ID) error {
	assetOwner, err := s.activeAsset(s.cfg.Reader, dl, who, a)
	if err != nil {
		return err
	}
	sc, cur, err := s.authorize(s.cfg.Reader, dl, who, aid)
	if err != nil {
		return err
	}
	return s.add(dl, who, sc, cur, assetOwner, a, 0)
}

// RemoveAsset answers DELETE /api/v1/albums/{id}/assets/{assetId}: an Asset
// that is not a member, or does not exist, is no error.
func (s *Service) RemoveAsset(dl wait.Deadline, who asset.Caller, aid album.ID, a id.ID) error {
	sc, cur, err := s.authorize(s.cfg.Reader, dl, who, aid)
	if err != nil {
		return err
	}
	return refuse(s.cfg.Catalog.Remove(dl, sc, cur, a))
}

// MoveAsset answers PUT /api/v1/albums/{id}/assets/{assetId}/position: an Asset
// that is not a member, or does not exist, is no error.
func (s *Service) MoveAsset(dl wait.Deadline, who asset.Caller, aid album.ID, a id.ID, position int64) error {
	sc, _, err := s.authorize(s.cfg.Reader, dl, who, aid)
	if err != nil {
		return err
	}
	return refuse(s.cfg.Catalog.Move(dl, sc, aid, a, position))
}

// AssetAlbums answers GET /api/v1/assets/{id}/albums: the Asset must be active
// and the caller's, or any for an administrator (404, then 401, 403). The
// memberships are read in sc, the list scope the route hands over (the
// caller's read scope, DESIGN 6.3 and amendment 461): every album for an
// administrator, the caller's own for anyone else.
func (s *Service) AssetAlbums(r *catalog.Reader, dl wait.Deadline, who asset.Caller, sc owner.Scope, a id.ID) ([]album.Membership, error) {
	if _, err := s.activeAsset(r, dl, who, a); err != nil {
		return nil, err
	}
	return s.cfg.Catalog.OfAsset(r, dl, sc, a)
}

// bioAvailable is the old bioClipAvailable: BioCLIP is enabled in the settings
// and a node offers it.
func (s *Service) bioAvailable(r *catalog.Reader, dl wait.Deadline) (bool, error) {
	if s.cfg.ML == nil || s.cfg.Inference == nil {
		return false, nil
	}
	ml, err := s.cfg.ML.ML(r, dl)
	if err != nil {
		return false, fmt.Errorf("load ML settings: %w", err)
	}
	return ml.BioCLIPEnabled && s.cfg.Inference.Available(lumen.TaskSpeciesClassify), nil
}

// Rebuild answers POST /api/v1/albums/{id}/bioclip/rebuild: the album (404,
// 403), its type (400), whether BioCLIP can run (503), then the photos of the
// album without a prediction are requested, a transaction of at most
// album.EnrichBatch each. It returns how many were requested.
func (s *Service) Rebuild(dl wait.Deadline, who asset.Caller, aid album.ID) (int, error) {
	sc, cur, err := s.authorize(s.cfg.Reader, dl, who, aid)
	if err != nil {
		return 0, err
	}
	available := false
	if cur.Type == album.Bio {
		if available, err = s.bioAvailable(s.cfg.Reader, dl); err != nil {
			return 0, err
		}
	}
	if err := album.DecideRebuild(cur.Type, available); err != nil {
		return 0, refuse(err)
	}
	candidates, err := s.cfg.Catalog.BioCandidates(s.cfg.Reader, dl, sc, aid)
	if err != nil {
		return 0, fmt.Errorf("list BioCLIP candidates of album %d: %w", aid, err)
	}
	return s.request(dl, sc, candidates)
}

// request queues candidates in the batches of album.Batches; a failure ends the
// run with what was queued (the old RequestEnrichForAssets).
func (s *Service) request(dl wait.Deadline, sc owner.Scope, candidates []store.Candidate) (int, error) {
	queued := 0
	for _, n := range album.Batches(len(candidates)) {
		k, err := s.cfg.Catalog.RequestEnrich(dl, sc, candidates[queued:queued+n])
		queued += k
		if err != nil {
			return queued, fmt.Errorf("request asset enrichment: %w", err)
		}
	}
	return queued, nil
}

// enqueueAdded queues BioCLIP for a photo that joined a bio album. A failure is
// logged: the membership has already succeeded (legacy enqueueAddedAsset).
// The Asset is read in the scope its own authorization gives (asset.Authorize
// of its owner), not the album's: an administrator may add another user's
// photo (legacy GetAssetByIDAny, albums.go:364-386); sc only validates the
// request write.
func (s *Service) enqueueAdded(dl wait.Deadline, who asset.Caller, sc owner.Scope, cur album.Album, assetOwner owner.UserID, a id.ID) {
	if cur.Type != album.Bio {
		return
	}
	assetScope, err := asset.Authorize(assetOwner, who)
	if err != nil {
		s.log.Warn("authorize an asset added to a bio album", "album", cur.ID, "asset", a.String(), "err", err)
		return
	}
	c, err := s.cfg.Catalog.EnrichCandidate(s.cfg.Reader, dl, assetScope, a)
	if err != nil {
		s.log.Warn("read an asset added to a bio album", "album", cur.ID, "asset", a.String(), "err", err)
		return
	}
	if !c.Photo {
		return
	}
	available, err := s.bioAvailable(s.cfg.Reader, dl)
	if err != nil {
		s.log.Warn("check BioCLIP availability", "album", cur.ID, "asset", a.String(), "err", err)
		return
	}
	if !album.EnrichOnAdd(cur.Type, c.Photo, available) {
		return
	}
	if _, err := s.request(dl, sc, []store.Candidate{c}); err != nil {
		s.log.Warn("queue BioCLIP", "album", cur.ID, "asset", a.String(), "err", err)
	}
}

// enqueueMissing queues BioCLIP for the photos of an album that became a bio
// album and have no prediction, when it is available. A failure is logged: the
// album has already changed (legacy enqueueMissingBioClip).
func (s *Service) enqueueMissing(dl wait.Deadline, sc owner.Scope, cur album.Album) {
	available, err := s.bioAvailable(s.cfg.Reader, dl)
	if err != nil || !available {
		return
	}
	candidates, err := s.cfg.Catalog.BioCandidates(s.cfg.Reader, dl, sc, cur.ID)
	if err != nil {
		s.log.Warn("list BioCLIP candidates", "album", cur.ID, "err", err)
		return
	}
	if _, err := s.request(dl, sc, candidates); err != nil {
		s.log.Warn("queue BioCLIP", "album", cur.ID, "err", err)
	}
}

// ListUsers answers GET /api/v1/users on the request's reader, in the scope the
// route passes (the administrator's: everyone's), as one snapshot (amendment
// 456).
func (s *Service) ListUsers(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, limit, offset int) (store.UserListing, error) {
	return s.cfg.Catalog.ListUsers(r, dl, sc, limit, offset)
}
