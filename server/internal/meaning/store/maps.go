package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/meaning"
)

// Maps is the one writer of the meaning tables. A map is one user's: every
// method takes its owner and reads and writes nothing of anyone else's.
type Maps struct{}

var (
	// ErrStale is a map that changed while it was being worked on: it was
	// computed again while Assets were being placed on it, or a region was
	// corrected while it was being computed.
	ErrStale = errors.New("meaning: the map changed meanwhile")
	// ErrNotFound is a region or an Asset the owner does not have.
	ErrNotFound = errors.New("meaning: not found")
)

func place(x, y int64) meaning.Point {
	return meaning.Point{X: float64(x) / meaning.Scale, Y: float64(y) / meaning.Scale}
}

func idOf(text string) (id.ID, error) {
	v, err := id.Parse(text)
	if err != nil {
		return id.ID{}, fmt.Errorf("meaning: stored id: %w", err)
	}
	return v, nil
}

func optionalID(text *string) (id.ID, error) {
	if text == nil {
		return id.ID{}, nil
	}
	return idOf(*text)
}

func reference(v id.ID) *string {
	if v.IsZero() {
		return nil
	}
	s := v.String()
	return &s
}

// Due is an owner whose Assets were read since the map last looked.
type Due struct {
	Owner   owner.UserID
	Waiting int
}

// Due lists the owners whose maps have Assets to look at.
func (Maps) Due() db.Read[[]Due] {
	return func(q db.Query) ([]Due, error) {
		rows, err := dueMaps(q)
		if err != nil {
			return nil, fmt.Errorf("read due maps: %w", err)
		}
		out := make([]Due, 0, len(rows))
		for _, r := range rows {
			out = append(out, Due{owner.UserID(r.OwnerID), int(r.Waiting)})
		}
		return out, nil
	}
}

func head(q db.Query, user owner.UserID) (*meaning.Head, error) {
	r, err := mapOf(q, mapOfParams{OwnerID: int64(user)})
	if errors.Is(err, db.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read the map: %w", err)
	}
	return &meaning.Head{
		Space: r.SpaceID, Revision: r.Revision, Computed: int(r.ComputedCount),
		LastSeq: r.LastSeq, ComputedAt: r.ComputedAt.Time,
	}, nil
}

// Head reads a map's row, nil for none.
func (Maps) Head(user owner.UserID) db.Read[*meaning.Head] {
	return func(q db.Query) (*meaning.Head, error) { return head(q, user) }
}

// Assets lists the Assets of the owner that the map shows when they have a place
// on it: those with a vector in the space that the gallery shows.
func (Maps) Assets(user owner.UserID, space int64) db.Read[[]id.ID] {
	return func(q db.Query) ([]id.ID, error) {
		rows, err := readAssets(q, readAssetsParams{OwnerID: int64(user), SpaceID: space})
		if err != nil {
			return nil, fmt.Errorf("list read assets: %w", err)
		}
		out := make([]id.ID, len(rows))
		for i, r := range rows {
			if out[i], err = idOf(r.AssetID); err != nil {
				return nil, err
			}
		}
		return out, nil
	}
}

// Arrived lists up to limit Assets of the owner read since the map last looked.
func (Maps) Arrived(user owner.UserID, limit int) db.Read[[]id.ID] {
	return func(q db.Query) ([]id.ID, error) {
		rows, err := arrivedAssets(q, arrivedAssetsParams{OwnerID: int64(user), Limit: int64(limit)})
		if err != nil {
			return nil, fmt.Errorf("list arrived assets: %w", err)
		}
		out := make([]id.ID, len(rows))
		for i, r := range rows {
			if out[i], err = idOf(r.AssetID); err != nil {
				return nil, err
			}
		}
		return out, nil
	}
}

// Vector is one stored vector of an Asset: a photo has one, a video one per
// frame.
type Vector struct {
	Asset  id.ID
	Vector []float32
}

// Vectors reads the vectors of some Assets in a space, Asset by Asset.
func (Maps) Vectors(space int64, assets []id.ID) db.Read[[]Vector] {
	return func(q db.Query) ([]Vector, error) {
		if len(assets) == 0 {
			return nil, nil
		}
		// sqlc:unsupported json_each the id list is a json_each table
		rows := q.Rows(`SELECT asset_id, vector FROM search_embeddings
			WHERE space_id = ?1 AND asset_id IN (SELECT value FROM json_each(?2)) ORDER BY asset_id, frame_ts_ms`,
			space, db.IDsParam(assets))
		defer func() { _ = rows.Close() }()
		var out []Vector
		for rows.Next() {
			var text string
			var v db.Vector
			if err := rows.Scan(&text, &v); err != nil {
				return nil, fmt.Errorf("read vectors: %w", err)
			}
			asset, err := idOf(text)
			if err != nil {
				return nil, err
			}
			out = append(out, Vector{asset, v})
		}
		return out, rows.Err()
	}
}

func placed(asset string, x, y int64, region *string) (meaning.Placed, error) {
	a, err := idOf(asset)
	if err != nil {
		return meaning.Placed{}, err
	}
	r, err := optionalID(region)
	if err != nil {
		return meaning.Placed{}, err
	}
	return meaning.Placed{Asset: a, At: place(x, y), Region: r}, nil
}

// Points reads every point of the owner's map, shown or not.
func (Maps) Points(user owner.UserID) db.Read[[]meaning.Placed] {
	return func(q db.Query) ([]meaning.Placed, error) {
		rows, err := ownerPoints(q, ownerPointsParams{OwnerID: int64(user)})
		if err != nil {
			return nil, fmt.Errorf("read the map's points: %w", err)
		}
		out := make([]meaning.Placed, 0, len(rows))
		for _, r := range rows {
			p, err := placed(r.AssetID, r.X, r.Y, r.RegionID)
			if err != nil {
				return nil, err
			}
			p.Seq = r.Seq
			out = append(out, p)
		}
		return out, nil
	}
}

// Reread is the share of the shown pictures of the owner's map that have a
// vector in the space, 1 for a map that shows none.
func (Maps) Reread(user owner.UserID, space int64) db.Read[float64] {
	return func(q db.Query) (float64, error) {
		r, err := rereadPoints(q, rereadPointsParams{OwnerID: int64(user), SpaceID: space})
		if err != nil {
			return 0, fmt.Errorf("count pictures read again: %w", err)
		}
		if r.Total == 0 {
			return 1, nil
		}
		return float64(r.Reread) / float64(r.Total), nil
	}
}

func area(r ownerRegionsRow) (meaning.Area, error) {
	region, err := idOf(r.RegionID)
	if err != nil {
		return meaning.Area{}, err
	}
	parent, err := optionalID(r.ParentID)
	if err != nil {
		return meaning.Area{}, err
	}
	a := meaning.Area{
		ID: region, Parent: parent, Level: int(r.Level), Hidden: r.Hidden != 0,
		Size: int(r.Size), Title: meaning.Title{Kind: meaning.Kind(r.NameKind), Key: r.NameKey, Second: r.NameSecond},
		Shape: meaning.Shape{Centre: place(r.X, r.Y), Min: place(r.MinX, r.MinY), Max: place(r.MaxX, r.MaxY)},
	}
	if r.CustomName != nil {
		a.Custom = *r.CustomName
	}
	return a, nil
}

// Regions reads the regions of the owner's map, parents first. A region named by
// a word the owner does not use any more has no name.
func (Maps) Regions(user owner.UserID) db.Read[[]meaning.Area] {
	return func(q db.Query) ([]meaning.Area, error) {
		rows, err := ownerRegions(q, ownerRegionsParams{OwnerID: int64(user)})
		if err != nil {
			return nil, fmt.Errorf("read the map's regions: %w", err)
		}
		lapsed, err := lapsedNames(q, lapsedNamesParams{OwnerID: int64(user)})
		if err != nil {
			return nil, fmt.Errorf("read names that lapsed: %w", err)
		}
		gone := make(map[string]bool, len(lapsed))
		for _, r := range lapsed {
			gone[r.RegionID] = true
		}
		out := make([]meaning.Area, 0, len(rows))
		for _, r := range rows {
			a, err := area(r)
			if err != nil {
				return nil, err
			}
			if gone[r.RegionID] {
				a.Title = meaning.Title{}
			}
			out = append(out, a)
		}
		return out, nil
	}
}

// pointRow is a point as AddPoints reads it from JSON.
func pointRow(p meaning.Placed, seq int64) []any {
	return []any{p.Asset.String(), meaning.Units(p.At.X), meaning.Units(p.At.Y), reference(p.Region), seq}
}

// addPoints writes points in one statement. An Asset purged meanwhile, or that
// changed hands, gets none. The list is the outer loop (CROSS JOIN): each point
// looks its Asset up, never the other way round.
func addPoints(tx db.Tx, user owner.UserID, rows [][]any) error {
	list, err := json.Marshal(rows)
	if err != nil {
		return fmt.Errorf("encode points: %w", err)
	}
	// sqlc:unsupported json_each the points are a json_each table
	if _, err := tx.Exec(`INSERT INTO meaning_points (asset_id, owner_id, x, y, region_id, seq)
		SELECT a.asset_id, a.owner_id, p.value ->> 1, p.value ->> 2, p.value ->> 3, p.value ->> 4
		FROM json_each(?1) p CROSS JOIN assets a ON a.asset_id = p.value ->> 0
		WHERE a.owner_id = ?2
		ON CONFLICT (asset_id) DO UPDATE SET x = excluded.x, y = excluded.y, region_id = excluded.region_id, seq = excluded.seq`, string(list), int64(user)); err != nil {
		return fmt.Errorf("write points: %w", err)
	}
	return nil
}

func dropArrivals(tx db.Tx, assets []id.ID) error {
	if len(assets) == 0 {
		return nil
	}
	// sqlc:unsupported json_each the id list is a json_each table
	if _, err := tx.Exec(`DELETE FROM meaning_arrivals WHERE asset_id IN (SELECT value FROM json_each(?1))`, db.IDsParam(assets)); err != nil {
		return fmt.Errorf("drop arrivals: %w", err)
	}
	return nil
}

// Computed is a whole map, as a computation made it.
type Computed struct {
	Space int64
	// Areas are its regions, parents first. Their Title is not written, since
	// naming them is a step of its own, nor are Custom and Hidden, which are
	// the person's.
	Areas  []meaning.Area
	Points []meaning.Placed
	// Seen are the arrivals the computation took in, those it gave no place
	// included.
	Seen []id.ID
	// Before are the regions the computation took its identities from.
	Before []meaning.Area
}

func saveArea(tx db.Tx, own int64, a meaning.Area) error {
	if err := saveRegion(tx, saveRegionParams{
		RegionID: a.ID.String(), OwnerID: own, ParentID: reference(a.Parent), Level: int64(a.Level),
		X: meaning.Units(a.Centre.X), Y: meaning.Units(a.Centre.Y),
		MinX: meaning.Units(a.Min.X), MinY: meaning.Units(a.Min.Y), MaxX: meaning.Units(a.Max.X), MaxY: meaning.Units(a.Max.Y),
		Centroid: a.Centroid, Size: int64(a.Size),
	}); err != nil {
		return fmt.Errorf("save region: %w", err)
	}
	return nil
}

// Publish replaces the owner's map: its next revision. A region corrected since
// the computation read it is ErrStale, and nothing is written: the computation
// did not know to follow that region.
func (Maps) Publish(user owner.UserID, c Computed) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) {
		var none struct{}
		before, err := ownerRegions(tx, ownerRegionsParams{OwnerID: int64(user)})
		if err != nil {
			return none, fmt.Errorf("read the map's regions: %w", err)
		}
		changed, err := corrected(before, c.Before)
		if err != nil {
			return none, err
		}
		if changed {
			return none, ErrStale
		}
		if err := saveMap(tx, saveMapParams{
			OwnerID: int64(user), SpaceID: c.Space, ComputedCount: int64(len(c.Points)), ComputedAt: db.TimeOf(tx.Now()),
		}); err != nil {
			return none, fmt.Errorf("save the map: %w", err)
		}
		kept := make(map[string]bool, len(c.Areas))
		for _, a := range c.Areas {
			kept[a.ID.String()] = true
			if err := saveArea(tx, int64(user), a); err != nil {
				return none, err
			}
		}
		if err := clearPoints(tx, clearPointsParams{OwnerID: int64(user)}); err != nil {
			return none, fmt.Errorf("clear points: %w", err)
		}
		rows := make([][]any, len(c.Points))
		for i, p := range c.Points {
			rows[i] = pointRow(p, 0)
		}
		if err := addPoints(tx, user, rows); err != nil {
			return none, err
		}
		for _, r := range before {
			if kept[r.RegionID] {
				continue
			}
			if err := dropRegion(tx, dropRegionParams{RegionID: r.RegionID}); err != nil {
				return none, fmt.Errorf("drop region: %w", err)
			}
		}
		return none, dropArrivals(tx, c.Seen)
	}
}

// corrected reports a region whose corrections are not the ones in seen.
func corrected(now []ownerRegionsRow, seen []meaning.Area) (bool, error) {
	type correction struct {
		name   string
		hidden bool
	}
	then := make(map[id.ID]correction, len(seen))
	for _, a := range seen {
		then[a.ID] = correction{a.Custom, a.Hidden}
	}
	for _, r := range now {
		a, err := area(r)
		if err != nil {
			return false, err
		}
		if then[a.ID] != (correction{a.Custom, a.Hidden}) {
			return true, nil
		}
	}
	return false, nil
}

// Join adds pictures to the revision they were placed on, each the next in the
// line of arrivals; one that has a place already takes the next turn with it.
// seen are the arrivals that were looked at, those that got no
// place included. A map computed again meanwhile is ErrStale, and nothing is
// written.
func (Maps) Join(user owner.UserID, on meaning.Head, points []meaning.Placed, seen []id.ID) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) {
		var none struct{}
		now, err := head(tx, user)
		if err != nil {
			return none, err
		}
		if now == nil || now.Revision != on.Revision {
			return none, ErrStale
		}
		rows := make([][]any, len(points))
		for i, p := range points {
			rows[i] = pointRow(p, now.LastSeq+int64(i)+1)
		}
		if len(rows) > 0 {
			if err := addPoints(tx, user, rows); err != nil {
				return none, err
			}
			if err := advanceMap(tx, advanceMapParams{OwnerID: int64(user), LastSeq: now.LastSeq + int64(len(rows))}); err != nil {
				return none, fmt.Errorf("advance the map: %w", err)
			}
		}
		return none, dropArrivals(tx, seen)
	}
}

// Correction is what a person changes about a region: a nil field is left as
// it is.
type Correction struct {
	// Name is the name they give it, "" to take theirs away again.
	Name   *string
	Hidden *bool
}

// Correct applies a correction and returns the region as it is then.
func (Maps) Correct(user owner.UserID, region id.ID, c Correction) db.Write[meaning.Area] {
	return func(tx db.Tx) (meaning.Area, error) {
		key := ownedRegionParams{OwnerID: int64(user), RegionID: region.String()}
		if c.Name != nil {
			var name *string
			if *c.Name != "" {
				name = c.Name
			}
			if err := renameRegion(tx, renameRegionParams{OwnerID: key.OwnerID, RegionID: key.RegionID, CustomName: name}); err != nil {
				return meaning.Area{}, fmt.Errorf("rename region: %w", err)
			}
		}
		if c.Hidden != nil {
			var hidden int64
			if *c.Hidden {
				hidden = 1
			}
			if err := hideRegion(tx, hideRegionParams{OwnerID: key.OwnerID, RegionID: key.RegionID, Hidden: hidden}); err != nil {
				return meaning.Area{}, fmt.Errorf("hide region: %w", err)
			}
		}
		r, err := ownedRegion(tx, key)
		if errors.Is(err, db.ErrNoRows) {
			return meaning.Area{}, ErrNotFound
		}
		if err != nil {
			return meaning.Area{}, fmt.Errorf("read region: %w", err)
		}
		return area(ownerRegionsRow(r))
	}
}

// Shown is a map as its owner sees it: the head, nil for no map, and what came
// after a seq.
type Shown struct {
	Head   *meaning.Head
	Points []meaning.Placed
}

func color(column *string) string {
	if c := asset.ParseColors(column); c != nil {
		return c.Average
	}
	return ""
}

func shown(q db.Query, user owner.UserID, after int64) (Shown, error) {
	h, err := head(q, user)
	if err != nil || h == nil {
		return Shown{}, err
	}
	rows, err := shownPoints(q, shownPointsParams{OwnerID: int64(user), Seq: after})
	if err != nil {
		return Shown{}, fmt.Errorf("read the map: %w", err)
	}
	s := Shown{Head: h, Points: make([]meaning.Placed, 0, len(rows))}
	for _, r := range rows {
		p, err := placed(r.AssetID, r.X, r.Y, r.RegionID)
		if err != nil {
			return Shown{}, err
		}
		p.Seq, p.Color = r.Seq, color(r.Colors)
		s.Points = append(s.Points, p)
	}
	return s, nil
}

// Shown reads the whole map.
func (Maps) Shown(user owner.UserID) db.Read[Shown] {
	return func(q db.Query) (Shown, error) { return shown(q, user, -1) }
}

// Arrivals reads what joined the map after a seq of a revision. On another
// revision there is nothing to add to what the client holds: Points is empty.
func (Maps) Arrivals(user owner.UserID, revision, after int64) db.Read[Shown] {
	return func(q db.Query) (Shown, error) {
		h, err := head(q, user)
		if err != nil || h == nil || h.Revision != revision || h.LastSeq <= after {
			return Shown{Head: h}, err
		}
		return shown(q, user, max(after, 0))
	}
}

// Unread is the owner's pictures that are not read yet: the first of them in
// the order they came in, and how many there are.
type Unread struct {
	Assets []meaning.Unread
	Total  int64
}

// Unread reads up to limit of them.
func (Maps) Unread(user owner.UserID, limit int) db.Read[Unread] {
	return func(q db.Query) (Unread, error) {
		rows, err := unreadAssets(q, unreadAssetsParams{OwnerID: int64(user), Limit: int64(limit)})
		if err != nil {
			return Unread{}, fmt.Errorf("read unread assets: %w", err)
		}
		u := Unread{Assets: make([]meaning.Unread, 0, len(rows)), Total: int64(len(rows))}
		for _, r := range rows {
			a, err := idOf(r.AssetID)
			if err != nil {
				return Unread{}, err
			}
			u.Assets = append(u.Assets, meaning.Unread{Asset: a, Color: color(r.Colors)})
		}
		if len(rows) == limit {
			n, err := countUnread(q, countUnreadParams{OwnerID: int64(user)})
			if err != nil {
				return Unread{}, fmt.Errorf("count unread assets: %w", err)
			}
			u.Total = n.Total
		}
		return u, nil
	}
}

// Found reads what was found in one active Asset of the owner.
func (Maps) Found(user owner.UserID, picture id.ID) db.Read[meaning.Found] {
	return func(q db.Query) (meaning.Found, error) {
		r, err := foundIn(q, foundInParams{AssetID: picture.String(), OwnerID: int64(user)})
		if errors.Is(err, db.ErrNoRows) {
			return meaning.Found{}, ErrNotFound
		}
		if err != nil {
			return meaning.Found{}, fmt.Errorf("read findings: %w", err)
		}
		region, err := optionalID(r.RegionID)
		if err != nil {
			return meaning.Found{}, err
		}
		f := meaning.Found{Name: r.OriginalFilename, Region: region, Faces: int(r.Faces)}
		texts, err := textIn(q, textInParams{AssetID: picture.String()})
		if err != nil {
			return meaning.Found{}, fmt.Errorf("read text: %w", err)
		}
		parts := make([]string, len(texts))
		for i, t := range texts {
			parts[i] = t.TextContent
		}
		f.Text = meaning.Excerpt(parts)
		species, err := speciesIn(q, speciesInParams{AssetID: picture.String()})
		if err != nil {
			return meaning.Found{}, fmt.Errorf("read species: %w", err)
		}
		for _, s := range species {
			f.Species = append(f.Species, s.Label)
		}
		return f, nil
	}
}

// Around reads the regions of the owner's map that an active Asset of theirs is
// in, the outermost first; none for one that is not on the map.
func (m Maps) Around(user owner.UserID, asset id.ID) db.Read[[]meaning.Area] {
	return func(q db.Query) ([]meaning.Area, error) {
		r, err := foundIn(q, foundInParams{AssetID: asset.String(), OwnerID: int64(user)})
		if errors.Is(err, db.ErrNoRows) {
			return nil, ErrNotFound
		}
		if err != nil {
			return nil, fmt.Errorf("read an asset's region: %w", err)
		}
		next, err := optionalID(r.RegionID)
		if err != nil || next.IsZero() {
			return nil, err
		}
		areas, err := m.Regions(user)(q)
		if err != nil {
			return nil, err
		}
		var out []meaning.Area
		// Parents come before their children.
		for _, a := range slices.Backward(areas) {
			if a.ID == next {
				out, next = append(out, a), a.Parent
			}
		}
		slices.Reverse(out)
		return out, nil
	}
}

// Named reads the names of those of the Assets that the owner's map shows, in
// the order they are given.
func (Maps) Named(user owner.UserID, assets []id.ID) db.Read[[]meaning.Named] {
	return func(q db.Query) ([]meaning.Named, error) {
		if len(assets) == 0 {
			return nil, nil
		}
		// sqlc:unsupported json_each the id list is a json_each table
		rows := q.Rows(`SELECT p.asset_id, a.original_filename
			FROM json_each(?2) l CROSS JOIN meaning_points p ON p.asset_id = l.value JOIN assets a ON a.asset_id = p.asset_id
			WHERE p.owner_id = ?1 AND a.lifecycle_state = 'active'
				AND EXISTS (SELECT 1 FROM media_items m WHERE m.primary_asset_id = p.asset_id)
			ORDER BY l.key`, int64(user), db.IDsParam(assets))
		defer func() { _ = rows.Close() }()
		var out []meaning.Named
		for rows.Next() {
			var text, name string
			if err := rows.Scan(&text, &name); err != nil {
				return nil, fmt.Errorf("read names: %w", err)
			}
			a, err := idOf(text)
			if err != nil {
				return nil, err
			}
			out = append(out, meaning.Named{Asset: a, Name: name})
		}
		return out, rows.Err()
	}
}

// RegionAssets are the Assets a region of a map holds, those of the regions
// inside it included: the set a listing in the scope is limited to, which
// leaves out what the gallery does not show. An unknown region, or another
// person's, holds none. A zero scope reads nothing.
func (Maps) RegionAssets(sc owner.Scope, region string) db.Read[[]id.ID] {
	return func(q db.Query) ([]id.ID, error) {
		user, one := sc.User()
		if !one && !sc.IsEveryone() {
			return []id.ID{}, nil
		}
		rows, err := regionAssets(q, regionAssetsParams{RegionID: region, OwnerID: int64(user)})
		if err != nil {
			return nil, fmt.Errorf("read a region's assets: %w", err)
		}
		out := make([]id.ID, len(rows))
		for i, r := range rows {
			if out[i], err = idOf(r.AssetID); err != nil {
				return nil, err
			}
		}
		return out, nil
	}
}
