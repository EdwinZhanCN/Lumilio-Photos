// Package browse is the pure domain of the browse unit: how a list, timeline
// or collection request becomes the one parameter set the catalog queries
// take, the pagination rules of each route, the deterministic selection of
// featured photos, the monthly timeline buckets, the folder paths and the date
// range of the activity heatmap. It touches no file and no database; the reads
// are internal/browse/store (legacy: server/internal/api/assetquery,
// server/internal/assets/browse.go, timeline.go, featured.go).
package browse

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// ErrInvalid is a request value the old validators refused; the edge answers
// about/bad-request (legacy: assetquery.Validate*, browseFilterFromDTO).
var ErrInvalid = errors.New("browse: invalid request")

// ErrEventNoOwner is an Event-filtered list or timeline that names no owner: an
// Everyone scope without filter.owner_id. The old Event resolver's own text;
// it reaches the log only (legacy: event.ErrNotFound, assets/service.go:1158).
// Since amendment 567 no route hands the ops function that scope with an Event
// (an anonymous caller is refused first, an administrator's Event filter is
// read in owner.Of); the refusal stays as its guard.
var ErrEventNoOwner = errors.New("event not found")

func invalidf(format string, args ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrInvalid}, args...)...)
}

// The search types of a list request.
const (
	SearchFilename = "filename"
	SearchSemantic = "semantic"
)

// The sort orders of a list request.
const (
	SortRecentlyAdded = "recently_added"
	SortDateCaptured  = "date_captured"
)

// The stack modes of a list request.
const (
	StackCollapsed = "collapsed"
	StackExpanded  = "expanded"
)

// The media composition filters (media_item.composition).
const (
	CompositionContainsRAW = "contains_raw"
	CompositionJPEGRAW     = "jpeg_raw"
	CompositionRAWUnpaired = "raw_unpaired"
	CompositionNoRAW       = "no_raw"
	CompositionLivePhoto   = "live_photo"
)

// The stack membership filters (stack.membership).
const (
	MembershipStacked   = "stacked"
	MembershipUnstacked = "unstacked"
)

// Default and largest page of a list request.
const (
	DefaultLimit = 20
	MaxListLimit = 100
)

// NormalizePagination is the page of a list or timeline-less browse request: a
// limit outside 1 to 100 is 20 and a negative offset 0 (legacy:
// assetquery.NormalizePagination).
func NormalizePagination(limit, offset int) (int, int) {
	if limit <= 0 || limit > MaxListLimit {
		limit = DefaultLimit
	}
	if offset < 0 {
		offset = 0
	}
	return limit, offset
}

// ClampPage is the page of the liked and rated reads: a limit not above zero is
// 20 (there is no upper bound) and a negative offset 0 (legacy: PageInput.page).
func ClampPage(limit, offset int) (int, int) {
	if limit <= 0 {
		limit = DefaultLimit
	}
	if offset < 0 {
		offset = 0
	}
	return limit, offset
}

// ValidateSearchType accepts an empty, filename or semantic search type.
func ValidateSearchType(searchType string) error {
	if searchType == "" || searchType == SearchFilename || searchType == SearchSemantic {
		return nil
	}
	return invalidf("invalid search type")
}

// ValidateSortBy accepts an empty, recently_added or date_captured order, in
// any case.
func ValidateSortBy(sortBy string) error {
	switch strings.ToLower(strings.TrimSpace(sortBy)) {
	case "", SortRecentlyAdded, SortDateCaptured:
		return nil
	}
	return invalidf("invalid sort_by")
}

// ValidateStackMode accepts an empty, collapsed or expanded stack mode, in any
// case.
func ValidateStackMode(mode string) error {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "", StackCollapsed, StackExpanded:
		return nil
	}
	return invalidf("invalid stack mode")
}

// NormalizeSortBy is the order the queries use: any value but recently_added
// sorts by capture date (legacy: normalizeAssetQuerySortBy).
func NormalizeSortBy(sortBy string) string {
	if strings.ToLower(strings.TrimSpace(sortBy)) == SortRecentlyAdded {
		return SortRecentlyAdded
	}
	return SortDateCaptured
}

// NormalizeStackMode maps client input to collapsed or expanded; anything
// unknown collapses (legacy: normalizeStackMode).
func NormalizeStackMode(mode string) string {
	if strings.TrimSpace(mode) == StackExpanded {
		return StackExpanded
	}
	return StackCollapsed
}

// NormalizeFilenameOperator is the operator the filename filter uses; an
// unknown one is contains.
func NormalizeFilenameOperator(operator string) string {
	switch strings.ToLower(strings.TrimSpace(operator)) {
	case "matches":
		return "matches"
	case "starts_with", "startswith":
		return "starts_with"
	case "ends_with", "endswith":
		return "ends_with"
	}
	return "contains"
}

// DateRange is the date filter of a request; a bound may be a day.
type DateRange struct {
	From, To                 *time.Time
	FromDateOnly, ToDateOnly bool
}

// Filename is the filename filter of a request.
type Filename struct{ Value, Operator string }

// BBox is the location filter of a request.
type BBox struct{ North, South, East, West float64 }

// Filter is the filter block of a list or timeline request, as decoded: no
// value is checked beyond its type.
type Filter struct {
	RepositoryID    *string
	EventID         *string
	AlbumID         *int64
	Type            *string
	Types           []string
	OwnerID         *int64
	Composition     *string
	StackMembership *string
	StackKinds      []string
	Rating          *int64
	Liked           *bool
	Filename        *Filename
	Date            *DateRange
	LifecycleState  *string
	CameraModel     *string
	Lens            *string
	Location        *BBox
	PlaceKey        *string
	TagName         *string
	TagSource       *string
	TagNames        []string
	PersonID        *int64
	RegionID        *string
	FolderPath      *string
	FolderRecursive *bool
}

// Request is a list or timeline request after decoding.
type Request struct {
	Query          string
	SearchType     string
	Filter         Filter
	SortBy         string
	ViewerTimezone string
	StackMode      string
	// Limit and Offset are the list's page, already normalized; a timeline
	// has none.
	Limit, Offset int
}

// Params is everything the unified media-item queries take. Nil is "no filter".
type Params struct {
	Query                    string
	SearchType               string
	ViewerTimezone           string
	Repository               *string
	Event                    *string
	Person                   *int64
	Region                   *string
	AssetType                *string
	AssetTypes               []string
	Owner                    *int64
	Album                    *int64
	FilenameValue            *string
	FilenameOperator         *string
	DateFrom, DateTo         *time.Time
	Composition              string
	StackMembership          string
	StackKinds               []string
	Lifecycle                *string
	Rating                   *int64
	Liked                    *bool
	CameraModel              *string
	LensModel                *string
	TagName                  *string
	TagSource                *string
	TagNames                 []string
	FolderPath               *string
	FolderRecursive          *bool
	North, South, East, West *float64
	PlaceKey                 *string
	SortBy                   string
	StackMode                string
	Limit, Offset            int
}

// Plan validates a request and builds its parameters, in the old order: the
// search type, the sort and the stack mode, then the filter blocks (legacy:
// validateBrowse, assetquery.Build). An empty search type is filename.
func Plan(req Request) (Params, error) {
	if err := ValidateSearchType(req.SearchType); err != nil {
		return Params{}, err
	}
	if err := ValidateSortBy(req.SortBy); err != nil {
		return Params{}, err
	}
	if err := ValidateStackMode(req.StackMode); err != nil {
		return Params{}, err
	}
	searchType := req.SearchType
	if searchType == "" {
		searchType = SearchFilename
	}
	f := req.Filter
	composition, membership, kinds, err := planFilter(f)
	if err != nil {
		return Params{}, err
	}
	p := Params{
		Query: req.Query, SearchType: searchType, ViewerTimezone: req.ViewerTimezone,
		Repository: f.RepositoryID, Event: f.EventID, Person: f.PersonID, Region: f.RegionID,
		AssetType: f.Type, AssetTypes: f.Types, Owner: f.OwnerID, Album: f.AlbumID,
		Composition: composition, StackMembership: membership, StackKinds: kinds,
		Lifecycle: f.LifecycleState, Rating: f.Rating, Liked: f.Liked,
		CameraModel: f.CameraModel, LensModel: f.Lens, TagName: f.TagName, TagSource: f.TagSource,
		TagNames: f.TagNames, FolderRecursive: f.FolderRecursive, PlaceKey: f.PlaceKey,
		SortBy: NormalizeSortBy(req.SortBy), StackMode: strings.ToLower(strings.TrimSpace(req.StackMode)),
		Limit: req.Limit, Offset: req.Offset,
	}
	if f.Date != nil {
		p.DateFrom, p.DateTo = resolveDates(*f.Date, req.ViewerTimezone)
	}
	if f.Filename != nil && strings.TrimSpace(f.Filename.Value) != "" {
		v, op := strings.TrimSpace(f.Filename.Value), NormalizeFilenameOperator(f.Filename.Operator)
		p.FilenameValue, p.FilenameOperator = &v, &op
	}
	if f.Location != nil {
		n, s, e, w := f.Location.North, f.Location.South, f.Location.East, f.Location.West
		p.North, p.South, p.East, p.West = &n, &s, &e, &w
	}
	if f.FolderPath != nil {
		n := NormalizeFolderPath(*f.FolderPath)
		p.FolderPath = &n
	}
	return p, nil
}

// planFilter checks the media-item and stack blocks: unknown values are
// refused, empty kinds are none, and unstacked with kinds is contradictory.
func planFilter(f Filter) (composition, membership string, kinds []string, err error) {
	if c := f.Composition; c != nil {
		switch *c {
		case CompositionContainsRAW, CompositionJPEGRAW, CompositionRAWUnpaired, CompositionNoRAW, CompositionLivePhoto:
			composition = *c
		default:
			return "", "", nil, invalidf("unknown media_item.composition: %q", *c)
		}
	}
	if m := f.StackMembership; m != nil {
		switch *m {
		case MembershipStacked, MembershipUnstacked:
			membership = *m
		default:
			return "", "", nil, invalidf("unknown stack.membership: %q", *m)
		}
	}
	for _, k := range f.StackKinds {
		k = strings.ToLower(strings.TrimSpace(k))
		if k == "" {
			continue
		}
		if k != "burst" && k != "manual" {
			return "", "", nil, invalidf("unknown stack.kinds value: %q", k)
		}
		kinds = append(kinds, k)
	}
	if membership == MembershipUnstacked && len(kinds) > 0 {
		return "", "", nil, invalidf("stack.membership=unstacked excludes stack.kinds")
	}
	return composition, membership, kinds, nil
}

// ErrFilterCombination is the contradiction the service re-checks after the
// filters are resolved (legacy: ErrInvalidBrowseFilter).
var ErrFilterCombination = fmt.Errorf("%w: invalid browse filter combination", ErrInvalid)

// CheckCombination refuses unstacked with kinds.
func (p Params) CheckCombination() error {
	if p.StackMembership == MembershipUnstacked && len(p.StackKinds) > 0 {
		return fmt.Errorf("%w: stack.membership=unstacked excludes stack.kinds", ErrFilterCombination)
	}
	return nil
}

// ViewerLocation is the zone a viewer's dates are read in: UTC for none or an
// unknown name.
func ViewerLocation(name string) *time.Location {
	name = strings.TrimSpace(name)
	if name == "" {
		return time.UTC
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return time.UTC
	}
	return loc
}

// resolveDates places a day bound in the viewer's zone: a day "from" starts at
// its midnight and, with no "to", the same day ends it; a day "to" ends at its
// last nanosecond. An instant stays exact.
func resolveDates(d DateRange, viewerTimezone string) (from, to *time.Time) {
	from, to = d.From, d.To
	loc := ViewerLocation(viewerTimezone)
	endOfDay := func(t time.Time) time.Time {
		return time.Date(t.Year(), t.Month(), t.Day(), 23, 59, 59, int(time.Second-time.Nanosecond), loc)
	}
	if from != nil && d.FromDateOnly {
		start := time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, loc)
		from = &start
	}
	if from != nil && to == nil && d.FromDateOnly {
		end := endOfDay(*from)
		to = &end
	} else if to != nil && d.ToDateOnly {
		end := endOfDay(*to)
		to = &end
	}
	return from, to
}
