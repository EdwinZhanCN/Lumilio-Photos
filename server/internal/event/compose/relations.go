package compose

// The reads and writes of event-svc's routes (DESIGN 6.3 rule B, amendments
// 301, 478): each reads the event rows beside media items and Assets of
// asset-core, faces of people-core, album memberships of album (through
// event/relations, amendment 548) and occurrences of storage in one snapshot,
// and the corrections and the Event share write through event/store and
// share/compose in one transaction. The
// cells of event-status are event/store's: Events.Resolve steps read and share,
// Events.Patch patch-user-state, and Merge, Split, AddMembers and RemoveMember
// their own (sweep event-svc).

import (
	"errors"
	"fmt"
	"strconv"

	"lumilio.dev/server/internal/event"
	"lumilio.dev/server/internal/event/relations"
	eventstore "lumilio.dev/server/internal/event/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/share"
	sharecompose "lumilio.dev/server/internal/share/compose"
	sharestore "lumilio.dev/server/internal/share/store"
)

// EventID reads an event id of a route as the old routes compared it: the
// text as sent against the stored lower-case form, so only that form names an
// event (legacy: every statement binds the path text). Anything else is the
// zero id, which names no event: the store answers it as Absent.
func EventID(raw string) id.ID {
	v, err := id.Parse(raw)
	if err != nil || v.String() != raw {
		return id.ID{}
	}
	return v
}

// Summary is an Event as the routes answer it (legacy: event.Summary,
// resolver.go:14-30). Times are the stored microseconds.
type Summary struct {
	Event id.ID
	// RedirectedFrom is the redirected id that was asked for; zero for none.
	RedirectedFrom id.ID
	Start, End     int64
	Timezone       *string
	TitleOverride  *string
	// CoverOverride is the user's cover when it is a member of kind photo,
	// video or live_photo, else "" (legacy: resolver.go:166).
	CoverOverride string
	// Cover and CoverAsset are the cover member and its representative Asset;
	// "" for none.
	Cover, CoverAsset string
	Hidden            bool
	// MediaCount is the members of kind photo, video or live_photo (in the
	// Repository, for a projected summary); DisplayableCount those with an
	// active representative Asset.
	MediaCount, DisplayableCount int
	// Canonical is the owner-wide MediaCount; Projected the MediaCount the
	// summary answers (legacy: resolver.go:213-214, :118).
	Canonical, Projected int
	// Frames are the Assets of the contact sheet, the cover first (Frames);
	// Places the names of up to three places the members were taken at, the
	// most photographed first.
	Frames, Places []string
}

// Member is one member of kind photo, video or live_photo with its
// representative Asset, "" when it has no active one (legacy: member_assets,
// resolver.go:146-167).
type Member struct {
	Position int64
	Media    string
	Asset    string
}

// Cover picks the cover of members (in position order) the way the old
// resolver ordered them: among the members with a representative Asset, the
// first ranked by rank, then position order (legacy: resolver.go:173-192,
// :86-93). It answers "" for none.
func Cover(members []Member, rank func(media string) int) (media, asset string) {
	best := -1
	for i, m := range members {
		if m.Asset == "" {
			continue
		}
		if best < 0 || rank(m.Media) < rank(members[best].Media) {
			best = i
		}
	}
	if best < 0 {
		return "", ""
	}
	return members[best].Media, members[best].Asset
}

// Summarize is the summary of an active event from its row and its members in
// position order; ok is false when it has no member, which the old resolver
// did not answer (HAVING count > 0, resolver.go:217).
func Summarize(row ActiveRow, members []Member) (Summary, bool) {
	if len(members) == 0 {
		return Summary{}, false
	}
	s := Summary{
		Event: row.Event, Start: row.Start, End: row.End, Timezone: row.Timezone,
		TitleOverride: row.TitleOverride, Hidden: row.Hidden, MediaCount: len(members),
		Canonical: len(members), Projected: len(members),
	}
	for _, m := range members {
		if m.Media == row.CoverOverride {
			s.CoverOverride = m.Media
		}
		if m.Asset != "" {
			s.DisplayableCount++
		}
	}
	s.Cover, s.CoverAsset = Cover(members, func(media string) int {
		switch {
		case row.CoverOverride != "" && media == row.CoverOverride:
			return 0
		case row.GeneratedCover != "" && media == row.GeneratedCover:
			return 1
		}
		return 2
	})
	return s, true
}

// Project is a summary narrowed to its members in a Repository (legacy:
// ProjectToRepository, resolver.go:52-123): the counts and the cover are of
// those members, the summary's cover first. ok is false when it has none.
func Project(s Summary, inRepository []Member) (Summary, bool) {
	preferred := s.Cover
	s.Cover, s.CoverAsset = Cover(inRepository, func(media string) int {
		if preferred != "" && media == preferred {
			return 0
		}
		return 1
	})
	s.MediaCount, s.Projected, s.DisplayableCount = len(inRepository), len(inRepository), 0
	for _, m := range inRepository {
		if m.Asset != "" {
			s.DisplayableCount++
		}
	}
	return s, s.MediaCount > 0
}

// ActiveRow is the row of an active event as a summary needs it.
type ActiveRow struct {
	Event                         id.ID
	Start, End                    int64
	Timezone, TitleOverride       *string
	Hidden                        bool
	GeneratedCover, CoverOverride string
}

func activeRow(q db.Query, user owner.UserID, ev id.ID) (ActiveRow, bool, error) {
	r, err := activeEvent(q, activeEventParams{EventID: ev.String(), OwnerID: int64(user)})
	if errors.Is(err, db.ErrNoRows) {
		return ActiveRow{}, false, nil
	}
	if err != nil {
		return ActiveRow{}, false, err
	}
	row := ActiveRow{
		Event: ev, Start: r.StartAt, End: r.EndAt, Timezone: r.Timezone, TitleOverride: r.TitleOverride,
		Hidden: r.IsHidden != 0,
	}
	if r.GeneratedCoverMediaItemID != nil {
		row.GeneratedCover = *r.GeneratedCoverMediaItemID
	}
	if r.CoverOverrideMediaItemID != nil {
		row.CoverOverride = *r.CoverOverrideMediaItemID
	}
	return row, true, nil
}

// orderedMembers lists the members held under the id as sent (or its
// redirect's target), in the Repository when repository (its canonical form)
// is not "".
func orderedMembers(q db.Query, user owner.UserID, ev string, repository string) ([]Member, error) {
	var out []Member
	if repository == "" {
		rows, err := orderedEventAssets(q, orderedEventAssetsParams{OwnerID: int64(user), EventID: ev})
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			out = append(out, member(r.Position, r.MediaItemID, r.AssetID))
		}
		return out, nil
	}
	rows, err := orderedEventAssetsInRepository(q, orderedEventAssetsInRepositoryParams{
		OwnerID: int64(user), RepositoryID: repository, EventID: ev,
	})
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		out = append(out, member(r.Position, r.MediaItemID, r.AssetID))
	}
	return out, nil
}

func member(position int64, media string, asset *string) Member {
	m := Member{Position: position, Media: media}
	if asset != nil {
		m.Asset = *asset
	}
	return m
}

// summary reads the summary of an active event that resolved from; ok is
// false when the event is not active or has no displayable member.
func summary(q db.Query, user owner.UserID, ev, from id.ID) (Summary, bool, error) {
	row, found, err := activeRow(q, user, ev)
	if err != nil || !found {
		return Summary{}, false, err
	}
	members, err := orderedMembers(q, user, ev.String(), "")
	if err != nil {
		return Summary{}, false, err
	}
	s, ok := Summarize(row, members)
	s.RedirectedFrom = from
	return s, ok, nil
}

// project narrows s to the Repository; ok false is the old ErrNotFound.
func project(q db.Query, user owner.UserID, s Summary, repository string) (Summary, bool, error) {
	members, err := orderedMembers(q, user, s.Event.String(), repository)
	if err != nil {
		return Summary{}, false, err
	}
	p, ok := Project(s, members)
	return p, ok, nil
}

// pending is the owner's pending rebuild (legacy: PendingRebuild,
// commands.go:266-276): no owner row is not pending, and neither is a state
// that cannot be read. The old route swallowed that error and answered the
// Event, so the read's error is dropped here too: it neither fails a read nor
// rolls back a write the old server committed.
func pending(q db.Query, scope owner.Scope, user owner.UserID) bool {
	st, err := eventstore.OwnerState{}.Get(scope, user)(q)
	if err != nil || st == nil {
		return false
	}
	return st.Pending()
}

// Detail is GET /events/{id}: the summary and whether a rebuild is pending.
type Detail struct {
	Summary
	Pending bool
}

// Read is GET /events/{id} (legacy: events.go:281-312): the id is resolved,
// stepping read of event-status (its refusals in the old order: the 404 of an
// unresolved id, then a repository_id that is not a UUID, 400, then one in
// which the Event holds no displayable member, 404; amendment 545), and the
// Event is answered, narrowed to the Repository when one is named.
func Read(scope owner.Scope, user owner.UserID, ev id.ID, repository string) db.Read[Detail] {
	return func(q db.Query) (Detail, error) {
		if err := check(scope, user); err != nil {
			return Detail{}, err
		}
		res, err := eventstore.Events{}.Resolve(scope, user, ev, eventstore.Lookup{On: event.StatusOnRead, Repository: repository})(q)
		if err != nil {
			return Detail{}, err
		}
		s, ok, err := summary(q, user, res.Event, res.From)
		if err != nil {
			return Detail{}, err
		}
		if !ok {
			return Detail{}, fmt.Errorf("%w: event %s resolved with no summary", event.ErrNotFound, res.Event)
		}
		inside := ""
		if !res.Repository.IsZero() {
			inside = res.Repository.String()
			if s, ok, err = project(q, user, s, inside); err != nil {
				return Detail{}, err
			}
			if !ok {
				return Detail{}, fmt.Errorf("%w: event %s in repository %s", event.ErrNotFound, res.Event, res.Repository)
			}
		}
		if err := sheet(q, user, &s, inside); err != nil {
			return Detail{}, err
		}
		return Detail{Summary: s, Pending: pending(q, scope, user)}, nil
	}
}

// ListQuery is one page of GET /events after its checks.
type ListQuery struct {
	// Repository narrows the list, in its canonical form; "" is none.
	Repository    string
	IncludeHidden bool
	// AfterEvent and AfterStart continue after the cursor's event; "" is the
	// first page.
	AfterEvent string
	AfterStart int64
	// Limit is the number of events read.
	Limit int
}

// Listed is a page of events and how many the whole list has.
type Listed struct {
	Events []Summary
	Total  int64
}

// List is GET /events (legacy: ListIDs and the resolution of each id,
// events.go:158-191, commands.go:34-69): the owner's active events with a
// displayable member, newest first, each summarised (narrowed to the
// Repository when one is named). The list steps no cell (sweep event-svc).
func List(scope owner.Scope, user owner.UserID, lq ListQuery) db.Read[Listed] {
	return func(q db.Query) (Listed, error) {
		if err := check(scope, user); err != nil {
			return Listed{}, err
		}
		events, err := page(q, user, lq)
		if err != nil {
			return Listed{}, err
		}
		n, err := countEvents(q, countEventsParams{OwnerID: int64(user), IncludeHidden: flag(lq.IncludeHidden), RepositoryID: lq.Repository})
		if err != nil {
			return Listed{}, err
		}
		return Listed{Events: events, Total: n.Total}, nil
	}
}

func page(q db.Query, user owner.UserID, lq ListQuery) ([]Summary, error) {
	rows, err := listEventIDs(q, listEventIDsParams{
		OwnerID: int64(user), IncludeHidden: flag(lq.IncludeHidden), RepositoryID: lq.Repository,
		AfterEventID: lq.AfterEvent, AfterStartAt: lq.AfterStart, PageLimit: int64(lq.Limit),
	})
	if err != nil {
		return nil, err
	}
	out := make([]Summary, 0, len(rows))
	for _, r := range rows {
		ev, err := id.Parse(r.EventID)
		if err != nil {
			return nil, err
		}
		s, ok, err := summary(q, user, ev, id.ID{})
		if err != nil {
			return nil, err
		}
		if ok && lq.Repository != "" {
			if s, ok, err = project(q, user, s, lq.Repository); err != nil {
				return nil, err
			}
		}
		if !ok {
			// The old list answered the resolution's raw error (500).
			return nil, fmt.Errorf("event %s of the list: %w", ev, errListed)
		}
		if err := sheet(q, user, &s, lq.Repository); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, nil
}

// errListed is a listed event that does not resolve in the list's snapshot,
// which the list's own predicate rules out.
var errListed = errors.New("a listed event does not resolve")

func flag(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

// OrderedAsset is one entry of GET /events/{id}/assets.
type OrderedAsset struct {
	Position int64
	Media    string
	Asset    string
}

// AssetsPage is the answer of GET /events/{id}/assets: the first limit
// members with an active representative Asset, and Total, all of them (the
// old omitted_members, oddity 2).
type AssetsPage struct {
	Assets []OrderedAsset
	Total  int
}

// Page is the members with a representative Asset, the first limit of them
// (all for limit <= 0), and their number (legacy: scanOrderedAssets,
// resolver.go:303-341).
func Page(members []Member, limit int) AssetsPage {
	p := AssetsPage{Assets: []OrderedAsset{}}
	for _, m := range members {
		if m.Asset == "" {
			continue
		}
		p.Total++
		if limit <= 0 || len(p.Assets) < limit {
			p.Assets = append(p.Assets, OrderedAsset(m))
		}
	}
	return p
}

// Assets is GET /events/{id}/assets (legacy: events.go:313-343): the members
// held under the id as sent, or under its redirect's target, narrowed to the
// Repository when one is named. It resolves nothing and raises no event of
// event-status (amendment 546): an id that holds none lists nothing.
func Assets(scope owner.Scope, user owner.UserID, ev string, repository string, limit int) db.Read[AssetsPage] {
	return func(q db.Query) (AssetsPage, error) {
		if err := check(scope, user); err != nil {
			return AssetsPage{}, err
		}
		members, err := orderedMembers(q, user, ev, repository)
		if err != nil {
			return AssetsPage{}, err
		}
		return Page(members, limit), nil
	}
}

// Ref is one end of a relation.
type Ref struct{ Kind, ID string }

// Relation is one typed relation of an Event or a Person; Fact names its one
// fact and Count its value.
type Relation struct {
	From     Ref
	Relation string
	To       Ref
	Origin   string
	Fact     string
	Count    int64
}

// Relations is the answer of the relation reads; Relations is never nil.
type Relations struct {
	Relations     []Relation
	Complete      bool
	SourceVersion string
}

// The relation facts.
const (
	FactDistinctMedia = "distinct_media_items"
	FactSharedEvents  = "shared_event_count"
)

func newRelations() Relations {
	return Relations{Relations: []Relation{}, Complete: true, SourceVersion: event.AlgorithmVersion}
}

// EventRelations is GET /events/{id}/relations (legacy: ForEvent,
// relations.go:44-106): the id is resolved, stepping read of event-status,
// and the resolved Event's people, albums and location cells follow, each
// with the number of distinct members.
func EventRelations(scope owner.Scope, user owner.UserID, ev id.ID) db.Read[Relations] {
	return func(q db.Query) (Relations, error) {
		if err := check(scope, user); err != nil {
			return Relations{}, err
		}
		res, err := eventstore.Events{}.Resolve(scope, user, ev, eventstore.Lookup{On: event.StatusOnRead})(q)
		if err != nil {
			return Relations{}, err
		}
		target := res.Event.String()
		from := Ref{Kind: "event", ID: target}
		out := newRelations()
		people, err := eventPersonRelations(q, eventPersonRelationsParams{EventID: target, OwnerID: int64(user)})
		if err != nil {
			return Relations{}, fmt.Errorf("query Event person relations: %w", err)
		}
		for _, r := range people {
			out.Relations = append(out.Relations, Relation{
				From: from, Relation: "contains_person", To: Ref{Kind: "person", ID: strconv.FormatInt(r.ClusterID, 10)},
				Origin: "face_assignment", Fact: FactDistinctMedia, Count: r.MediaCount,
			})
		}
		// The album rows are one statement of event-svc's own store package,
		// in this snapshot (amendment 548).
		albums, err := relations.EventAlbums(user, target)(q)
		if err != nil {
			return Relations{}, fmt.Errorf("query Event album relations: %w", err)
		}
		for _, a := range albums {
			out.Relations = append(out.Relations, Relation{
				From: from, Relation: "represented_in", To: Ref{Kind: "album", ID: strconv.FormatInt(a.Album, 10)},
				Origin: "album_membership", Fact: FactDistinctMedia, Count: a.Media,
			})
		}
		cells, err := eventLocationRelations(q, eventLocationRelationsParams{EventID: target, OwnerID: int64(user)})
		if err != nil {
			return Relations{}, fmt.Errorf("query Event location_cell relations: %w", err)
		}
		for _, r := range cells {
			hash := ""
			if r.GPSGeohash7 != nil {
				hash = *r.GPSGeohash7
			}
			out.Relations = append(out.Relations, Relation{
				From: from, Relation: "occurred_at", To: Ref{Kind: "location_cell", ID: r.RepoID + ":" + hash},
				Origin: "current_gps", Fact: FactDistinctMedia, Count: r.MediaCount,
			})
		}
		return out, nil
	}
}

// PersonRelations is the relations of a Person of the owner (legacy:
// ForPerson, relations.go:108-181): the active Events in which it appears,
// newest first, then the other people it shares an active Event with. A
// person that is not the owner's is event.ErrNotFound.
func PersonRelations(scope owner.Scope, user owner.UserID, person int64) db.Read[Relations] {
	return func(q db.Query) (Relations, error) {
		if err := check(scope, user); err != nil {
			return Relations{}, err
		}
		if _, err := personOfOwner(q, personOfOwnerParams{ClusterID: person, OwnerID: int64(user)}); err != nil {
			if errors.Is(err, db.ErrNoRows) {
				return Relations{}, fmt.Errorf("%w: person %d", event.ErrNotFound, person)
			}
			return Relations{}, fmt.Errorf("resolve Person: %w", err)
		}
		from := Ref{Kind: "person", ID: strconv.FormatInt(person, 10)}
		out := newRelations()
		evs, err := personEvents(q, personEventsParams{ClusterID: person, OwnerID: int64(user)})
		if err != nil {
			return Relations{}, fmt.Errorf("query Person Events: %w", err)
		}
		for _, r := range evs {
			out.Relations = append(out.Relations, Relation{
				From: from, Relation: "appears_in", To: Ref{Kind: "event", ID: r.EventID},
				Origin: "face_assignment", Fact: FactDistinctMedia, Count: r.MediaCount,
			})
		}
		peers, err := personCoOccurrences(q, personCoOccurrencesParams{ClusterID: person, OwnerID: int64(user)})
		if err != nil {
			return Relations{}, fmt.Errorf("query Person co-occurrences: %w", err)
		}
		for _, r := range peers {
			out.Relations = append(out.Relations, Relation{
				From: from, Relation: "co_occurs_with", To: Ref{Kind: "person", ID: strconv.FormatInt(r.ClusterID, 10)},
				Origin: "shared_event", Fact: FactSharedEvents, Count: r.EventCount,
			})
		}
		return out, nil
	}
}

// ---- writes ----

// Mutation is what a correction answers: the Event read back in its
// transaction, as the old route resolved it after the commit (legacy:
// service.go:868, :956, :998, :1098, events.go:413-417). Found is false when
// that resolution misses: the write stands and the route answers 404, as the
// old one did after its commit. Pending is read by Patch only: merge, split,
// add and remove answered pending whatever the owner's state (legacy:
// events.go:568-570), so they do not read it.
type Mutation struct {
	Event   Summary
	Found   bool
	Pending bool
}

// readBack resolves ev in the transaction as GET /events/{id} would.
func readBack(tx db.Tx, scope owner.Scope, user owner.UserID, ev id.ID) (Mutation, error) {
	var m Mutation
	res, err := eventstore.Events{}.Resolve(scope, user, ev, eventstore.Lookup{On: event.StatusOnRead})(tx)
	switch {
	case errors.Is(err, event.ErrNotFound):
	case err != nil:
		return Mutation{}, err
	default:
		if m.Event, m.Found, err = summary(tx, user, res.Event, res.From); err != nil {
			return Mutation{}, err
		}
		if m.Found {
			if err := sheet(tx, user, &m.Event, ""); err != nil {
				return Mutation{}, err
			}
		}
	}
	return m, nil
}

// Merge is POST /events/merge (legacy: Service.Merge, service.go:762-870):
// fewer than two ids or a survivor the list does not name, compared as sent,
// is event.ErrConstraintConflict before anything is read; then
// event/store.Events.Merge, and the survivor read back.
func Merge(scope owner.Scope, user owner.UserID, ids []string, survivor string) db.Write[Mutation] {
	return func(tx db.Tx) (Mutation, error) {
		if err := check(scope, user); err != nil {
			return Mutation{}, err
		}
		named := false
		for _, s := range ids {
			named = named || s == survivor
		}
		if len(ids) < 2 || !named {
			return Mutation{}, event.ErrConstraintConflict
		}
		evs := make([]id.ID, len(ids))
		for i, s := range ids {
			evs[i] = EventID(s)
		}
		kept, err := eventstore.Events{}.Merge(scope, user, evs, EventID(survivor))(tx)
		if err != nil {
			return Mutation{}, err
		}
		return readBack(tx, scope, user, kept)
	}
}

// Split is POST /events/{id}/split (legacy: Service.Split,
// service.go:873-957): event/store.Events.Split and the source read back.
func Split(scope owner.Scope, user owner.UserID, ev, beforeMedia string) db.Write[Mutation] {
	return func(tx db.Tx) (Mutation, error) {
		if err := check(scope, user); err != nil {
			return Mutation{}, err
		}
		src := EventID(ev)
		if _, err := (eventstore.Events{}).Split(scope, user, src, EventID(beforeMedia))(tx); err != nil {
			return Mutation{}, err
		}
		return readBack(tx, scope, user, src)
	}
}

// RemoveMember is DELETE /events/{id}/members/{mediaItemId} (legacy:
// Service.RemoveMember, service.go:960-999): event/store.Events.RemoveMember
// and the Event read back.
func RemoveMember(scope owner.Scope, user owner.UserID, ev, media string) db.Write[Mutation] {
	return func(tx db.Tx) (Mutation, error) {
		if err := check(scope, user); err != nil {
			return Mutation{}, err
		}
		e := EventID(ev)
		if _, err := (eventstore.Events{}).RemoveMember(scope, user, e, EventID(media))(tx); err != nil {
			return Mutation{}, err
		}
		return readBack(tx, scope, user, e)
	}
}

// AddAssets is POST /events/{id}/members (legacy: Service.AddAssets,
// service.go:1002-1099): each Asset names the owner's media item of kind
// photo, video or live_photo that holds it, and event/store.Events.AddMembers
// moves them in, in the order sent. An Asset that names none is the zero id,
// which AddMembers refuses with event.ErrNotFound at its place in the list, so
// a move before it is refused first as in the old loop. The Event is read back.
func AddAssets(scope owner.Scope, user owner.UserID, ev string, assets []string) db.Write[Mutation] {
	return func(tx db.Tx) (Mutation, error) {
		if err := check(scope, user); err != nil {
			return Mutation{}, err
		}
		o := int64(user)
		media := make([]id.ID, 0, len(assets))
		for _, a := range assets {
			r, err := eventMediaOfAsset(tx, eventMediaOfAssetParams{AssetID: a, OwnerID: &o})
			switch {
			case errors.Is(err, db.ErrNoRows):
				media = append(media, id.ID{})
				continue
			case err != nil:
				return Mutation{}, err
			}
			m, err := id.Parse(r.MediaItemID)
			if err != nil {
				return Mutation{}, err
			}
			media = append(media, m)
		}
		e := EventID(ev)
		if _, err := (eventstore.Events{}).AddMembers(scope, user, e, media)(tx); err != nil {
			return Mutation{}, err
		}
		return readBack(tx, scope, user, e)
	}
}

// Patch is PATCH /events/{id} after the check before the lookup (legacy:
// events.go:365-421): event/store.Events.Patch, whose refusals are the
// cell's (amendment 545), and the Event it landed on read back by its own id,
// as the old second resolution did (no redirected_from).
func Patch(scope owner.Scope, user owner.UserID, ev string, p event.Patch) db.Write[Mutation] {
	return func(tx db.Tx) (Mutation, error) {
		if err := check(scope, user); err != nil {
			return Mutation{}, err
		}
		res, err := eventstore.Events{}.Patch(scope, user, EventID(ev), p)(tx)
		if err != nil {
			return Mutation{}, err
		}
		m, err := readBack(tx, scope, user, res.Event)
		if err != nil {
			return Mutation{}, err
		}
		m.Pending = pending(tx, scope, user)
		return m, nil
	}
}

// Share is POST /events/{id}/share (legacy: ShareSnapshot, commands.go:280-306;
// amendment 478): the id is resolved, stepping share of event-status, the
// first share.MaxAssets+1 of the resolved Event's Assets are read in order, and
// the link nl (made by share/ops.Service.Mint before this transaction) is
// written by share/compose.CreateResolved over them with the source
// "event:<id>". Its refusals are share/store's: share.ErrTooLarge and
// share.ErrSourceEmpty, raw.
func Share(user owner.UserID, ev string, nl sharestore.NewLink) db.Write[share.Link] {
	return func(tx db.Tx) (share.Link, error) {
		scope := owner.Of(user)
		if err := check(scope, user); err != nil {
			return share.Link{}, err
		}
		res, err := eventstore.Events{}.Resolve(scope, user, EventID(ev), eventstore.Lookup{On: event.StatusOnShare})(tx)
		if err != nil {
			return share.Link{}, err
		}
		target := res.Event.String()
		members, err := orderedMembers(tx, user, target, "")
		if err != nil {
			return share.Link{}, err
		}
		page := Page(members, share.MaxAssets+1)
		ids := make([]id.ID, 0, len(page.Assets))
		for _, a := range page.Assets {
			v, err := id.Parse(a.Asset)
			if err != nil {
				return share.Link{}, err
			}
			ids = append(ids, v)
		}
		return sharecompose.CreateResolved(user, nl, ids, "event:"+target)(tx)
	}
}

// PauseRebuilds is PATCH /events/rebuild/state (legacy: events.go:239-259,
// SetRebuildPaused, commands.go:217-266): event/store.OwnerState.SetPaused on
// the target owner, then the caller's rebuild status, which the old route
// answered whichever owner it changed.
func PauseRebuilds(target owner.Scope, targetUser owner.UserID, paused bool, caller owner.Scope, callerUser owner.UserID) db.Write[eventstore.RebuildStatus] {
	return func(tx db.Tx) (eventstore.RebuildStatus, error) {
		if err := check(target, targetUser); err != nil {
			return eventstore.RebuildStatus{}, err
		}
		if err := check(caller, callerUser); err != nil {
			return eventstore.RebuildStatus{}, err
		}
		if _, err := (eventstore.OwnerState{}).SetPaused(target, targetUser, paused)(tx); err != nil {
			return eventstore.RebuildStatus{}, err
		}
		return eventstore.OwnerState{}.Status(caller, callerUser)(tx)
	}
}
