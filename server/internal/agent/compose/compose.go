// Package compose is agent-svc's store-role package (DESIGN 6.3 rule B,
// "The agent's reads and writes", amendment 551): the chat's one write
// transaction, a pin's read with its authorized snapshot, and the reads the
// old agent library made (filter, lookups, facets, peeks, ranks, scores, OCR,
// perceptual hashes, music), each one db.Read or db.Write that agent/ops hands
// to catalog.View or catalog.Transact.
package compose

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"lumilio.dev/server/internal/agent"
	agentstore "lumilio.dev/server/internal/agent/store"
	"lumilio.dev/server/internal/album"
	albumstore "lumilio.dev/server/internal/album/store"
	assetstore "lumilio.dev/server/internal/asset/store"
	browsestore "lumilio.dev/server/internal/browse/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	musiccompose "lumilio.dev/server/internal/music/compose"
)

// ErrScope is a read or write asked in a scope that names no user.
var ErrScope = errors.New("agent compose: the scope names no user")

func userOf(sc owner.Scope) (owner.UserID, error) {
	u, ok := sc.User()
	if !ok {
		return 0, ErrScope
	}
	return u, nil
}

// NewRef is a ref the chat transaction creates from an attachment or a pin
// mention (amendment 547 step 4). Refreshed is the instant a live pin's replay
// returned its ids, zero for every other ref.
type NewRef struct {
	Plan      agent.Plan
	Hint      string
	Summary   string
	IDs       []id.ID
	Truncated bool
	Pin       id.ID
	Refreshed time.Time
}

// ChatWrite is what the chat transaction writes. Floor is the floor of the
// chat's reservation of one number per ref, 0 unseeded, which only the
// bracket ops.numbered fills (DESIGN 6.4 "Agent ref counters", amendments 553,
// 557).
type ChatWrite struct {
	Thread, Mode      string
	Context, Mentions json.RawMessage
	Refs              []NewRef
	Floor             int64
}

// Begun is what the chat transaction wrote: the thread, one entry per NewRef
// in request order (the zero agent.Ref for a pin mention's ref the create
// refused, amendment 554), and the run.
type Begun struct {
	Thread agentstore.Thread
	Refs   []agent.Ref
	Run    agentstore.Run
}

// Chat is the chat's one write transaction (DESIGN 6.2 step 4, amendments 547
// and 551): Threads.Ensure; for each ref in request order Refs.Create, with
// the floor starting at in.Floor and moving to each created ref's sequence
// (amendment 553), and, for a live pin whose replay answered, Pins.Refreshed
// at that instant; then Runs.Begin. A touch of a pin deleted since its read
// matches no row and is no error, as the old UPDATE was
// (agent_pins.sql:23-27). A pin mention's ref (a non-zero Pin) whose create
// answers agent.ErrUnauthorized, refused in its membership read before any
// write, is dropped: a zero entry, no number, its touch still written, and
// the body goes on (amendment 554; legacy: inject.go:104-110, :277-288). Any
// other create error fails the transaction.
// TODO(port): the old chat wrote each of these on its own (DESIGN 6.2 step 4,
// E30 differs); here they are one transaction.
func Chat(sc owner.Scope, in ChatWrite) db.Write[Begun] {
	return func(tx db.Tx) (Begun, error) {
		var b Begun
		th, err := agentstore.Threads{}.Ensure(sc, in.Thread, in.Mode, in.Context, in.Mentions)(tx)
		if err != nil {
			return Begun{}, err
		}
		b.Thread = th
		b.Refs = make([]agent.Ref, 0, len(in.Refs))
		floor := in.Floor
		for _, r := range in.Refs {
			created, err := agentstore.Refs{}.Create(sc, in.Thread, floor, r.Plan, r.Hint, r.Summary, r.IDs, r.Truncated)(tx)
			switch {
			case err == nil:
				floor = created.Ref.Sequence
			case !r.Pin.IsZero() && errors.Is(err, agent.ErrUnauthorized):
				created = agentstore.Created{}
			default:
				return Begun{}, err
			}
			if !r.Refreshed.IsZero() {
				if _, err := (agentstore.Pins{}).Refreshed(sc, r.Pin, r.Refreshed)(tx); err != nil {
					return Begun{}, err
				}
			}
			b.Refs = append(b.Refs, created.Ref)
		}
		if b.Run, err = (agentstore.Runs{}).Begin(sc, in.Thread)(tx); err != nil {
			return Begun{}, err
		}
		return b, nil
	}
}

// RefRead is a visible ref with whether every member is still the user's
// active Asset.
type RefRead struct {
	Ref        agent.Ref
	Authorized bool
}

// RefOf is the old ref store's Get in one snapshot (legacy: ref/store.go:
// 199-222): the visible ref, then its members authorized as a whole. A ref
// that is missing, expired or foreign is the store's agent.ErrNotFound; one
// whose members are not all the user's answers with Authorized false, which
// is the old Get's refusal and raises no counter (DESIGN 6.4 "Agent ref
// counters", amendment 553).
func RefOf(sc owner.Scope, thread, ref string, now time.Time) db.Read[RefRead] {
	return func(q db.Query) (RefRead, error) {
		r, err := agentstore.Refs{}.Get(sc, thread, ref, now)(q)
		if err != nil {
			return RefRead{}, err
		}
		_, err = agentstore.Membership{}.Authorized(sc, r.AssetIDs)(q)
		switch {
		case err == nil:
			return RefRead{Ref: r, Authorized: true}, nil
		case errors.Is(err, agent.ErrUnauthorized):
			return RefRead{Ref: r}, nil
		default:
			return RefRead{}, err
		}
	}
}

// PinMade is a pin a create made from a ref, with that ref's sequence.
type PinMade struct {
	Pin agentstore.Pin
	Seq int64
}

// PinFromRef is the pin create of POST /agent/pins with the read of its ref
// that the old create made through the ref store's Get (legacy: pins.go
// create, ref/store.go:219): the ref's sequence comes back so agent/ops
// raises the thread's counter (amendment 553). The create refuses as before;
// the ref it copied is then read again in the same transaction.
func PinFromRef(sc owner.Scope, n agentstore.NewPin) db.Write[PinMade] {
	return func(tx db.Tx) (PinMade, error) {
		p, err := agentstore.Pins{}.Create(sc, n)(tx)
		if err != nil {
			return PinMade{}, err
		}
		r, err := agentstore.Refs{}.Get(sc, n.Thread, n.Ref, n.Now)(tx)
		if err != nil {
			return PinMade{}, fmt.Errorf("read the pinned ref: %w", err)
		}
		return PinMade{Pin: p, Seq: r.Sequence}, nil
	}
}

// PinRead is a pin with its stored snapshot authorized as a whole: Frozen is
// the snapshot when every member is still the user's active Asset (FrozenOK),
// nil otherwise.
type PinRead struct {
	Pin      agentstore.Pin
	Frozen   []id.ID
	FrozenOK bool
}

// PinSet is the old GetAgentPin and authorizedFrozenIDs in one snapshot
// (pins.go:221-262). A pin that is not the user's is the store's not-found.
func PinSet(sc owner.Scope, pin id.ID) db.Read[PinRead] {
	return func(q db.Query) (PinRead, error) {
		p, err := agentstore.Pins{}.Get(sc, pin)(q)
		if err != nil {
			return PinRead{}, err
		}
		out := PinRead{Pin: p}
		ids := append([]id.ID(nil), p.AssetIDs...)
		if _, err := (agentstore.Membership{}).Authorized(sc, ids)(q); err == nil {
			out.Frozen, out.FrozenOK = ids, true
		}
		return out, nil
	}
}

// Assets is the old Library.Assets: the ids authorized as a whole, then each
// member's row in the order given (a page of a ref or pin snapshot).
// TODO(port): the old read was one statement (GetAssetsByIDsForOwner,
// assets_00.sql:59) in no order; the rows are asset-core's, read here by its
// own ActiveByID after the authorization, which already proved each one an
// active Asset of the user.
func Assets(sc owner.Scope, ids []id.ID) db.Read[[]assetstore.Asset] {
	return func(q db.Query) ([]assetstore.Asset, error) {
		ok, err := agentstore.Membership{}.Authorized(sc, ids)(q)
		if err != nil {
			return nil, err
		}
		out := make([]assetstore.Asset, 0, len(ok))
		for _, a := range ok {
			row, err := assetstore.Assets{}.ActiveByID(q, a)
			if err != nil {
				return nil, fmt.Errorf("read asset %s: %w", a, err)
			}
			out = append(out, row)
		}
		return out, nil
	}
}

// AssetFilter is the old core.AssetFilter with the Event of filter_assets
// (tools/asset_filter.go:69-77): every condition is nil or empty when unset.
type AssetFilter struct {
	DateFrom, DateTo *time.Time
	AssetType        *string
	FilenameContains *string
	Composition      string
	StackMembership  string
	StackKinds       []string
	Rating           *int32
	Liked            *bool
	Place            *string
	CameraModel      *string
	LensModel        *string
	AlbumID          *int32
	TagNames         []string
	Event            string
	Limit            int64
}

// Filter is the old FilterAssetIDs and EventAssetIDs: a non-blank Event is
// the Event's ordered Assets cut to Limit and nothing else is read; otherwise
// a named album must be the user's (agent.ErrNotFound) and the block
// GetMediaItemRefsUnified answers the primary Asset of each media item.
func Filter(sc owner.Scope, f AssetFilter) db.Read[[]id.ID] {
	return func(q db.Query) ([]id.ID, error) {
		user, err := userOf(sc)
		if err != nil {
			return nil, err
		}
		if f.Event != "" {
			ids, err := browsestore.Browse{}.EventAssets(sc, f.Event)(q)
			if err != nil {
				return nil, err
			}
			if int64(len(ids)) > f.Limit {
				ids = ids[:f.Limit]
			}
			return ids, nil
		}
		if f.AlbumID != nil {
			if _, err := (albumstore.Albums{}).Get(sc, album.ID(*f.AlbumID))(q); err != nil {
				return nil, fmt.Errorf("%w: album %d: %w", agent.ErrNotFound, *f.AlbumID, err)
			}
		}
		return mediaItemRefs(q, user, f)
	}
}

// PersonAssets is the old SearchPeople: block GetAssetIDsByPersonIDs.
func PersonAssets(sc owner.Scope, people []int32, limit int64) db.Read[[]id.ID] {
	return func(q db.Query) ([]id.ID, error) {
		user, err := userOf(sc)
		if err != nil {
			return nil, err
		}
		return assetIDsByPersonIDs(q, user, people, limit)
	}
}

// SaveTargetRead is what save_music_playlist reads before its prepare: the
// selection's tracks and, when a playlist is named, that playlist.
type SaveTargetRead struct {
	Tracks   []MusicTrack
	Playlist *musiccompose.Playlist
}

// SaveTarget is the old MusicTracks and GetMusicPlaylist in one snapshot
// (tools/music.go:104-178): every member a live track of the user, in order,
// and the named playlist (zero id: none).
func SaveTarget(sc owner.Scope, ids []id.ID, playlist id.ID) db.Read[SaveTargetRead] {
	return func(q db.Query) (SaveTargetRead, error) {
		tracks, err := MusicTracks(sc, ids)(q)
		if err != nil {
			return SaveTargetRead{}, err
		}
		out := SaveTargetRead{Tracks: tracks}
		if !playlist.IsZero() {
			p, err := musiccompose.Playlists{}.Get(sc, playlist)(q)
			if err != nil {
				return SaveTargetRead{}, err
			}
			out.Playlist = &p
		}
		return out, nil
	}
}
