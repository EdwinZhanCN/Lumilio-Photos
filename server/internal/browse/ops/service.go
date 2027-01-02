// Package ops is the operations of the browse unit: the gallery list, its
// timeline, the featured photos, the rated, liked, tag, folder and map
// collections, the filter options and the library statistics. Every read is a
// function of browse/store; this package decides what a request asks (the
// parameters, the filters resolved to an asset set, the refusals), in which
// scope it runs and which refusal each failure is (legacy:
// server/internal/api/assetbrowse/browse.go, server/internal/assets/browse.go,
// timeline.go, featured.go, server/internal/api/assets/stats.go).
package ops

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/browse"
	"lumilio.dev/server/internal/browse/store"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/cell"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
	meaningstore "lumilio.dev/server/internal/meaning/store"
	"lumilio.dev/server/internal/place"
)

// Catalog is what the operations ask of the catalog: one method for each read
// of browse/store. Its production form (NewCatalog) puts each on a reader
// snapshot under its budget; a test gives the operations a fake, so what is
// tested is the operations' own decisions and the statements are tested in
// browse/store.
type Catalog interface {
	Items(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, p browse.Params, assets []id.ID) (store.ItemsPage, error)
	Media(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, p browse.Params) ([]store.MediaItem, error)
	Timeline(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, p browse.Params, assets []id.ID) ([]browse.TimelineRow, error)
	PlaceAssets(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, repository *string, key place.Key) ([]id.ID, error)
	EventAssets(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, event string) ([]id.ID, error)
	RegionAssets(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, region string) ([]id.ID, error)
	Rated(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, rating int64, limit, offset int) ([]assetstore.Asset, error)
	Liked(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, limit, offset int) ([]assetstore.Asset, error)
	MapPoints(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, q store.MapQuery) (store.MapPage, error)
	TagSummaries(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, q store.TagQuery) ([]store.TagSummary, error)
	Folders(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, repository *string, parent string) ([]store.Folder, error)
	FolderSummary(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, repository id.ID, folder string) (store.Folder, error)
	FilterOptions(r *catalog.Reader, dl wait.Deadline, sc owner.Scope) (store.FilterOptions, error)

	FocalLengths(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, repository *string) ([]store.FocalLength, error)
	CameraLenses(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, repository *string, limit int64) ([]store.CameraLens, error)
	Hourly(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, repository *string) ([]store.TimeBucket, error)
	Monthly(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, repository *string) ([]store.TimeBucket, error)
	DailyActivity(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, repository *string, start, end time.Time) ([]store.DayActivity, error)
	AvailableYears(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, repository *string) ([]browse.YearCount, error)
}

// NewCatalog is the Catalog over the generation's catalog.
func NewCatalog() Catalog { return liveCatalog{} }

type liveCatalog struct{}

// errNoReader refuses a request read that was given no reader: a read never
// substitutes a reader of its own (DESIGN 9.3).
var errNoReader = errors.New("browse: request read without a reader")

var (
	browser = store.Browse{}
	stats   = store.Stats{}
)

func read[T any](r *catalog.Reader, dl wait.Deadline, x db.Read[T]) (T, error) {
	if r == nil {
		var zero T
		return zero, errNoReader
	}
	return catalog.View(r, dl.Within(wait.ReadSnapshot), x)
}

func (liveCatalog) Items(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, p browse.Params, assets []id.ID) (store.ItemsPage, error) {
	return read(r, dl, browser.Items(sc, p, assets))
}

func (liveCatalog) Media(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, p browse.Params) ([]store.MediaItem, error) {
	return read(r, dl, browser.Media(sc, p))
}

func (liveCatalog) Timeline(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, p browse.Params, assets []id.ID) ([]browse.TimelineRow, error) {
	return read(r, dl, browser.Timeline(sc, p, assets))
}

func (liveCatalog) PlaceAssets(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, repository *string, key place.Key) ([]id.ID, error) {
	return read(r, dl, browser.PlaceAssets(sc, repository, key))
}

func (liveCatalog) EventAssets(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, event string) ([]id.ID, error) {
	return read(r, dl, browser.EventAssets(sc, event))
}

func (liveCatalog) RegionAssets(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, region string) ([]id.ID, error) {
	return read(r, dl, meaningstore.Maps{}.RegionAssets(sc, region))
}

func (liveCatalog) Rated(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, rating int64, limit, offset int) ([]assetstore.Asset, error) {
	return read(r, dl, browser.Rated(sc, rating, limit, offset))
}

func (liveCatalog) Liked(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, limit, offset int) ([]assetstore.Asset, error) {
	return read(r, dl, browser.Liked(sc, limit, offset))
}

func (liveCatalog) MapPoints(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, q store.MapQuery) (store.MapPage, error) {
	return read(r, dl, browser.MapPoints(sc, q))
}

func (liveCatalog) TagSummaries(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, q store.TagQuery) ([]store.TagSummary, error) {
	return read(r, dl, browser.TagSummaries(sc, q))
}

func (liveCatalog) Folders(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, repository *string, parent string) ([]store.Folder, error) {
	return read(r, dl, browser.Folders(sc, repository, parent))
}

func (liveCatalog) FolderSummary(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, repository id.ID, folder string) (store.Folder, error) {
	return read(r, dl, browser.FolderSummary(sc, repository, folder))
}

func (liveCatalog) FilterOptions(r *catalog.Reader, dl wait.Deadline, sc owner.Scope) (store.FilterOptions, error) {
	return read(r, dl, browser.FilterOptions(sc))
}

func (liveCatalog) FocalLengths(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, repository *string) ([]store.FocalLength, error) {
	return read(r, dl, stats.FocalLengths(sc, repository))
}

func (liveCatalog) CameraLenses(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, repository *string, limit int64) ([]store.CameraLens, error) {
	return read(r, dl, stats.CameraLenses(sc, repository, limit))
}

func (liveCatalog) Hourly(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, repository *string) ([]store.TimeBucket, error) {
	return read(r, dl, stats.Hourly(sc, repository))
}

func (liveCatalog) Monthly(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, repository *string) ([]store.TimeBucket, error) {
	return read(r, dl, stats.Monthly(sc, repository))
}

func (liveCatalog) DailyActivity(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, repository *string, start, end time.Time) ([]store.DayActivity, error) {
	return read(r, dl, stats.DailyActivity(sc, repository, start, end))
}

func (liveCatalog) AvailableYears(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, repository *string) ([]browse.YearCount, error) {
	return read(r, dl, stats.AvailableYears(sc, repository))
}

// Config is what New needs.
type Config struct {
	Catalog Catalog
}

// Service is the browse unit's operations.
type Service struct {
	cfg      Config
	semantic *cell.Cell[Semantic]
}

// New returns the service.
func New(cfg Config) *Service { return &Service{cfg: cfg, semantic: cell.New[Semantic](nil)} }

// Semantic answers the semantic list of a request whose scopes resolve already
// queried (resolve's params and asset set, the Event's and the place's): the
// page, its totals and nothing else. The ranking is the search unit's.
type Semantic interface {
	List(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, p browse.Params, assets []id.ID) (store.ItemsPage, error)
}

// ErrSemantic is a registration the service refuses: none, or a second one.
var ErrSemantic = errors.New("browse: the semantic registration is refused")

// RegisterSemantic keeps x for the semantic list. A build without the search
// unit never calls it, and the list answers the empty page. nil, or a second
// registration, is refused.
func (s *Service) RegisterSemantic(x Semantic) error {
	if x == nil {
		return fmt.Errorf("%w: nil", ErrSemantic)
	}
	if !cell.Do(s.semantic, func(c *Semantic) bool {
		if *c != nil {
			return false
		}
		*c = x
		return true
	}) {
		return fmt.Errorf("%w: already registered", ErrSemantic)
	}
	return nil
}

func (s *Service) semanticList() Semantic {
	return cell.Do(s.semantic, func(c *Semantic) Semantic { return *c })
}

func bad(err error) error { return problem.Refuse(problem.AboutBadRequest, err) }

// refuse maps a refusal of the model to its Problem; any other error is
// returned as it is (the router answers it about/internal-server-error).
func refuse(err error) error {
	if errors.Is(err, browse.ErrInvalid) {
		return bad(err)
	}
	return err
}

// Repository is an optional Repository id as a request carries it: the empty
// string is none, anything else a UUID in its canonical text. The text is not
// trimmed: a blank or padded value is not a UUID, and is refused
// about/bad-request.
func Repository(raw string) (*string, error) {
	if raw == "" {
		return nil, nil
	}
	v, err := id.Parse(raw)
	if err != nil {
		return nil, bad(fmt.Errorf("invalid repository ID: %w", err))
	}
	s := v.String()
	return &s, nil
}

// effectiveScope is the scope a query that names an owner reads in: an Of
// scope is its user's whatever the request names, Everyone is the owner the
// request names, if any (legacy: assetquery.ScopeToOwner).
func effectiveScope(sc owner.Scope, p browse.Params) owner.Scope {
	if _, one := sc.User(); one || p.Owner == nil || !sc.IsEveryone() {
		return sc
	}
	return owner.Of(owner.UserID(*p.Owner))
}

// ListResult is a page of the gallery and the stack mode it was made in.
type ListResult struct {
	Page      store.ItemsPage
	StackMode string
}

// resolved is the request after its scopes are resolved: the parameters and
// the asset set the media items are limited to. The set is nil when the
// request names no Event, place or region of the map of meaning, and non-nil,
// possibly empty, when it names one (amendment 544; legacy:
// assets/service.go:1158-1186, place_scope.go:79-99). An empty set matches
// nothing.
type resolved struct {
	params browse.Params
	assets []id.ID
}

// resolve is what both the list and the timeline do before they read: the
// Event scope, the place scope, the region, the stack mode and the contradictions, in the
// old order (legacy: applyEventScope, applyPlaceScope, normalizeStackMode,
// validateBrowseFilter).
func (s *Service) resolve(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, req browse.Request) (resolved, error) {
	p, err := browse.Plan(req)
	if err != nil {
		return resolved{}, refuse(err)
	}
	var out resolved
	es := effectiveScope(sc, p)
	if p.Event != nil && strings.TrimSpace(*p.Event) != "" {
		// An Event is an owner's: a query that names no owner has none to read it
		// in (browse/event-filter-no-owner, 400).
		if es.IsEveryone() {
			return resolved{}, problem.Refuse(problem.BrowseEventFilterNoOwner, browse.ErrEventNoOwner)
		}
		// The Event's Assets are a membership filter under the request's sort; the
		// old snapshot order ordered nothing (DESIGN 6.3).
		events, err := s.cfg.Catalog.EventAssets(r, dl, es, *p.Event)
		if err != nil {
			return resolved{}, fmt.Errorf("resolve event scope: %w", err)
		}
		out.assets = named(events)
	}
	if p.PlaceKey != nil && strings.TrimSpace(*p.PlaceKey) != "" {
		repository, err := Repository(deref(p.Repository))
		if err != nil {
			return resolved{}, err
		}
		key, err := place.DecodeKey(*p.PlaceKey)
		if err != nil {
			return resolved{}, bad(err)
		}
		placed, err := s.cfg.Catalog.PlaceAssets(r, dl, es, repository, key)
		if err != nil {
			return resolved{}, fmt.Errorf("resolve place scope: %w", err)
		}
		// With an Event, the Event's ids the place also holds, however few,
		// never the place's set in place of an empty Event's (amendment 544).
		if out.assets == nil {
			out.assets = named(placed)
		} else {
			out.assets = intersect(out.assets, placed)
		}
	}
	if p.Region != nil && strings.TrimSpace(*p.Region) != "" {
		of, err := s.cfg.Catalog.RegionAssets(r, dl, es, *p.Region)
		if err != nil {
			return resolved{}, fmt.Errorf("resolve region scope: %w", err)
		}
		if out.assets == nil {
			out.assets = named(of)
		} else {
			out.assets = intersect(out.assets, of)
		}
	}
	p.StackMode = browse.NormalizeStackMode(p.StackMode)
	if err := p.CheckCombination(); err != nil {
		return resolved{}, refuse(err)
	}
	repository, err := Repository(deref(p.Repository))
	if err != nil {
		return resolved{}, err
	}
	p.Repository = repository
	out.params = p
	return out, nil
}

// named is the set of a named Event, place or region: non-nil even when it holds no
// Asset (amendment 544).
func named(ids []id.ID) []id.ID {
	if ids == nil {
		return []id.ID{}
	}
	return ids
}

// intersect is the ids of a that b also holds, in the order of a: non-nil,
// possibly empty, since both sets were named (amendment 544).
func intersect(a, b []id.ID) []id.ID {
	in := make(map[id.ID]struct{}, len(b))
	for _, v := range b {
		in[v] = struct{}{}
	}
	out := make([]id.ID, 0, len(a))
	for _, v := range a {
		if _, ok := in[v]; ok {
			out = append(out, v)
		}
	}
	return out
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// List answers POST /api/v1/assets/list: the gallery page of the request in the
// scope, with its counts. A semantic search with a query is the registered
// Semantic's (search-svc); with none registered it finds no candidate, which is
// what the old server answered with no inference node (judge scenario
// browse-list-filters, "query semantic without inference node").
func (s *Service) List(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, req browse.Request) (ListResult, error) {
	res, err := s.resolve(r, dl, sc, req)
	if err != nil {
		return ListResult{}, err
	}
	if res.params.SearchType == browse.SearchSemantic && strings.TrimSpace(res.params.Query) != "" {
		if x := s.semanticList(); x != nil {
			page, err := x.List(r, dl, sc, res.params, res.assets)
			if err != nil {
				return ListResult{}, err
			}
			return ListResult{Page: page, StackMode: res.params.StackMode}, nil
		}
		return ListResult{Page: store.ItemsPage{Items: []store.Item{}}, StackMode: res.params.StackMode}, nil
	}
	page, err := s.cfg.Catalog.Items(r, dl, sc, res.params, res.assets)
	if err != nil {
		return ListResult{}, err
	}
	return ListResult{Page: page, StackMode: res.params.StackMode}, nil
}

// Timeline answers POST /api/v1/assets/timeline: the months of the gallery the
// same request lists, each with the offset of its first row. The query is a
// filename query whatever the search type says (legacy: QueryTimelineBuckets).
func (s *Service) Timeline(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, req browse.Request) (browse.Timeline, error) {
	res, err := s.resolve(r, dl, sc, req)
	if err != nil {
		return browse.Timeline{}, err
	}
	rows, err := s.cfg.Catalog.Timeline(r, dl, sc, res.params, res.assets)
	if err != nil {
		return browse.Timeline{}, fmt.Errorf("query timeline timestamps: %w", err)
	}
	return browse.BucketTimeline(rows, res.params.SortBy, res.params.ViewerTimezone), nil
}

// FeaturedInput is what the featured route asks: how many to pick, from how many
// candidates, from how many days back, with which seed and in which Repository.
type FeaturedInput struct {
	Count          int
	CandidateLimit int
	Days           int
	Seed           string
	Repository     string
}

// Featured is the photos picked and what was picked from.
type Featured struct {
	Assets         []assetstore.Asset
	CandidateCount int
	Seed           string
	GeneratedAt    time.Time
}

// Featured answers GET /api/v1/assets/featured: the newest photos of the last
// days, a fixed number of them, and a seeded weighted pick among them (legacy:
// the featured handler). A blank seed is the date of now in UTC.
func (s *Service) Featured(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, in FeaturedInput, now time.Time) (Featured, error) {
	now = now.UTC()
	seed := strings.TrimSpace(in.Seed)
	if seed == "" {
		seed = now.Format("2006-01-02")
	}
	repository, err := Repository(in.Repository)
	if err != nil {
		return Featured{}, err
	}
	photo := "PHOTO"
	p := browse.Params{SearchType: browse.SearchFilename, Repository: repository, AssetType: &photo, Limit: in.CandidateLimit}
	if in.Days > 0 {
		from := now.AddDate(0, 0, -in.Days)
		p.DateFrom = &from
	}
	items, err := s.cfg.Catalog.Media(r, dl, sc, p)
	if err != nil {
		return Featured{}, err
	}
	byID := make(map[id.ID]assetstore.Asset, len(items))
	photos := make([]browse.Photo, 0, len(items))
	for _, it := range items {
		a := it.Primary
		byID[a.ID] = a
		photos = append(photos, browse.Photo{
			ID: a.ID, Type: string(a.Type), Width: a.Width, Height: a.Height, Rating: a.Rating, Liked: a.Liked,
			TakenTime: a.TakenTime, UploadTime: a.UploadTime, Latitude: a.GPSLatitude, Longitude: a.GPSLongitude, Specific: a.SpecificMetadata,
		})
	}
	picked := browse.SelectFeatured(photos, browse.FeaturedOptions{Count: in.Count, Seed: seed, Now: now})
	out := Featured{Assets: make([]assetstore.Asset, 0, len(picked)), CandidateCount: len(byID), Seed: seed, GeneratedAt: now}
	for _, pid := range picked {
		out.Assets = append(out.Assets, byID[pid])
	}
	return out, nil
}

// signedIn refuses the rated and liked reads of nobody (legacy:
// RequirePrincipal); the scope they read in is the request's own (DESIGN 9.2,
// INV-07).
func signedIn(who asset.Caller) error {
	if !who.Signed {
		return problem.Refuse(problem.AuthAuthenticationRequired, errors.New("user not found in context"))
	}
	return nil
}

// Rated answers GET /api/v1/assets/rating/{rating}: the caller's active Assets
// with the rating, newest upload first, in the scope the request reads in.
// limit and offset are the page, clamped.
func (s *Service) Rated(r *catalog.Reader, dl wait.Deadline, who asset.Caller, sc owner.Scope, rating int64, limit, offset int) ([]assetstore.Asset, error) {
	if err := signedIn(who); err != nil {
		return nil, err
	}
	return s.cfg.Catalog.Rated(r, dl, sc, rating, limit, offset)
}

// Liked answers GET /api/v1/assets/liked.
func (s *Service) Liked(r *catalog.Reader, dl wait.Deadline, who asset.Caller, sc owner.Scope, limit, offset int) ([]assetstore.Asset, error) {
	if err := signedIn(who); err != nil {
		return nil, err
	}
	return s.cfg.Catalog.Liked(r, dl, sc, limit, offset)
}

// MapPoints answers GET /api/v1/assets/map-points: a page of located photos
// inside the viewport, which is checked first.
func (s *Service) MapPoints(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, q store.MapQuery) (store.MapPage, error) {
	if err := q.View.Validate(); err != nil {
		return store.MapPage{}, refuse(err)
	}
	return s.cfg.Catalog.MapPoints(r, dl, sc, q)
}

// TagSummaries answers GET /api/v1/assets/tag-summaries. The source and the text
// are trimmed, and blank is none.
func (s *Service) TagSummaries(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, q store.TagQuery) ([]store.TagSummary, error) {
	q.Source, q.Text = trimmed(q.Source), trimmed(q.Text)
	return s.cfg.Catalog.TagSummaries(r, dl, sc, q)
}

func trimmed(s *string) *string {
	if s == nil {
		return nil
	}
	v := strings.TrimSpace(*s)
	if v == "" {
		return nil
	}
	return &v
}

// Folders answers GET /api/v1/assets/folders: the child folders of a path, which
// is normalized first.
func (s *Service) Folders(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, repository *string, parent string) (string, []store.Folder, error) {
	parent = browse.NormalizeFolderPath(parent)
	out, err := s.cfg.Catalog.Folders(r, dl, sc, repository, parent)
	return parent, out, err
}

// FolderSummary answers GET /api/v1/assets/folders/summary: one folder of one
// Repository, which the route requires.
func (s *Service) FolderSummary(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, repository, path string) (store.Folder, error) {
	repo, err := id.Parse(strings.TrimSpace(repository))
	if err != nil {
		return store.Folder{}, fmt.Errorf("invalid repository ID: %w", err)
	}
	return s.cfg.Catalog.FolderSummary(r, dl, sc, repo, browse.NormalizeFolderPath(path))
}

// FilterOptions answers GET /api/v1/assets/filter-options.
func (s *Service) FilterOptions(r *catalog.Reader, dl wait.Deadline, sc owner.Scope) (store.FilterOptions, error) {
	return s.cfg.Catalog.FilterOptions(r, dl, sc)
}
