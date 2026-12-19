// Package ops is the operations of the asset service unit: the per-Asset routes
// of the detail, the raw metadata, the user's facts (rating, like,
// description), the type-specific document, the tags and the reprocess
// request (legacy: server/internal/assets, server/internal/api/assets/assets.go).
// Every statement is a function of asset/compose or of the stores it calls;
// this package decides who may ask (the old activeAsset, readableAsset and
// changeableAsset), which scope a request runs in, on which lane and under which
// budget, and which refusal each failure is.
//
// The read operations are methods of Reads, which holds nothing but the read
// seam; the writes are methods of Service (DESIGN 9.3, amendment 468).
package ops

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/asset/compose"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/pipeline"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
)

// ReadCatalog is what the read operations ask of the catalog: each method takes
// the request's reader first and runs on a snapshot of it. A test gives the
// operations a fake, so what is tested is the operations' own decisions and the
// statements are tested in asset/compose and asset/store.
type ReadCatalog interface {
	// OwnerOf reads the owner of an Asset, active only or in any lifecycle
	// state (the request path's one unscoped read, DESIGN 6.3);
	// assetstore.ErrNotFound when there is none.
	OwnerOf(r *catalog.Reader, dl wait.Deadline, aid id.ID, anyState bool) (owner.UserID, error)
	// Detail reads an Asset with its relations (any state).
	Detail(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, aid id.ID) (compose.Read, error)
	// Exif reads the raw metadata document of an Asset, "" when none.
	Exif(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, aid id.ID) (string, error)
	// Tags lists the tags of an Asset (any state).
	Tags(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, aid id.ID) ([]assetstore.TagOn, error)
	// Vocabulary lists the tag definitions matching a query.
	Vocabulary(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, query string, limit int) ([]assetstore.Tag, error)
}

// Catalog is what the write operations ask of the catalog: the owner read and
// the Asset reads on the generation's own reader (a Write route carries no
// request reader), and each transaction on the foreground writer under its
// budget.
type Catalog interface {
	OwnerOf(r *catalog.Reader, dl wait.Deadline, aid id.ID, anyState bool) (owner.UserID, error)
	// Active reads an active Asset of the scope.
	Active(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, aid id.ID) (compose.Active, error)
	// Places reads the present originals of an active Asset of the scope.
	// The Stamped cutover was read before that snapshot (access.View).
	Places(r *catalog.Reader, st access.Stamper, dl wait.Deadline, sc owner.Scope, aid id.ID) (access.Stamped[[]compose.Place], error)

	Rate(dl wait.Deadline, sc owner.Scope, aid id.ID, rating int64) error
	Like(dl wait.Deadline, sc owner.Scope, aid id.ID, liked bool) error
	RateAndLike(dl wait.Deadline, sc owner.Scope, aid id.ID, rating int64, liked bool) error
	Describe(dl wait.Deadline, sc owner.Scope, aid id.ID, description string) error
	SetSpecific(dl wait.Deadline, sc owner.Scope, aid id.ID, doc json.RawMessage) error
	AddTag(dl wait.Deadline, sc owner.Scope, aid id.ID, name string) (assetstore.Tag, error)
	RemoveTag(dl wait.Deadline, sc owner.Scope, aid id.ID, tagID int64) error
	// Reprocess is the receipt and the stage requests in one transaction.
	Reprocess(dl wait.Deadline, sc owner.Scope, aid id.ID, stages []pipeline.Stage) (compose.Reprocessed, error)
	// BeginWork takes the processing activity of a Repository for a holder;
	// EndWork releases it.
	BeginWork(dl wait.Deadline, repository id.ID, holder string) error
	EndWork(dl wait.Deadline, repository id.ID, holder string) error
}

// errNoReader refuses a request read that was given no reader: the wiring's
// own is never a silent substitute (DESIGN 9.3).
var errNoReader = errors.New("asset: request read without a reader")

// authorize is the old readableAsset, activeAsset and changeableAsset (legacy:
// api/assets/assets.go:858-925): the Asset's owner is read without a scope
// (about/not-found when there is none), asset.Authorize decides the caller
// (auth/authentication-required for nobody, auth/permission-denied for another
// user) and gives the Asset's own scope. anyState reads an Asset in any
// lifecycle state (the reads); a change needs an active one.
func authorize(cat interface {
	OwnerOf(r *catalog.Reader, dl wait.Deadline, aid id.ID, anyState bool) (owner.UserID, error)
}, r *catalog.Reader, dl wait.Deadline, who asset.Caller, aid id.ID, anyState bool) (owner.Scope, error) {
	user, err := cat.OwnerOf(r, dl, aid, anyState)
	if errors.Is(err, assetstore.ErrNotFound) {
		return owner.Scope{}, problem.Refuse(problem.AboutNotFound, err)
	}
	if err != nil {
		return owner.Scope{}, err
	}
	return asset.Authorize(user, who)
}

// gone is an Asset a read or write found missing after authorization: the
// purge that raced the request.
func gone(err error) error {
	if errors.Is(err, compose.ErrNoAsset) || errors.Is(err, assetstore.ErrNotFound) {
		return problem.Refuse(problem.AboutNotFound, err)
	}
	return err
}

// ReadsConfig is what NewReads needs: the read seam and nothing else.
type ReadsConfig struct {
	Catalog ReadCatalog
}

// Reads is the asset unit's read operations; it holds no writer.
type Reads struct{ cfg ReadsConfig }

// NewReads returns the read operations.
func NewReads(cfg ReadsConfig) *Reads { return &Reads{cfg: cfg} }

// Detail answers GET /api/v1/assets/{id}: an Asset in any lifecycle state with
// its relations (legacy: readableAsset, GetAssetDetail). A failed read of the
// detail is not found, as the old handler answered it.
func (s *Reads) Detail(r *catalog.Reader, dl wait.Deadline, who asset.Caller, aid id.ID) (compose.Read, error) {
	sc, err := authorize(s.cfg.Catalog, r, dl, who, aid, true)
	if err != nil {
		return compose.Read{}, err
	}
	d, err := s.cfg.Catalog.Detail(r, dl, sc, aid)
	if err != nil {
		return compose.Read{}, problem.Refuse(problem.AboutNotFound, err)
	}
	return d, nil
}

// Exif answers GET /api/v1/assets/{id}/exif: the exiftool object stored for an
// Asset in any lifecycle state. A failed read and an Asset with none stored
// are not found; a stored document that is not JSON is an internal error.
func (s *Reads) Exif(r *catalog.Reader, dl wait.Deadline, who asset.Caller, aid id.ID) (map[string]any, error) {
	sc, err := authorize(s.cfg.Catalog, r, dl, who, aid, true)
	if err != nil {
		return nil, err
	}
	raw, err := s.cfg.Catalog.Exif(r, dl, sc, aid)
	if err != nil {
		return nil, problem.Refuse(problem.AboutNotFound, err)
	}
	if raw == "" {
		return nil, problem.Refuse(problem.AboutNotFound, errors.New("raw EXIF has not been extracted for this asset"))
	}
	var exif map[string]any
	if err := json.Unmarshal([]byte(raw), &exif); err != nil {
		return nil, fmt.Errorf("decode the stored raw EXIF: %w", err)
	}
	return exif, nil
}

// Tags answers GET /api/v1/assets/{id}/tags: the tags of an Asset in any
// lifecycle state, by name.
func (s *Reads) Tags(r *catalog.Reader, dl wait.Deadline, who asset.Caller, aid id.ID) ([]assetstore.TagOn, error) {
	sc, err := authorize(s.cfg.Catalog, r, dl, who, aid, true)
	if err != nil {
		return nil, err
	}
	tags, err := s.cfg.Catalog.Tags(r, dl, sc, aid)
	return tags, gone(err)
}

// DefaultTagLimit is the page of the tag vocabulary when the request names
// none or less than one.
const DefaultTagLimit = 20

// Vocabulary answers GET /api/v1/assets/tags: the tag definitions whose name
// contains the query, by name (legacy: SearchTags). A limit below 1 is 20, and
// the store reads 20 for one above 100. The scope is the caller's ReadScope: a
// user's vocabulary is the tags on their own Assets, an administrator's every
// definition (amendment 567, B3 fixed).
func (s *Reads) Vocabulary(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, query string, limit int) ([]assetstore.Tag, error) {
	if limit <= 0 {
		limit = DefaultTagLimit
	}
	return s.cfg.Catalog.Vocabulary(r, dl, sc, query, limit)
}

// Activities is the generation's registry of activity holders.
type Activities interface {
	WithActivity(holder string, fn func() error) error
}

// Originals is what the operations use of repofs.Reads: the open of an Asset's
// original, to find the Repository that keeps it.
type Originals interface {
	WithStream(repo repofs.Repo, p repofs.Path, fn func(f io.ReadSeeker, size, mtimeNs int64) error) error
}

var _ Originals = repofs.Reads{}

// Config is what New needs.
type Config struct {
	Catalog Catalog
	// Reader is the generation's own reader: a Write route has no request
	// reader.
	Reader *catalog.Reader
	Clock  clock.Clock
	IDs    id.Source
	// Reads opens a Repository's original (repofs.Reads); Stamper stamps the
	// read of its places with the cutover sequence a handle carries
	// (access.View, DESIGN 11, amendment 530).
	Reads   Originals
	Stamper access.Stamper
	// Activities registers the holder of a Repository activity for as long as
	// a function runs (access.Coordinator.WithActivity, DESIGN 6.6).
	Activities Activities
	Log        *slog.Logger
}

// Service is the asset unit's write operations.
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

// changeable is the old changeableAsset: an active Asset the caller may change.
func (s *Service) changeable(dl wait.Deadline, who asset.Caller, aid id.ID) (owner.Scope, error) {
	return authorize(s.cfg.Catalog, s.cfg.Reader, dl, who, aid, false)
}

// UpdateSpecific answers PUT /api/v1/assets/{id}: the type-specific document is
// decoded into the Asset's type and stored encoded again (legacy:
// UpdateAssetMetadata). A document the type cannot decode is an internal error,
// as the old handler answered it.
func (s *Service) UpdateSpecific(dl wait.Deadline, who asset.Caller, aid id.ID, raw json.RawMessage) error {
	sc, err := s.changeable(dl, who, aid)
	if err != nil {
		return err
	}
	a, err := s.cfg.Catalog.Active(s.cfg.Reader, dl, sc, aid)
	if err != nil {
		return gone(err)
	}
	doc, err := NormalizeSpecific(a.Type, raw)
	if err != nil {
		return err
	}
	return gone(s.cfg.Catalog.SetSpecific(dl, sc, aid, doc))
}

// Rate answers PUT /api/v1/assets/{id}/rating.
func (s *Service) Rate(dl wait.Deadline, who asset.Caller, aid id.ID, rating int64) error {
	sc, err := s.changeable(dl, who, aid)
	if err != nil {
		return err
	}
	return gone(s.cfg.Catalog.Rate(dl, sc, aid, rating))
}

// Like answers PUT /api/v1/assets/{id}/like.
func (s *Service) Like(dl wait.Deadline, who asset.Caller, aid id.ID, liked bool) error {
	sc, err := s.changeable(dl, who, aid)
	if err != nil {
		return err
	}
	return gone(s.cfg.Catalog.Like(dl, sc, aid, liked))
}

// RateAndLike answers PUT /api/v1/assets/{id}/rating-and-like.
func (s *Service) RateAndLike(dl wait.Deadline, who asset.Caller, aid id.ID, rating int64, liked bool) error {
	sc, err := s.changeable(dl, who, aid)
	if err != nil {
		return err
	}
	return gone(s.cfg.Catalog.RateAndLike(dl, sc, aid, rating, liked))
}

// Describe answers PUT /api/v1/assets/{id}/description.
func (s *Service) Describe(dl wait.Deadline, who asset.Caller, aid id.ID, description string) error {
	sc, err := s.changeable(dl, who, aid)
	if err != nil {
		return err
	}
	return gone(s.cfg.Catalog.Describe(dl, sc, aid, description))
}

// AddTag answers POST /api/v1/assets/{id}/tags: the tag named, trimmed, is
// found or made and put on the Asset as the user's. A name that is blank after
// trimming is an internal error, as the old service's was (the contract's
// minLength 1 stops only the empty one).
func (s *Service) AddTag(dl wait.Deadline, who asset.Caller, aid id.ID, name string) (assetstore.Tag, error) {
	sc, err := s.changeable(dl, who, aid)
	if err != nil {
		return assetstore.Tag{}, err
	}
	t, err := s.cfg.Catalog.AddTag(dl, sc, aid, name)
	return t, gone(err)
}

// RemoveTag answers DELETE /api/v1/assets/{id}/tags/{tagId}. A tag the Asset
// does not have, or that does not exist, is a success that writes nothing.
func (s *Service) RemoveTag(dl wait.Deadline, who asset.Caller, aid id.ID, tagID int64) error {
	sc, err := s.changeable(dl, who, aid)
	if err != nil {
		return err
	}
	return gone(s.cfg.Catalog.RemoveTag(dl, sc, aid, tagID))
}

// Reprocessed is the receipt of an accepted reprocess.
type Reprocessed struct{ Receipt id.ID }

// Reprocess answers POST /api/v1/assets/{id}/reprocess (legacy: assets.go:
// 405-437, assets/reprocess.go). The stages asked for are validated first
// (about/bad-request), then the Asset is found and authorized as a change is,
// then one of its present originals must open in an active Repository, and the
// request runs while that Repository admits processing work: the receipt and
// the stage requests are one transaction. A Repository under maintenance, or
// whose activity is not idle, is busy; one that is not active otherwise is a
// conflict the user can act on; an Asset with no original that opens is an
// internal error, as the old server's.
func (s *Service) Reprocess(dl wait.Deadline, who asset.Caller, aid id.ID, tasks []string, full bool) (Reprocessed, error) {
	if err := ValidateStages(tasks); err != nil {
		return Reprocessed{}, problem.Refuse(problem.AboutBadRequest, err)
	}
	sc, err := s.changeable(dl, who, aid)
	if err != nil {
		return Reprocessed{}, err
	}
	a, err := s.cfg.Catalog.Active(s.cfg.Reader, dl, sc, aid)
	if err != nil {
		return Reprocessed{}, gone(err)
	}
	stages := RequestedStages(a.Type, tasks, full)
	repository, err := s.locate(dl, sc, aid)
	if err != nil {
		return Reprocessed{}, err
	}
	holder := "reprocess:" + s.cfg.IDs.New().String()
	var done compose.Reprocessed
	var endErr error
	err = s.cfg.Activities.WithActivity(holder, func() error {
		if err := s.cfg.Catalog.BeginWork(dl, repository.ID, holder); err != nil {
			// legacy assets/reprocess.go:82-84 wraps every begin failure as a
			// refusal (409); a busy cause, and a missing row (sql.ErrNoRows ->
			// ErrRepositoryBusy, storage/repo_manager.go:1233-1239), is 503.
			if errors.Is(err, storage.ErrRepositoryBusy) || errors.Is(err, storage.ErrRepositoryNotFound) {
				return problem.Refuse(problem.RepositoryBusy, fmt.Errorf("repository is unavailable or has active work: %w", err))
			}
			return problem.Refuse(problem.AboutConflict, fmt.Errorf("repository refused processing work: %w", err))
		}
		defer func() {
			// legacy reprocess.go:112-115: a release failure after the commit
			// is the request's error.
			if ferr := s.cfg.Catalog.EndWork(wait.Cleanup.Start(s.cfg.Clock), repository.ID, holder); ferr != nil {
				s.log.Warn("reprocess: activity not released", "repository", repository.ID.String(), "err", ferr)
				endErr = ferr
			}
		}()
		var rerr error
		done, rerr = s.cfg.Catalog.Reprocess(dl, sc, aid, stages)
		return gone(rerr)
	})
	if err != nil {
		return Reprocessed{}, err
	}
	if endErr != nil {
		return Reprocessed{}, endErr
	}
	return Reprocessed{Receipt: done.Receipt}, nil
}

// locate is the old OpenAsset of the reprocess (legacy: storage/locations/
// resolver.go:77-111): the first present original of the Asset that opens, in
// the order media I/O prefers, each place as the old loop took it: its path
// parsed, its Repository row found, then the handle opened. The handle open
// decides the row's reachability after the barrier admitted it, as the old
// OpenContext did (DESIGN 11, amendment 529; legacy: storage/repository_fs.go:
// 124-185); locate decides none of it before. What stops each place is joined:
// a busy open (a barrier, or a row under maintenance) wins over offline
// (legacy: api/httpx/problem.go:36-41) and is busy; an offline open (a row not
// active or read from no row, a root that does not open, a missing marker;
// repofs.ErrOffline, amendment 472) is a conflict (legacy: api/assets/
// assets.go:941-944); a marker naming another Repository, anything else, and
// no original at all, is internal.
func (s *Service) locate(dl wait.Deadline, sc owner.Scope, aid id.ID) (storagestore.Repo, error) {
	places, err := s.cfg.Catalog.Places(s.cfg.Reader, s.cfg.Stamper, dl, sc, aid)
	if err != nil {
		return storagestore.Repo{}, gone(err)
	}
	var unavailable []error
	for _, p := range places.Value {
		media, err := repofs.ParseMedia(p.Path)
		if err != nil {
			unavailable = append(unavailable, err)
			continue
		}
		if p.Missing {
			unavailable = append(unavailable, fmt.Errorf("%w: entry %s", storage.ErrRepositoryNotFound, p.Entry))
			continue
		}
		// The row and the cutover read before it, from one access.View
		// (amendment 530); its Reachability is decided by the open.
		h := handle(p.Repository, places.Cutover)
		if err := s.cfg.Reads.WithStream(h, media, func(io.ReadSeeker, int64, int64) error { return nil }); err != nil {
			unavailable = append(unavailable, err)
			continue
		}
		return p.Repository, nil
	}
	err = errors.Join(unavailable...)
	switch {
	case err == nil:
		return storagestore.Repo{}, errors.New("asset has no available location: no present original")
	case errors.Is(err, repofs.ErrBusy):
		return storagestore.Repo{}, problem.Refuse(problem.RepositoryBusy, err)
	case errors.Is(err, repofs.ErrOffline):
		return storagestore.Repo{}, problem.Refuse(problem.AboutConflict, err)
	}
	return storagestore.Repo{}, fmt.Errorf("asset has no available location: %w", err)
}

// handle is the Repository as repofs opens it: its row, and the cutover of
// the access.View that read the row.
func handle(r storagestore.Repo, cutover repofs.Cutover) repofs.Repo {
	return repofs.Repo{ID: r.ID, Location: r.Location, Dir: r.Path,
		Rules:        repofs.VolumeRules{Case: repofs.CaseMode(r.Rules.Case), Norm: repofs.Normalization(r.Rules.Norm)},
		Cutover:      cutover,
		Reachability: string(r.Reachability)}
}
