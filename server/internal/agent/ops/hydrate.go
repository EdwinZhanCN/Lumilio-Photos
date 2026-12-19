package ops

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"lumilio.dev/server/internal/agent"
	agentcompose "lumilio.dev/server/internal/agent/compose"
	agentstore "lumilio.dev/server/internal/agent/store"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/search"
)

// Hydrated is a pin with the Assets it serves now.
type Hydrated struct {
	Pin      agentstore.Pin
	IDs      []id.ID
	Source   string
	Fallback string
	// LastRefresh is the instant of a replay that answered, else the pin's
	// stored instant; zero when none.
	LastRefresh time.Time
	// Replayed says a live replay answered: the route writes LastRefresh.
	Replayed bool
}

// hydrate is the old AssetIDsWithMeta (DESIGN 6.3, "The agent's reads and
// writes"; pins.go:221-262): the pin and its authorized snapshot in one
// snapshot, the decision, the replay outside it, then the live set, the
// frozen one when it is the user's, or ErrNotFound.
func (s *Service) hydrate(r *catalog.Reader, dl wait.Deadline, user owner.UserID, pid id.ID) (Hydrated, error) {
	sc := owner.Of(user)
	pr, err := view(r, dl, agentcompose.PinSet(sc, pid))
	if err != nil {
		return Hydrated{}, notFound(err)
	}
	pin := pr.Pin
	h, err := agent.DecideHydration(pin.Mode, pin.Plan, int64(user))
	if err != nil {
		return Hydrated{}, notFound(err)
	}
	if h.Replay {
		var plan agent.Plan
		if json.Unmarshal(pin.Plan, &plan) == nil {
			if ids, err := s.replay(r, dl, sc, plan); err == nil {
				return Hydrated{Pin: pin, IDs: ids, Source: agent.HydrationSource(pin.Mode, true),
					LastRefresh: s.cfg.Clock.Now(), Replayed: true}, nil
			}
		}
	}
	if !pr.FrozenOK {
		return Hydrated{}, notFound(errors.New("pin snapshot is not the user's"))
	}
	out := Hydrated{Pin: pin, IDs: pr.Frozen, Source: agent.HydrationSource(pin.Mode, false), LastRefresh: pin.LastRefresh}
	if pin.Mode == agent.PinLive {
		out.Fallback = h.Fallback
	}
	return out, nil
}

// touch writes a replay's instant on the pin (event HO): its error is logged
// and the route answers anyway, as the old ignored `_ =` (pins.go:242-245).
func (s *Service) touch(dl wait.Deadline, user owner.UserID, h Hydrated) {
	if !h.Replayed {
		return
	}
	if _, err := foreground(s, dl, agentstore.Pins{}.Refreshed(owner.Of(user), h.Pin.ID, h.LastRefresh)); err != nil {
		s.cfg.Log.Warn("agent pin refresh not recorded", "pin", h.Pin.ID.String(), "error", err)
	}
}

// semanticReplay is the payload of a search_semantic plan (pins.go:285-292).
type semanticReplay struct {
	Query           string            `json:"query"`
	Strictness      search.Strictness `json:"strictness"`
	ProfileVersion  string            `json:"profile_version"`
	ModelVersion    string            `json:"model_version"`
	IndexVersion    string            `json:"index_version"`
	LanguageVersion string            `json:"language_version"`
}

// replayLimit is what every replay reads: the ref cap, with no one more
// (DESIGN 6.3 "The replay of a plan", amendment 554; legacy: pins.go:350,
// :366, :372, :387). The +1 is the producer tools', which tell a truncated
// result.
const replayLimit = agent.MaxSnapshotSize

// replay runs a replayable plan again (pins.go:337-381): the filter, the
// people, or a search, each read at replayLimit.
func (s *Service) replay(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, plan agent.Plan) ([]id.ID, error) {
	var ids []id.ID
	var err error
	switch plan.Op {
	case "filter_assets":
		ids, err = s.replayFilter(r, dl, sc, plan.Payload)
	case "search_semantic":
		var p semanticReplay
		if json.Unmarshal(plan.Payload, &p) != nil || p.Query == "" {
			return nil, fmt.Errorf("%w: invalid semantic replay payload", agent.ErrInvalid)
		}
		if p.IndexVersion == "" || plan.EmbeddingIndexVersion != p.IndexVersion {
			return nil, fmt.Errorf("%w: semantic replay index version mismatch", agent.ErrInvalid)
		}
		var meta search.SetMeta
		ids, meta, err = s.cfg.Search.SemanticSet(dl.Within(wait.SearchRequest), sc, p.Query, p.Strictness, replayLimit)
		if err == nil && (meta.ProfileVersion != p.ProfileVersion || meta.ModelVersion != p.ModelVersion ||
			meta.IndexVersion != p.IndexVersion || meta.LanguageVersion != p.LanguageVersion) {
			return nil, fmt.Errorf("%w: semantic replay profile is no longer available", agent.ErrInvalid)
		}
	case "search_text":
		var p struct {
			Query string `json:"query"`
		}
		if json.Unmarshal(plan.Payload, &p) != nil || p.Query == "" {
			return nil, fmt.Errorf("%w: invalid OCR replay payload", agent.ErrInvalid)
		}
		ids, err = s.cfg.Search.TextSet(dl.Within(wait.SearchRequest), sc, p.Query, replayLimit)
	case "search_people":
		var p struct {
			PersonIDs []int32 `json:"person_ids"`
		}
		if json.Unmarshal(plan.Payload, &p) != nil || len(p.PersonIDs) == 0 {
			return nil, fmt.Errorf("%w: invalid people replay payload", agent.ErrInvalid)
		}
		ids, err = view(r, dl, agentcompose.PersonAssets(sc, p.PersonIDs, replayLimit))
	default:
		return nil, fmt.Errorf("%w: plan op %q is not replayable", agent.ErrInvalid, plan.Op)
	}
	if err != nil {
		return nil, err
	}
	if len(ids) > replayLimit {
		ids = ids[:replayLimit]
	}
	return ids, nil
}

// replayFilter is the old replayFilter (pins.go:383-481): the stored input read
// leniently (a value the tool would refuse is left out, not refused), then the
// filter, then the quality cut of pin.QualityKept.
func (s *Service) replayFilter(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, raw json.RawMessage) ([]id.ID, error) {
	var in AssetFilterInput
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, fmt.Errorf("%w: invalid filter replay payload", agent.ErrInvalid)
	}
	ids, err := view(r, dl, agentcompose.Filter(sc, replayFilterOf(in)))
	if err != nil {
		return nil, err
	}
	if len(ids) > replayLimit {
		ids = ids[:replayLimit]
	}
	if in.MinQualityPercentile == nil {
		return ids, nil
	}
	if p := *in.MinQualityPercentile; p < 1 || p > 99 {
		return nil, fmt.Errorf("%w: invalid quality percentile", agent.ErrInvalid)
	}
	scores, err := view(r, dl, agentcompose.AestheticScores(sc, ids))
	if err != nil {
		return nil, err
	}
	score := make(map[id.ID]float64, len(scores))
	for _, row := range scores {
		score[row.Asset] = row.Score
	}
	return agent.QualityKept(ids, score, *in.MinQualityPercentile)
}

// replayFilterOf is the filter a stored filter_assets input replays, read at
// replayLimit.
// TODO(port): the old replay's payload type had no event_id, so a replayed
// Event filter read the whole library; here the plan's payload is read as the
// tool read it (DESIGN 6.3, amendment 551), Event included.
func replayFilterOf(in AssetFilterInput) agentcompose.AssetFilter {
	f := agentcompose.AssetFilter{Limit: replayLimit, Event: strings.TrimSpace(in.EventID)}
	if t, err := time.Parse("2006-01-02", in.DateFrom); in.DateFrom != "" && err == nil {
		f.DateFrom = &t
	}
	if t, err := time.Parse("2006-01-02", in.DateTo); in.DateTo != "" && err == nil {
		end := t.Add(24*time.Hour - time.Nanosecond)
		f.DateTo = &end
	}
	if in.Type != "" {
		t := strings.ToUpper(in.Type)
		f.AssetType = &t
	}
	if in.Filename != "" {
		v := in.Filename
		f.FilenameContains = &v
	}
	f.Composition = strings.ToLower(strings.TrimSpace(in.Composition))
	f.StackMembership = strings.ToLower(strings.TrimSpace(in.StackMembership))
	for _, raw := range in.StackKinds {
		if k := strings.ToLower(strings.TrimSpace(raw)); k != "" {
			f.StackKinds = append(f.StackKinds, k)
		}
	}
	if in.Rating != nil {
		r := int32(*in.Rating)
		f.Rating = &r
	}
	f.Liked = in.Liked
	f.Place, f.CameraModel, f.LensModel = nonEmpty(in.Place), nonEmpty(in.Camera), nonEmpty(in.Lens)
	if in.AlbumID != nil {
		a := int32(*in.AlbumID)
		f.AlbumID = &a
	}
	if len(in.TagNames) > 0 {
		f.TagNames = in.TagNames
	}
	return f
}

// nonEmpty is v's address, or nil for the empty string.
func nonEmpty(v string) *string {
	if v == "" {
		return nil
	}
	return &v
}
