package store

import (
	"encoding/json"
	"errors"
	"fmt"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/duplicate"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
)

// ErrScope is a detection asked in the scope of one user: a run replaces the
// pending groups of a whole Repository, which only the administrator's scope
// (everyone) or a loop's (system) may do (legacy: the detect route is
// administrator-only).
var ErrScope = errors.New("duplicate: a detection is repository-wide")

func noRows(err error) bool { return errors.Is(err, db.ErrNoRows) }

func parseID(s string) (id.ID, error) {
	v, err := id.Parse(s)
	if err != nil {
		return id.ID{}, fmt.Errorf("duplicate store: bad identifier %q: %w", s, err)
	}
	return v, nil
}

func optID(s *string) (id.ID, error) {
	if s == nil {
		return id.ID{}, nil
	}
	return parseID(*s)
}

// optText is an optional identifier as a parameter: nil for the zero id.
func optText(i id.ID) *string {
	if i.IsZero() {
		return nil
	}
	s := i.String()
	return &s
}

// ownerArg is the owner filter a statement binds from the scope (INV-07): NULL
// for Everyone and System, the user's id for an Of scope. The invalid scope
// sees nothing, so ok is false.
func ownerArg(scope owner.Scope) (arg *int64, ok bool) {
	if u, one := scope.User(); one {
		v := int64(u)
		return &v, true
	}
	if scope.IsEveryone() || scope.IsSystem() {
		return nil, true
	}
	return nil, false
}

// groupRow is the columns of a group, as GetGroup and ListGroups read them:
// their rows convert to it.
type groupRow struct {
	GroupID                  string
	RepositoryID             string
	OwnerID                  *int64
	Method                   string
	Status                   string
	AssetCount               int64
	TotalSize                int64
	RecommendedKeeperAssetID *string
	KeeperAssetID            *string
	DetectionVersion         string
	DetectedAt               db.Time
	ResolvedAt               db.Time
	MergeChanges             *string
	Superseded               int64
}

func groupOf(r groupRow) (duplicate.Group, error) {
	g := duplicate.Group{
		AssetCount: r.AssetCount, TotalSize: r.TotalSize, DetectionVersion: r.DetectionVersion,
		Method: duplicate.Method(r.Method), Status: duplicate.State(r.Status), DetectedAt: r.DetectedAt.Time,
	}
	var err error
	if g.ID, err = parseID(r.GroupID); err != nil {
		return g, err
	}
	if g.Repository, err = parseID(r.RepositoryID); err != nil {
		return g, err
	}
	if g.Recommended, err = optID(r.RecommendedKeeperAssetID); err != nil {
		return g, err
	}
	if g.Keeper, err = optID(r.KeeperAssetID); err != nil {
		return g, err
	}
	if r.OwnerID != nil {
		g.Owner = owner.UserID(*r.OwnerID)
	}
	if !g.Status.Valid() {
		return g, fmt.Errorf("duplicate store: group %s has status %q", r.GroupID, r.Status)
	}
	if r.ResolvedAt.Valid {
		t := r.ResolvedAt.Time
		g.ResolvedAt = &t
	}
	if r.MergeChanges != nil {
		g.Changes = new(duplicate.Changes)
		if err := json.Unmarshal([]byte(*r.MergeChanges), g.Changes); err != nil {
			return g, fmt.Errorf("decode what the merge of group %s did: %w", r.GroupID, err)
		}
	}
	g.Superseded = r.Superseded != 0
	return g, nil
}

// loadGroup reads a group by its id, unscoped, and reads one outside the
// caller's scope as no row: the scope's Absent (amendment 524), so a foreign
// group is not told apart from an absent one and the decision steps Absent.
func loadGroup(q db.Query, sc owner.Scope, gid id.ID) (duplicate.Group, bool, error) {
	r, err := getGroup(q, getGroupParams{GroupID: gid.String()})
	if noRows(err) {
		return duplicate.Group{}, false, nil
	}
	if err != nil {
		return duplicate.Group{}, false, fmt.Errorf("read duplicate group %s: %w", gid, err)
	}
	g, err := groupOf(groupRow(r))
	if err != nil {
		return duplicate.Group{}, false, err
	}
	if !sc.Sees(g.Owner) {
		return duplicate.Group{}, false, nil
	}
	return g, true, nil
}

func loadMembers(q db.Query, gid id.ID) ([]duplicate.Member, error) {
	rows, err := listMembers(q, listMembersParams{GroupID: gid.String()})
	if err != nil {
		return nil, fmt.Errorf("load group members: %w", err)
	}
	out := make([]duplicate.Member, 0, len(rows))
	for _, r := range rows {
		a, err := parseID(r.AssetID)
		if err != nil {
			return nil, err
		}
		out = append(out, duplicate.Member{Asset: a, Role: duplicate.Role(r.Role), FileSize: r.FileSize, Path: r.Path, Lifecycle: asset.LifecycleState(r.LifecycleState)})
	}
	return out, nil
}

func loadEdges(q db.Query, gid id.ID) ([]duplicate.Edge, error) {
	rows, err := listEdges(q, listEdgesParams{GroupID: gid.String()})
	if err != nil {
		return nil, fmt.Errorf("load group edges: %w", err)
	}
	out := make([]duplicate.Edge, 0, len(rows))
	for _, r := range rows {
		e := duplicate.Edge{Method: duplicate.Method(r.Method), Distance: r.Distance, Confidence: r.Confidence}
		var err error
		if e.A, err = parseID(r.AssetIDA); err != nil {
			return nil, err
		}
		if e.B, err = parseID(r.AssetIDB); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, nil
}
