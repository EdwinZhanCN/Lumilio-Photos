package compose

// What an Event shows of itself before it is opened: the frames of its contact
// sheet, the names of its places and its route (docs/DESIGN.md, Contact sheets).

import (
	"time"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
)

const (
	// smallFrames is how many frames a contact sheet has beside the cover.
	smallFrames = 3
	// maxPlaces is how many places an Event names.
	maxPlaces = 3
)

// Frame is a member a contact sheet can show.
type Frame struct {
	Asset  string
	Taken  time.Time
	Liked  bool
	Rating int64
}

// Frames chooses the contact sheet of an Event from its members in capture
// order: the cover, then up to three more from different moments. The members
// without the cover are cut into as many stretches as there are frames to fill,
// and each stretch gives its best: one the person likes, else the highest
// rated, else the one farthest in time from the frames already chosen. It is
// empty only for an Event with no cover.
func Frames(cover string, members []Frame) []string {
	if cover == "" {
		return []string{}
	}
	out := []string{cover}
	var chosen []time.Time
	rest := make([]Frame, 0, len(members))
	for _, m := range members {
		if m.Asset == cover {
			chosen = append(chosen, m.Taken)
			continue
		}
		rest = append(rest, m)
	}
	n := min(smallFrames, len(rest))
	for i := range n {
		stretch := rest[i*len(rest)/n : (i+1)*len(rest)/n]
		best := stretch[0]
		for _, m := range stretch[1:] {
			if better(m, best, chosen) {
				best = m
			}
		}
		out, chosen = append(out, best.Asset), append(chosen, best.Taken)
	}
	return out
}

func better(a, b Frame, chosen []time.Time) bool {
	if a.Liked != b.Liked {
		return a.Liked
	}
	if a.Rating != b.Rating {
		return a.Rating > b.Rating
	}
	return apart(a.Taken, chosen) > apart(b.Taken, chosen)
}

// apart is the time between t and the nearest of the others; 0 for none.
func apart(t time.Time, others []time.Time) time.Duration {
	var nearest time.Duration
	for i, o := range others {
		if d := t.Sub(o).Abs(); i == 0 || d < nearest {
			nearest = d
		}
	}
	return nearest
}

// sheet fills in the frames and the places of a summary, of its members in the
// Repository when one is named.
func sheet(q db.Query, user owner.UserID, s *Summary, repository string) error {
	rows, err := eventFrames(q, eventFramesParams{EventID: s.Event.String(), OwnerID: int64(user), RepositoryID: repository})
	if err != nil {
		return err
	}
	members := make([]Frame, 0, len(rows))
	for _, r := range rows {
		members = append(members, Frame{Asset: r.AssetID, Taken: r.Taken.Time, Liked: r.Liked != 0, Rating: r.Rating})
	}
	s.Frames = Frames(s.CoverAsset, members)
	places, err := eventPlaces(q, eventPlacesParams{EventID: s.Event.String(), OwnerID: int64(user), RepositoryID: repository, MaxPlaces: maxPlaces})
	if err != nil {
		return err
	}
	s.Places = make([]string, 0, len(places))
	for _, p := range places {
		s.Places = append(s.Places, p.Name)
	}
	return nil
}

// Point is a position on a route.
type Point struct{ Latitude, Longitude float64 }

// Route is GET /events/{id}/route: where the members of the Event were taken,
// in capture order, a stay in one spot counted once. Like Assets it takes the
// id as sent, or its redirect's target, and resolves nothing: an id that holds
// no located member has an empty route.
func Route(scope owner.Scope, user owner.UserID, ev id.ID) db.Read[[]Point] {
	return func(q db.Query) ([]Point, error) {
		if err := check(scope, user); err != nil {
			return nil, err
		}
		rows, err := eventRoute(q, eventRouteParams{EventID: ev.String(), OwnerID: int64(user)})
		if err != nil {
			return nil, err
		}
		route := make([]Point, 0, len(rows))
		for _, r := range rows {
			p := Point(r)
			if n := len(route); n == 0 || route[n-1] != p {
				route = append(route, p)
			}
		}
		return route, nil
	}
}
