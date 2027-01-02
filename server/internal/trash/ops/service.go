package ops

import (
	"errors"
	"fmt"
	"log/slog"
	"sort"

	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
	"lumilio.dev/server/internal/trash"
	"lumilio.dev/server/internal/trash/store"
)

// Config is what New needs.
type Config struct {
	Catalog Catalog
	// Reader is the generation's own reader, used by the commands' reads: a
	// Write route carries no request reader (DESIGN 9.3).
	Reader *catalog.Reader
	// Trash moves originals into and out of a Repository's trash and keeps
	// its records (INV-26, INV-28); Scan observes a path; Reads reads a
	// private file (the asset sidecar of an adopted record).
	Trash repofs.TrashFS
	Scan  repofs.ScanFS
	Reads repofs.Reads
	// Stamper stamps the read of a Repository's row with the cutover sequence a
	// handle made from it carries (access.View, DESIGN 11, amendment 530).
	Stamper access.Stamper
	Clock   clock.Clock
	// IDs makes the trash id of every move.
	IDs id.Source
	// RetentionDays is `repository_trash.retention_days`; it has no default
	// (INV-29), and an expiry with a value that is not positive fails.
	RetentionDays int
	// Studio is the Studio half of a Repository's private recovery
	// (storage/ops ReassociateStudio, and sidecar/ops MirrorStudio when it moved
	// a record), run by the maintenance pass after that
	// Repository's trash rebuild; nil runs none (a test).
	Studio func(dl wait.Deadline, rid id.ID) error
	Log    *slog.Logger
}

// Service is the unit's commands and loops. It holds the generation's trash
// claims; no other value of the generation touches a Repository's trash.
type Service struct {
	cfg    Config
	log    *slog.Logger
	claims *Claims
	// wake starts a recovery pass of the maintenance loop at once: a Delete or
	// Restore refused because a running journal names an entry (amendment
	// 051).
	wake wait.Signal
}

// New returns the service.
func New(cfg Config) *Service {
	log := cfg.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	if cfg.IDs == nil {
		cfg.IDs = id.Random()
	}
	return &Service{cfg: cfg, log: log, claims: NewClaims()}
}

// Quiesce refuses every later trash claim (ErrStopped, repository/busy) and
// waits within dl until no trash action of the generation runs: the Delete,
// Restore and purge requests, the recovery, the rebuild, the expiry and the
// maintenance loop's pass (DESIGN 8.3; amendments 065, 070).
func (s *Service) Quiesce(dl wait.Deadline) error { return s.claims.Quiesce(dl) }

// Claims is the generation's claim set, for the tests of the wiring.
func (s *Service) Claims() *Claims { return s.claims }

// handle is the repofs Repo of a Repository row, with the cutover of the
// access.View that read the row.
func handle(r storagestore.Repo, cutover repofs.Cutover) repofs.Repo {
	return repofs.Repo{ID: r.ID, Location: r.Location, Dir: r.Path,
		Rules:        repofs.VolumeRules{Case: repofs.CaseMode(r.Rules.Case), Norm: repofs.Normalization(r.Rules.Norm)},
		Cutover:      cutover,
		Reachability: string(r.Reachability)}
}

// open is a Repository a request can touch: a row that exists, opened as a
// handle. Every failure is the Rejection `repository_offline` (legacy:
// openRepositories); a Repository a storage command holds is that rejection
// with a busy cause (repofs.ErrBusy), which the edge answers busy, and a row
// that does not admit a handle is the open's repofs.ErrOffline.
//
// No reachability is decided here: repofs decides the row's after the barrier
// admitted the handle, as the old OpenContext did (DESIGN 11, amendment 529).
// The old trash refused on the row before its OpenContext
// (legacy: server/internal/storage/trash/service.go:139-150), so a Repository
// whose row is `offline` while a barrier covers it answered asset/offline
// there and answers repository/busy here: DESIGN 11's rule, not observable by
// the judge (QUESTIONS C7: one request at a time).
func (s *Service) open(dl wait.Deadline, rid id.ID) (repofs.Repo, storagestore.Repo, error) {
	stamped, err := s.cfg.Catalog.Repository(nil, s.cfg.Stamper, dl, rid)
	if err != nil {
		return repofs.Repo{}, storagestore.Repo{}, &trash.Rejection{Reason: trash.ReasonRepositoryOffline, Repository: rid, Cause: err}
	}
	found := stamped.Value
	if !found.Found {
		return repofs.Repo{}, storagestore.Repo{}, &trash.Rejection{Reason: trash.ReasonRepositoryOffline, Repository: rid, Cause: storage.ErrRepositoryNotFound}
	}
	// The old OpenContext opened the directory and verified the marker, so a
	// Repository whose row is still `active` but whose directory is gone or
	// whose marker names another Repository is offline for this request: the
	// listing of the root is that open (a handle admits, decides the row's
	// reachability, opens the root and reads the marker).
	h := handle(found.Repo, stamped.Cutover)
	if _, err := s.cfg.Scan.ReadDir(h, repofs.Path{}); err != nil {
		return repofs.Repo{}, storagestore.Repo{}, &trash.Rejection{Reason: trash.ReasonRepositoryOffline, Repository: rid, Cause: err}
	}
	return h, found.Repo, nil
}

// openAll opens every Repository a request touches, or refuses the whole.
func (s *Service) openAll(dl wait.Deadline, ids []id.ID) (map[id.ID]repofs.Repo, error) {
	out := make(map[id.ID]repofs.Repo, len(ids))
	for _, rid := range ids {
		if _, ok := out[rid]; ok {
			continue
		}
		h, _, err := s.open(dl, rid)
		if err != nil {
			return nil, err
		}
		out[rid] = h
	}
	return out, nil
}

// openForRecovery opens the Repositories a journal touched: one that no longer
// exists has no files to reconcile and is left out (nil in the map); one that
// is offline makes the journal wait.
func (s *Service) openForRecovery(dl wait.Deadline, ids []id.ID) (map[id.ID]*repofs.Repo, error) {
	out := make(map[id.ID]*repofs.Repo, len(ids))
	for _, rid := range trash.UniqueIDs(ids) {
		found, err := s.cfg.Catalog.Repository(nil, s.cfg.Stamper, dl, rid)
		if err != nil {
			return nil, err
		}
		if !found.Value.Found {
			out[rid] = nil
			continue
		}
		h, _, err := s.open(dl, rid)
		if err != nil {
			return nil, err
		}
		out[rid] = &h
	}
	return out, nil
}

// ---- the authorization of a selection ----

// Selected is a selection of Assets after authorization: each Asset once, in
// the order named, with the scope of its own owner (asset.Authorize; no
// owner.Everyone() is spent, even for an administrator).
type Selected struct {
	IDs    []id.ID
	scopes map[id.ID]owner.Scope
}

// Of is a selection whose every Asset is read in one scope (a merge's, whose
// Prepare authorized it).
func Of(sc owner.Scope, ids []id.ID) Selected {
	s := Selected{scopes: map[id.ID]owner.Scope{}}
	for _, a := range trash.UniqueIDs(ids) {
		s.IDs = append(s.IDs, a)
		s.scopes[a] = sc
	}
	return s
}

// ordered is the selection in the order of trash.UniqueIDs (the text of the
// ids), the order trash-core's DeleteFacts and RestoreFacts read it (legacy:
// storage/trash/delete.go:67, restore.go:65). Authorization keeps the order
// named, so the refusal of an unknown or foreign Asset is the first one named.
func (s Selected) ordered() Selected {
	return Selected{IDs: trash.UniqueIDs(s.IDs), scopes: s.scopes}
}

type scopedIDs struct {
	scope owner.Scope
	ids   []id.ID
}

// groups are the Assets of the selection grouped by scope, in the order of first
// appearance.
func (s Selected) groups() []scopedIDs {
	var out []scopedIDs
	index := map[owner.Scope]int{}
	for _, a := range s.IDs {
		sc := s.scopes[a]
		i, ok := index[sc]
		if !ok {
			i = len(out)
			index[sc] = i
			out = append(out, scopedIDs{scope: sc})
		}
		out[i].ids = append(out[i].ids, a)
	}
	return out
}

// authorizeSelection is the old authorizeSelection of api/assets (legacy:
// lifecycle.go:393-412 over assets.go:869-925): every Asset named, each once, in
// the order named: one that does not exist is about/not-found, then nobody is
// auth/authentication-required, another user's is auth/permission-denied. The
// whole selection is checked before any side effect.
func authorizeSelection(cat interface {
	OwnerOf(r *catalog.Reader, dl wait.Deadline, aid id.ID, anyState bool) (owner.UserID, error)
}, r *catalog.Reader, dl wait.Deadline, who trash.Caller, ids []id.ID) (Selected, error) {
	sel := Selected{scopes: map[id.ID]owner.Scope{}}
	for _, a := range ids {
		if _, seen := sel.scopes[a]; seen {
			continue
		}
		user, err := cat.OwnerOf(r, dl, a, true)
		if errors.Is(err, assetstore.ErrNotFound) {
			return Selected{}, problem.Refuse(problem.AboutNotFound, err)
		}
		if err != nil {
			return Selected{}, err
		}
		sc, err := asset.Authorize(user, asset.Caller(who))
		if err != nil {
			return Selected{}, err
		}
		sel.IDs = append(sel.IDs, a)
		sel.scopes[a] = sc
	}
	return sel, nil
}

// Authorize is authorizeSelection on the generation's reader, for the Write
// routes.
func (s *Service) Authorize(dl wait.Deadline, who trash.Caller, ids []id.ID) (Selected, error) {
	return authorizeSelection(s.cfg.Catalog, s.cfg.Reader, dl, who, ids)
}

// CheckRepository is the old CheckRepository: a Repository the catalog does not
// know is storage.ErrRepositoryNotFound, which the edge answers 404.
func (s *Service) CheckRepository(dl wait.Deadline, rid id.ID) error {
	found, err := s.cfg.Catalog.Repository(s.cfg.Reader, s.cfg.Stamper, dl, rid)
	if err != nil {
		return err
	}
	if !found.Value.Found {
		return storage.ErrRepositoryNotFound
	}
	return nil
}

// ---- reading the facts of a selection, per scope ----

// deleteFacts reads the entries of every selected Asset, each in its owner's
// scope, in the order of the selection (ordered by the caller).
func (s *Service) deleteFacts(dl wait.Deadline, sel Selected) ([]trash.AssetFacts, error) {
	byAsset := map[id.ID]trash.AssetFacts{}
	for _, g := range sel.groups() {
		got, err := s.cfg.Catalog.DeleteFacts(nil, dl, g.scope, g.ids)
		if err != nil {
			return nil, fmt.Errorf("resolve the selected Assets' files: %w", err)
		}
		for _, f := range got {
			byAsset[f.Asset] = f
		}
	}
	out := make([]trash.AssetFacts, 0, len(sel.IDs))
	for _, a := range sel.IDs {
		f, ok := byAsset[a]
		if !ok {
			f = trash.AssetFacts{Asset: a}
		}
		out = append(out, f)
	}
	return out, nil
}

// trashedOf lists the trashed entries of the selection, by Asset, Repository
// and path.
func (s *Service) trashedOf(dl wait.Deadline, sel Selected) ([]store.Listed, error) {
	var out []store.Listed
	for _, g := range sel.groups() {
		got, err := s.cfg.Catalog.TrashedOf(nil, dl, g.scope, g.ids)
		if err != nil {
			return nil, fmt.Errorf("resolve the selected Assets' trashed files: %w", err)
		}
		out = append(out, got...)
	}
	sortListed(out)
	return out, nil
}

func sortListed(l []store.Listed) {
	sort.SliceStable(l, func(i, j int) bool {
		a, b := l[i], l[j]
		if a.Candidate.Asset != b.Candidate.Asset {
			return a.Candidate.Asset.String() < b.Candidate.Asset.String()
		}
		if a.Repository != b.Repository {
			return a.Repository.String() < b.Repository.String()
		}
		return a.Path < b.Path
	})
}

func assetKeys(ids []id.ID) []string {
	keys := make([]string, 0, len(ids))
	for _, a := range ids {
		keys = append(keys, trash.AssetKey(a))
	}
	return keys
}

// actorOf is the journal's actor of a request.
func actorOf(m Meta) store.Actor {
	a := store.Actor{RequestID: m.RequestID, Name: m.Actor}
	if m.User > 0 {
		u := int64(m.User)
		a.UserID = &u
	}
	return a
}

// Meta says who asks and under which Idempotency-Key: the actor string of the
// audit rows (`web:user:<id>`), the user, the request id the journal row takes
// (empty makes a new one) and the confirmation type of a destructive request.
type Meta struct {
	RequestID    string
	Actor        string
	User         owner.UserID
	Confirmation string
}

// MetaOf is the Meta of a caller's request.
func MetaOf(who trash.Caller, requestID string) Meta {
	m := Meta{RequestID: requestID, Actor: trash.Actor(who)}
	if who.Signed {
		m.User = who.User
	}
	return m
}
