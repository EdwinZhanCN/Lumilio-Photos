// Package ops is the operations of the media unit: the routes that serve
// Assets' bytes (the original, a thumbnail, a sheet of small ones, the web
// representation of a video or an audio, the export of a photo and the archive
// of originals) and
// nothing else. The unit changes neither the catalog nor a Repository (INV-35,
// INV-77): it has Reads only, and every file is opened through the request's
// repofs.Reads. The decisions are internal/media's; the statements are
// internal/media/store's; this package decides in which order they run and
// which refusal each failure is (legacy: server/internal/api/assetmedia,
// api/assetfiles).
package ops

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"time"

	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	authops "lumilio.dev/server/internal/auth/ops"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/media"
	"lumilio.dev/server/internal/media/store"
	"lumilio.dev/server/internal/pipeline"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
)

// errNoReader refuses a request read that was given no reader: the wiring's
// own is never a silent substitute (DESIGN 9.3).
var errNoReader = errors.New("media: request read without a reader")

var (
	assetsOf = assetstore.Assets{}
	reads    = store.Media{}
)

// ReadCatalog is what the operations ask of the catalog: each method takes the
// request's reader first and runs on a snapshot of it. A test gives the
// operations a fake.
type ReadCatalog interface {
	// OwnerOf is the request path's one unscoped read, the owner of an Asset in
	// any lifecycle state; assetstore.ErrNotFound when there is none.
	OwnerOf(r *catalog.Reader, dl wait.Deadline, aid id.ID) (owner.UserID, error)
	// Locate reads the Asset the scope sees, in any lifecycle state, through
	// access.View: a handle on one of its places carries the Stamped cutover
	// (DESIGN 11, amendment 530).
	Locate(r *catalog.Reader, st access.Stamper, dl wait.Deadline, sc owner.Scope, aid id.ID) (access.Stamped[store.Located], error)
	// Thumbnail reads the artifact of an Asset the scope sees at a size, through
	// access.View as Locate does.
	Thumbnail(r *catalog.Reader, st access.Stamper, dl wait.Deadline, sc owner.Scope, aid id.ID, size pipeline.ThumbnailSize) (access.Stamped[store.ThumbnailPlace], error)
}

// NewReadCatalog is the ReadCatalog over the request's reader (DESIGN 9.3): it
// holds nothing, and each method reads on the reader it is given.
func NewReadCatalog() ReadCatalog { return liveReads{} }

type liveReads struct{}

func (liveReads) OwnerOf(r *catalog.Reader, dl wait.Deadline, aid id.ID) (owner.UserID, error) {
	if r == nil {
		return 0, errNoReader
	}
	return catalog.View(r, dl.Within(wait.ReadSnapshot), assetsOf.OwnerOf(aid, true))
}

func (liveReads) Locate(r *catalog.Reader, st access.Stamper, dl wait.Deadline, sc owner.Scope, aid id.ID) (access.Stamped[store.Located], error) {
	if r == nil {
		return access.Stamped[store.Located]{}, errNoReader
	}
	return access.View(st, r, dl.Within(wait.ReadSnapshot), reads.Locate(sc, aid))
}

func (liveReads) Thumbnail(r *catalog.Reader, st access.Stamper, dl wait.Deadline, sc owner.Scope, aid id.ID, size pipeline.ThumbnailSize) (access.Stamped[store.ThumbnailPlace], error) {
	if r == nil {
		return access.Stamped[store.ThumbnailPlace]{}, errNoReader
	}
	return access.View(st, r, dl.Within(wait.ReadSnapshot), reads.Thumbnail(sc, aid, size))
}

// Streams is what a request opens a Repository with: its repofs.Reads (DESIGN
// 9.3, 11). The unit has no other capability and no way to change a file.
type Streams interface {
	WithHandle(repo repofs.Repo, fn func(h repofs.Handle) error) error
	WithStream(repo repofs.Repo, p repofs.Path, fn func(f io.ReadSeeker, size, mtimeNs int64) error) error
	WithPinned(repo repofs.Repo, p repofs.Path, fn func(abs string) error) error
	ReadAll(repo repofs.Repo, p repofs.Path, limit int64) ([]byte, error)
}

var _ Streams = repofs.Reads{}

// ReadsConfig is what NewReads needs.
type ReadsConfig struct {
	// Catalog is the store seam.
	Catalog ReadCatalog
	Clock   clock.Clock
	// Stamper stamps the reads of an Asset's places with the cutover sequence a
	// handle on one of them carries (access.View, DESIGN 11, amendment 530).
	Stamper access.Stamper
	// MediaToken checks the media token of a request without a session: the
	// auth service's CheckMediaToken, a method value of the service auth-svc
	// provides (amendment 474). It reads the user on the request's own reader
	// and answers the token's claims; the admin right is the role the user row
	// holds at the check (amendment 567; the old server used the role signed
	// into the token, legacy: assetmedia.go:138-146). Nil refuses every token.
	MediaToken func(r *catalog.Reader, dl wait.Deadline, token string) (authops.MediaClaims, error)
	Log        *slog.Logger
}

// Reads is the unit's operations; it holds no writer (DESIGN 9.3, INV-77).
type Reads struct {
	cfg ReadsConfig
	log *slog.Logger
}

// NewReads returns the read operations.
func NewReads(cfg ReadsConfig) *Reads {
	log := cfg.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Reads{cfg: cfg, log: log}
}

// Now is the clock's instant, for the name of an archive.
func (s *Reads) Now() time.Time { return s.cfg.Clock.Now() }

// Request is who asks: the session's caller (nobody for none) and the media
// token the request carries.
type Request struct {
	Caller asset.Caller
	Token  string
}

// access is the old authorizedAsset (legacy: assetmedia.go:111-147): the Asset
// is read without a scope (about/not-found), the request is admitted by its
// session or its media token, and the owner or an administrator is let in
// (untyped 401 and 403). The scope it returns is the Asset's own, owner.Of its
// owner, an administrator's request included (DESIGN 6.3, amendment 445).
func (s *Reads) access(r *catalog.Reader, dl wait.Deadline, req Request, aid id.ID) (owner.Scope, error) {
	assetOwner, err := s.cfg.Catalog.OwnerOf(r, dl, aid)
	if errors.Is(err, assetstore.ErrNotFound) {
		return owner.Scope{}, problem.Refuse(problem.AboutNotFound, err)
	}
	if err != nil {
		return owner.Scope{}, err
	}
	subject, err := s.subject(r, dl, req)
	if err != nil {
		return owner.Scope{}, err
	}
	if err := media.Permit(assetOwner, subject); err != nil {
		return owner.Scope{}, err
	}
	return owner.Of(assetOwner), nil
}

// subject is who the session or the media token of the request names.
func (s *Reads) subject(r *catalog.Reader, dl wait.Deadline, req Request) (media.Subject, error) {
	adm, err := media.Admit(req.Caller, req.Token)
	if err != nil || adm.Session {
		return adm.Subject, err
	}
	return s.tokenSubject(r, dl, adm.Token)
}

func (s *Reads) tokenSubject(r *catalog.Reader, dl wait.Deadline, token string) (media.Subject, error) {
	if s.cfg.MediaToken == nil {
		return media.Subject{}, media.InvalidToken(media.ErrNoTokenCheck)
	}
	claims, err := s.cfg.MediaToken(r, dl, token)
	if err != nil {
		return media.Subject{}, media.InvalidToken(nil)
	}
	return media.Subject{User: claims.User, Admin: claims.Admin()}, nil
}

// located is access and the read of the Asset's facts, with the cutover read
// before them.
func (s *Reads) located(r *catalog.Reader, dl wait.Deadline, req Request, aid id.ID) (access.Stamped[store.Located], error) {
	sc, err := s.access(r, dl, req, aid)
	if err != nil {
		return access.Stamped[store.Located]{}, err
	}
	l, err := s.cfg.Catalog.Locate(r, s.cfg.Stamper, dl, sc, aid)
	if errors.Is(err, store.ErrNoAsset) {
		return access.Stamped[store.Located]{}, problem.Refuse(problem.AboutNotFound, err) // a purge raced the access check
	}
	return l, err
}

// available is INV-16: every open of an original asks the catalog first. A
// copy whose Repository row cannot be read fails the read, an internal error
// and not a typed refusal, as the old availability's GetRepository did (legacy:
// assets/availability.go:44-69).
func available(l store.Located) error {
	reach := make([]storage.ReachState, 0, len(l.Copies))
	for _, c := range l.Copies {
		if !c.Found {
			return fmt.Errorf("read repository %s: %w", c.Repository, storage.ErrRepositoryNotFound)
		}
		reach = append(reach, c.Reach)
	}
	return media.Availability(media.AvailabilityFacts{Lifecycle: l.Lifecycle, Copies: reach})
}

// handle is the Repository as repofs opens it: its row, the cutover of the
// access.View that read the row (amendment 530), and the row's reachability,
// which repofs decides after the barrier admitted the handle (amendment 529).
// No reachability is decided here.
func handle(r storagestore.Repo, cutover repofs.Cutover) repofs.Repo {
	return repofs.Repo{ID: r.ID, Location: r.Location, Dir: r.Path,
		Rules:        repofs.VolumeRules{Case: repofs.CaseMode(r.Rules.Case), Norm: repofs.Normalization(r.Rules.Norm)},
		Cutover:      cutover,
		Reachability: string(r.Reachability)}
}

// isBusy is a handle refused busy: the barrier's admission (a barrier entered,
// a cutover committed after the row was read) or the row's reachability in
// maintenance, which repofs decides after the admission (DESIGN 11, amendment
// 529; legacy: storage/repository_fs.go:124-139, :176-185).
func isBusy(err error) bool { return errors.Is(err, repofs.ErrBusy) }

// isOffline is the old ErrRepositoryOffline, which ErrRepositoryUnavailable
// was (legacy: storage/repository_fs.go:28): a row that admits no handle for
// any reason but maintenance, decided by repofs after the admission
// (amendment 529), and a root or marker that cannot be read (amendment 472).
func isOffline(err error) bool { return errors.Is(err, repofs.ErrOffline) }

// errAssetUnavailable is an Asset none of whose present files opens (legacy:
// locations.ErrAssetUnavailable): every failure is joined under it.
var errAssetUnavailable = errors.New("asset has no available present file")

// errUnresolved is a thumbnail whose Repository cannot be read (legacy:
// locations.ErrRepositoryUnresolved).
var errUnresolved = errors.New("repository cannot be resolved")

// unresolved is the old answer of a Repository that cannot be resolved: an
// offline one is the untyped 409, anything else the untyped 500 (legacy:
// assetmedia.go:173-181). A busy one is busy (legacy: httpx.Normalize).
func unresolved(err error) error {
	switch {
	case isBusy(err):
		return problem.Refuse(problem.RepositoryBusy, err)
	case isOffline(err):
		return problem.Refuse(problem.AboutConflict, err)
	}
	return err
}

// kind says which old handler a failure belongs to, so that it is answered as
// that handler answered it (legacy: assetmedia.go:177, :309, :373; DESIGN 11,
// amendment 472).
type kind uint8

const (
	// kindOriginal: an original, an archive entry, a web representation that is
	// the original. Offline is asset/offline, anything else that keeps the
	// original from opening is asset/missing (legacy: assetmedia.go:297-305).
	kindOriginal kind = iota + 1
	// kindWeb: the published web derivative. Offline is asset/offline, an absent
	// file is not found, anything else is an internal error (legacy:
	// assetmedia.go:369-381).
	kindWeb
	// kindThumbnail: a thumbnail. Offline is an internal error (500): the old
	// handler mapped only ErrRepositoryUnresolved to the untyped 409, and an
	// offline Repository's open error reached it unwrapped (legacy:
	// assetmedia.go:239-250). An absent file is not found.
	kindThumbnail
	// kindExport: the source of an export. Offline is the untyped 409, anything
	// else is an internal error (legacy: assetmedia.go:458-462, unresolved).
	kindExport
)

// refuse is the answer of a failed open. A Repository under a maintenance
// barrier is repository/busy whatever the handler would have mapped it to
// (legacy: httpx.Normalize).
func refuse(k kind, err error) error {
	switch {
	case isBusy(err):
		return problem.Refuse(problem.RepositoryBusy, err)
	case isOffline(err):
		switch k {
		case kindOriginal, kindWeb:
			return problem.Refuse(problem.AssetOffline, err)
		case kindExport:
			return problem.Refuse(problem.AboutConflict, err)
		case kindThumbnail:
			return err // legacy answered 500 here, not 409 (assetmedia.go:239-250)
		}
	case k == kindOriginal && errors.Is(err, errAssetUnavailable):
		return problem.Refuse(problem.AssetMissing, err)
	case errors.Is(err, fs.ErrNotExist) && (k == kindWeb || k == kindThumbnail):
		return problem.Refuse(problem.AboutNotFound, err)
	}
	return err
}
