package ops

import (
	"errors"
	"strings"

	"lumilio.dev/server/internal/agent"
	agentcompose "lumilio.dev/server/internal/agent/compose"
	agentstore "lumilio.dev/server/internal/agent/store"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/browse"
	browseops "lumilio.dev/server/internal/browse/ops"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	searchops "lumilio.dev/server/internal/search/ops"
	"lumilio.dev/server/internal/share"
)

// The page bounds of the ref and pin asset routes (legacy: refs.go:23-52).
const (
	pageDefaultLimit = 50
	pageMaxLimit     = 200
)

// Clamp is the old Page.clamp: a non-positive limit is the default, a larger
// one the maximum, a negative offset zero.
func Clamp(limit, offset int) (int, int) {
	l, o := pageDefaultLimit, 0
	if limit > 0 {
		l = min(limit, pageMaxLimit)
	}
	if offset >= 0 {
		o = offset
	}
	return l, o
}

// EffectStatus is GET /agent/effects/{id}'s answer.
type EffectStatus struct {
	Receipt agent.EffectReceipt
	Status  string
}

// Effect reads one effect of the user's thread; anything missing is
// ErrNotFound (legacy: GetEffectReceipt).
func Effect(r *catalog.Reader, dl wait.Deadline, user owner.UserID, thread, effect string) (EffectStatus, error) {
	eid, err := id.Parse(effect)
	if err != nil {
		return EffectStatus{}, notFound(err)
	}
	e, err := view(r, dl, agentstore.Effects{}.Get(owner.Of(user), thread, eid))
	if err != nil {
		return EffectStatus{}, notFound(err)
	}
	rc, err := agent.ReceiptOf(e.ID, e.Tool, string(e.Status), e.Receipt)
	if err != nil {
		return EffectStatus{}, notFound(err)
	}
	return EffectStatus{Receipt: rc, Status: string(e.Status)}, nil
}

// Ref reads one visible ref of the user's thread (the HTTP hydration); a
// blank thread or ref, and a ref whose members are not all the user's active
// Assets, are ErrNotFound (legacy: resolveRef, the ref store's Get;
// agent-ref M, ref/store.go:174-178, :210-214). The read runs inside the
// read bracket, and a ref that answers raises the thread's counter there
// (agent-ref G, amendments 553, 559); a read whose wait on the thread's
// seeded creates ran out is ErrNotFound too, the view's error.
func (s *Service) Ref(r *catalog.Reader, dl wait.Deadline, user owner.UserID, thread, ref string) (agent.Ref, error) {
	if thread == "" || ref == "" {
		return agent.Ref{}, notFound(errors.New("ref not found"))
	}
	out, err := readRefs(s.counters, s.cfg.Clock, catalogReads{s, r}, dl, user, getRef(thread, ref))
	if err != nil {
		return agent.Ref{}, notFound(err)
	}
	if !out.Got.Authorized {
		return agent.Ref{}, notFound(agent.ErrUnauthorized)
	}
	return out.Got.Ref, nil
}

// RefFacets is the facet summary of a ref's snapshot (legacy: refs.go facets,
// facets.Build). A member that is no longer the user's active Asset fails the
// read with the authorization's error, which the route answers 500: the old
// BuildFacets returned its authorization's sql.ErrNoRows bare, and the old
// router served any error not raised as a Problem as the about:blank 500
// (legacy: core/authorized_library.go:70-90, :208-213; api/httpx/problem.go:116-120).
func RefFacets(r *catalog.Reader, dl wait.Deadline, user owner.UserID, ids []id.ID) (Facets, error) {
	return facetsOf(len(ids), func() (agentcompose.FacetRead, error) {
		return view(r, dl, agentcompose.Facets(owner.Of(user), ids))
	})
}

// Page is one page of a snapshot's Assets.
type Page struct {
	Assets []assetstore.Asset
	Total  int
	Limit  int
	Offset int
}

// SnapshotPage reads one page of ids in snapshot order, skipping members that
// are gone (legacy: snapshotAssets).
func SnapshotPage(r *catalog.Reader, dl wait.Deadline, user owner.UserID, ids []id.ID, limit, offset int) (Page, error) {
	limit, offset = Clamp(limit, offset)
	var page []id.ID
	if offset < len(ids) {
		page = ids[offset:min(offset+limit, len(ids))]
	}
	assets, err := view(r, dl, agentcompose.Assets(owner.Of(user), page))
	if err != nil {
		return Page{}, notFound(err)
	}
	return Page{Assets: assets, Total: len(ids), Limit: limit, Offset: offset}, nil
}

// RefMusic is the ref's snapshot as live tracks, every member or ErrNotFound
// (legacy: refs.go:130-149).
func RefMusic(r *catalog.Reader, dl wait.Deadline, user owner.UserID, ids []id.ID) ([]agentcompose.MusicTrack, error) {
	rows, err := view(r, dl, agentcompose.MusicTracks(owner.Of(user), ids))
	if err != nil {
		return nil, notFound(err)
	}
	return rows, nil
}

// ---- pins ----

// Pin hydrates one pin of the user (GET /agent/pins/{id}, /assets): a live
// pin whose replay answered has its instant written before the answer
// (DESIGN 6.3, amendment 551).
func (s *Service) Pin(dl wait.Deadline, user owner.UserID, pin string) (Hydrated, error) {
	pid, err := id.Parse(pin)
	if err != nil {
		return Hydrated{}, notFound(err)
	}
	h, err := s.hydrate(s.cfg.Reader, dl, user, pid)
	if err != nil {
		return Hydrated{}, err
	}
	s.touch(dl, user, h)
	return h, nil
}

// Pins lists the user's pins in creation order.
func Pins(r *catalog.Reader, dl wait.Deadline, user owner.UserID) ([]agentstore.Pin, error) {
	return view(r, dl, agentstore.Pins{}.List(owner.Of(user)))
}

// NewPin is POST /agent/pins after decoding.
type NewPin struct {
	Thread, Ref, Title, Widget, Mode string
	Layout                           *agent.Layout
}

// CreatePin copies a ref of the user's thread into a pin; a ref that is not
// visible, or whose members are not all the user's, is ErrNotFound. The
// create runs inside the read bracket, and a pin made raises the thread's
// counter to the ref's sequence there (agent-ref G, amendments 553, 559).
func (s *Service) CreatePin(dl wait.Deadline, user owner.UserID, n NewPin) (agentstore.Pin, error) {
	np := agentstore.NewPin{Thread: n.Thread, Ref: n.Ref, Title: n.Title, Widget: n.Widget, Mode: n.Mode}
	if n.Layout != nil {
		np.Layout = *n.Layout
	}
	out, err := readRefs(s.counters, s.cfg.Clock, catalogReads{s, s.cfg.Reader}, dl, user, pinRef(np))
	if errors.Is(err, agent.ErrNotFound) {
		return agentstore.Pin{}, notFound(err)
	}
	if err != nil {
		return agentstore.Pin{}, err
	}
	return out.Pin.Pin, nil
}

// LayoutItem is one entry of PATCH /agent/pins/layout.
type LayoutItem struct {
	Pin    string
	Layout agent.Layout
}

// UpdateLayouts writes each entry whose pin id parses, one write each as the
// old handler's loop of statements did; another user's or an unknown pin
// changes nothing, and the first failure ends the loop (legacy: pins.go layout
// handler).
func (s *Service) UpdateLayouts(dl wait.Deadline, user owner.UserID, items []LayoutItem) error {
	for _, it := range items {
		pid, err := id.Parse(it.Pin)
		if err != nil {
			continue
		}
		if _, err := foreground(s, dl, agentstore.Pins{}.UpdateLayout(owner.Of(user), pid, it.Layout)); err != nil {
			return err
		}
	}
	return nil
}

// PatchPin renames a pin and switches its widget, each when given, in the old
// order: the title is written before an unknown widget is refused.
func (s *Service) PatchPin(dl wait.Deadline, user owner.UserID, pin string, title, widget *string) error {
	pid, err := id.Parse(pin)
	if err != nil {
		return notFound(err)
	}
	sc := owner.Of(user)
	if title != nil {
		if _, err := foreground(s, dl, agentstore.Pins{}.UpdateTitle(sc, pid, *title)); err != nil {
			return err
		}
	}
	if widget != nil {
		if !agent.IsKnownWidget(*widget) {
			return badRequest(errors.New("unknown widget view"))
		}
		_, err := foreground(s, dl, agentstore.Pins{}.UpdateWidget(sc, pid, *widget))
		return err
	}
	return nil
}

// DeletePin removes a pin; another user's or an unknown pin changes nothing.
func (s *Service) DeletePin(dl wait.Deadline, user owner.UserID, pin string) error {
	pid, err := id.Parse(strings.TrimSpace(pin))
	if err != nil {
		return notFound(err)
	}
	_, err = foreground(s, dl, agentstore.Pins{}.Delete(owner.Of(user), pid))
	return err
}

// AssetIDs is the pin resolver of share-svc (RegisterPins), called by the
// share-link create (POST /api/v1/share-links, a Write route): the Assets the
// user's pin serves now, as the old pins.AssetIDs, and a replay that answered
// touches the pin on this service's own foreground writer under the caller's
// deadline before the answer, its error logged and ignored (DESIGN 6.3,
// amendment 554; legacy: sharing/service.go:232, pins.go:242-245). A pin the
// user does not hold is share.ErrNotFound as well as ErrNotFound, so the
// share-link create answers it 404.
func (s *Service) AssetIDs(r *catalog.Reader, dl wait.Deadline, user owner.UserID, pin id.ID) ([]id.ID, error) {
	h, err := s.hydrate(r, dl, user, pin)
	if errors.Is(err, ErrNotFound) {
		return nil, errors.Join(share.ErrNotFound, err)
	}
	if err != nil {
		return nil, err
	}
	s.touch(dl, user, h)
	return h.IDs, nil
}

// Settle is startup step 6 for the runs a dead process left (agent-run H):
// each is finished by Recover in its own transaction.
func (s *Service) Settle(dl wait.Deadline) error {
	left, err := view(s.cfg.Reader, dl, agentstore.Runs{}.Left(owner.System()))
	if err != nil {
		return err
	}
	for _, u := range left {
		done, err := background(s, dl, agentstore.Runs{}.Recover(owner.System(), u))
		if err != nil {
			return err
		}
		s.finished(u.User, u.Thread, done)
	}
	return nil
}

// PinList is POST /agent/pins/{id}/assets/list: the pin hydrated first (an
// unknown pin is ErrNotFound before the body is checked, as the old
// pinSource came first; a replay that answered is touched), then the
// gallery's list over its set in snapshot order (DESIGN 6.3 "The pin's asset
// set in the gallery and the search").
func (s *Service) PinList(dl wait.Deadline, user owner.UserID, pin string, sc owner.Scope, req browse.Request) (browseops.ListResult, error) {
	h, err := s.Pin(dl, user, pin)
	if err != nil {
		return browseops.ListResult{}, err
	}
	return s.cfg.Browse.ListIn(s.cfg.Reader, dl, sc, req, h.IDs)
}

// PinSearch is POST /agent/pins/{id}/assets/search: the pin hydrated first,
// as PinList, then the text search over its set.
func (s *Service) PinSearch(dl wait.Deadline, user owner.UserID, pin string, req searchops.SearchRequest) (searchops.SearchResult, error) {
	h, err := s.Pin(dl, user, pin)
	if err != nil {
		return searchops.SearchResult{}, err
	}
	return s.cfg.Search.SearchIn(dl, req, h.IDs)
}
