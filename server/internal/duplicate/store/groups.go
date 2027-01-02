// Package store is the store of the duplicate unit: the schema of its three
// tables and the only writer of them (DESIGN 5.4, 6.3). Groups is the only Go
// writer of duplicate_groups, duplicate_group_assets and duplicate_group_edges
// (machine duplicate-group); every transition is one write transaction of the
// form load, decide (a pure function of internal/duplicate, through its table),
// apply, and a merge composes the writers of the earlier units that own the
// tables it touches (album memberships, tags, an Asset's rating, like and
// description; followers.tsv, kind compose). Every function takes an
// owner.Scope first (INV-07).
package store

import (
	"errors"
	"fmt"

	albumstore "lumilio.dev/server/internal/album/store"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/duplicate"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
)

// Groups is the only Go writer of the duplicate tables: machine
// duplicate-group.
type Groups struct{}

var (
	assets = assetstore.Assets{}
	tags   = assetstore.Tags{}
)

// Scan is what detection reads of a Repository: its photos with a stored
// perceptual hash and the stack each belongs to.
type Scan struct {
	Candidates []duplicate.Candidate
	// StackOf maps an Asset to its presentation stack, or to its media item
	// when it has none.
	StackOf map[id.ID]id.ID
}

// Candidates reads the active photos of the Repository that have a primary
// perceptual hash, and the stack membership of the Assets, in the scope's
// partition (legacy: ListPHashEmbeddingsForRepository,
// GetStackMembershipForRepository).
func (Groups) Candidates(sc owner.Scope, repository id.ID) db.Read[Scan] {
	return func(q db.Query) (Scan, error) {
		out := Scan{StackOf: map[id.ID]id.ID{}}
		arg, ok := ownerArg(sc)
		if !ok {
			return out, nil
		}
		photos, err := candidatePhotos(q, candidatePhotosParams{RepositoryID: repository.String(), OwnerID: arg})
		if err != nil {
			return Scan{}, fmt.Errorf("read duplicate candidates: %w", err)
		}
		for _, r := range photos {
			c := duplicate.Candidate{Owner: owner.UserID(r.OwnerID), FileSize: r.FileSize, Taken: r.TakenTime.Time, Upload: r.UploadTime.Time, Vector: r.Vector}
			if c.Asset, err = parseID(r.AssetID); err != nil {
				return Scan{}, err
			}
			if r.Rating != nil {
				c.Rating = *r.Rating
			}
			out.Candidates = append(out.Candidates, c)
		}
		stacks, err := candidateStacks(q, candidateStacksParams{RepositoryID: repository.String(), OwnerID: arg})
		if err != nil {
			return Scan{}, fmt.Errorf("read duplicate candidate stacks: %w", err)
		}
		for _, r := range stacks {
			a, err := parseID(r.AssetID)
			if err != nil {
				return Scan{}, err
			}
			st, err := parseID(r.StackID)
			if err != nil {
				return Scan{}, err
			}
			out.StackOf[a] = st
		}
		return out, nil
	}
}

// Replace is the detect column for one Repository: each pending group of the
// Repository goes (pending x detect -> Absent; the resolved ones stay, so the
// user keeps the trail of what was decided) and each draft becomes a new group
// (Absent x detect -> pending), in one transaction (legacy:
// DetectForRepository, whose graph swap is atomic). Every row is stepped, and
// the status a draft is inserted with is the one its step chose. The answer
// is how many groups it inserted.
func (Groups) Replace(sc owner.Scope, repository id.ID, drafts []duplicate.Draft) db.Write[int] {
	return func(tx db.Tx) (int, error) {
		if !sc.IsEveryone() && !sc.IsSystem() {
			return 0, ErrScope
		}
		pending, err := pendingGroupIDs(tx, pendingGroupIDsParams{RepositoryID: repository.String()})
		if err != nil {
			return 0, fmt.Errorf("read pending duplicate groups: %w", err)
		}
		for _, r := range pending {
			if _, err := duplicate.DecideDetect(duplicate.Pending); err != nil {
				return 0, err
			}
			if err := deletePendingGroup(tx, deletePendingGroupParams(r)); err != nil {
				return 0, fmt.Errorf("clear pending duplicate group %s: %w", r.GroupID, err)
			}
		}
		now := db.TimeOf(tx.Now())
		for _, d := range drafts {
			status, err := duplicate.DecideDetect(duplicate.Absent)
			if err != nil {
				return 0, err
			}
			gid := tx.NewID()
			var user *int64
			if d.Owner > 0 {
				u := int64(d.Owner)
				user = &u
			}
			if err := insertGroup(tx, insertGroupParams{
				GroupID: gid.String(), RepositoryID: repository.String(), OwnerID: user, Method: string(d.Method), Status: string(status),
				AssetCount: int64(len(d.Members)), TotalSize: d.TotalSize, RecommendedKeeperAssetID: optText(d.Recommended),
				DetectionVersion: duplicate.DetectionVersion, DetectedAt: now,
			}); err != nil {
				return 0, fmt.Errorf("insert duplicate group: %w", err)
			}
			for _, m := range d.Members {
				if err := insertMember(tx, insertMemberParams{GroupID: gid.String(), AssetID: m.Asset.String(), Role: string(m.Role), FileSize: m.FileSize}); err != nil {
					return 0, fmt.Errorf("insert duplicate group member: %w", err)
				}
			}
			for _, e := range d.Edges {
				if err := insertEdge(tx, insertEdgeParams{
					GroupID: gid.String(), AssetIDA: e.A.String(), AssetIDB: e.B.String(), Method: string(e.Method), Distance: e.Distance, Confidence: e.Confidence,
				}); err != nil {
					return 0, fmt.Errorf("insert duplicate group edge: %w", err)
				}
			}
		}
		return len(drafts), nil
	}
}

// Get reads a group with its members and edges (legacy: GetGroup); a group that
// does not exist or that the scope does not see is duplicate.ErrNotFound.
func (Groups) Get(sc owner.Scope, gid id.ID) db.Read[duplicate.Detail] {
	return func(q db.Query) (duplicate.Detail, error) {
		g, ok, err := loadGroup(q, sc, gid)
		if err != nil {
			return duplicate.Detail{}, err
		}
		if !ok {
			return duplicate.Detail{}, duplicate.ErrNotFound
		}
		members, err := loadMembers(q, gid)
		if err != nil {
			return duplicate.Detail{}, err
		}
		edges, err := loadEdges(q, gid)
		if err != nil {
			return duplicate.Detail{}, err
		}
		return duplicate.Detail{Group: g, Members: members, Edges: edges}, nil
	}
}

// Query is the filter and page of a list. Limit and Offset are as the caller
// normalized them.
type Query struct {
	// Repository is the zero id for every Repository.
	Repository id.ID
	// Status is "" for every status.
	Status        duplicate.State
	Limit, Offset int64
}

// Page is one page of groups, without their edges, and the count of every
// group the filter matches.
type Page struct {
	Groups []duplicate.Detail
	Total  int64
}

// List reads a page of groups, pending ones newest first and resolved ones by
// their resolution time (legacy: ListDuplicateGroups, CountDuplicateGroups).
func (Groups) List(sc owner.Scope, qy Query) db.Read[Page] {
	return func(q db.Query) (Page, error) {
		arg, ok := ownerArg(sc)
		if !ok {
			return Page{}, nil
		}
		var status *string
		if qy.Status != "" {
			v := string(qy.Status)
			status = &v
		}
		repo := optText(qy.Repository)
		total, err := countGroups(q, countGroupsParams{RepositoryID: repo, OwnerID: arg, Status: status})
		if err != nil {
			return Page{}, fmt.Errorf("count duplicate groups: %w", err)
		}
		rows, err := listGroups(q, listGroupsParams{RepositoryID: repo, OwnerID: arg, Status: status, Limit: qy.Limit, Offset: qy.Offset})
		if err != nil {
			return Page{}, fmt.Errorf("list duplicate groups: %w", err)
		}
		page := Page{Total: total.Total}
		for _, r := range rows {
			g, err := groupOf(groupRow(r))
			if err != nil {
				return Page{}, err
			}
			members, err := loadMembers(q, g.ID)
			if err != nil {
				return Page{}, err
			}
			page.Groups = append(page.Groups, duplicate.Detail{Group: g, Members: members})
		}
		return page, nil
	}
}

// Summary reads the metrics of the Utilities card, in the scope and optionally
// of one Repository (legacy: GetDuplicateSummary).
func (Groups) Summary(sc owner.Scope, repository id.ID) db.Read[duplicate.Summary] {
	return func(q db.Query) (duplicate.Summary, error) {
		arg, ok := ownerArg(sc)
		if !ok {
			return duplicate.Summary{}, nil
		}
		r, err := summary(q, summaryParams{RepositoryID: optText(repository), OwnerID: arg})
		if err != nil {
			return duplicate.Summary{}, fmt.Errorf("duplicate summary: %w", err)
		}
		s := duplicate.Summary{
			PendingGroups: r.PendingGroups, MergedGroups: r.MergedGroups, DismissedGroups: r.DismissedGroups,
			PendingAssets: r.PendingAssets, RecoverableAssets: r.RecoverableAssets, RecoverableBytes: r.RecoverableBytes,
		}
		if r.LastDetectedAt.Valid {
			t := r.LastDetectedAt.Time
			s.LastDetectedAt = &t
		}
		return s, nil
	}
}

// Members reads the active Assets of the groups, keyed by Asset; an Asset that
// is no longer active (trashed by a merge, or purged) is left out, so its group
// renders without it (legacy: MemberAssets). An Asset the scope does not see is
// left out like one that is not found (INV-07).
func (Groups) Members(sc owner.Scope, groups []duplicate.Detail) db.Read[map[id.ID]assetstore.Asset] {
	return func(q db.Query) (map[id.ID]assetstore.Asset, error) {
		out := map[id.ID]assetstore.Asset{}
		for _, d := range groups {
			for _, m := range d.Members {
				if _, done := out[m.Asset]; done {
					continue
				}
				a, err := assets.ActiveByID(q, m.Asset)
				if errors.Is(err, assetstore.ErrNotFound) {
					continue
				}
				if err != nil {
					return nil, err
				}
				if !sc.Sees(a.Owner) {
					continue
				}
				out[m.Asset] = a
			}
		}
		return out, nil
	}
}

// MergeFacts reads what a merge decides on before the Delete (legacy:
// MergeGroup up to service.go:877): the group, unscoped and read as Absent
// outside the scope (amendment 524), its members, and whether the keeper is an
// active Asset the scope sees (legacy: GetAssetByID, assets_00.sql:46-48).
// Whether a Delete is registered is the caller's fact; Trash is false here.
// A request without a group or a keeper reads nothing and is refused as
// CheckRequest refuses it (service.go:802-804); the service checks it first.
func (Groups) MergeFacts(sc owner.Scope, req duplicate.MergeRequest) db.Read[duplicate.MergeFacts] {
	return func(q db.Query) (duplicate.MergeFacts, error) {
		if err := duplicate.CheckRequest(req); err != nil {
			return duplicate.MergeFacts{}, err
		}
		g, ok, err := loadGroup(q, sc, req.Group)
		if err != nil || !ok {
			return duplicate.MergeFacts{}, err
		}
		members, err := loadMembers(q, g.ID)
		if err != nil {
			return duplicate.MergeFacts{}, err
		}
		active, err := activeIn(q, sc, req.Keeper)
		if err != nil {
			return duplicate.MergeFacts{}, err
		}
		return duplicate.MergeFacts{Visible: true, Status: g.Status, Method: g.Method, Members: members, KeeperActive: active}, nil
	}
}

// activeIn reports whether aid is an active Asset the scope sees.
func activeIn(q db.Query, sc owner.Scope, aid id.ID) (bool, error) {
	a, err := assets.ActiveByID(q, aid)
	if errors.Is(err, assetstore.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("load asset %s: %w", aid, err)
	}
	return sc.Sees(a.Owner), nil
}

// Merged is the answer of a merge.
type Merged struct {
	Group      id.ID
	Keeper     id.ID
	Duplicates []id.ID
	Recovered  int64
}

// Merge is the write of a merge, after the duplicates' files went to the
// trash: in one transaction the group is read again and decided again
// (questions.md E89; duplicate.DecideMergeWrite): a group a detection replaced
// meanwhile, or one a concurrent merge or dismissal resolved, is refused 409;
// a keeper that is no longer an active Asset, or a duplicate whose row is
// gone, is the internal error of E90, the group left pending. Otherwise the
// duplicates' albums, tags, rating, like and description flow onto the keeper
// by the policy, the roles are set and the group takes the state the decision
// chose (legacy: MergeGroup stage 2), with what the keeper gained, for Undo.
//
// The faces of a duplicate are not moved: that is the policy flag Faces for a
// group of method exact, which detection never makes, so no group admits it
// (duplicate.MergePlan.Faces is never true for any group detection makes;
// legacy: MergeFaceClustersForDuplicate).
func (Groups) Merge(sc owner.Scope, plan duplicate.MergePlan) db.Write[Merged] {
	return func(tx db.Tx) (Merged, error) {
		g, visible, err := loadGroup(tx, sc, plan.Group)
		if err != nil {
			return Merged{}, err
		}
		facts := duplicate.WriteFacts{Visible: visible, Status: g.Status, DuplicatesPresent: true}
		var keeper assetstore.Asset
		var dups []duplicate.Holder
		if visible && g.Status == duplicate.Pending {
			keeper, facts.KeeperActive, err = readKeeper(tx, sc, plan.Keeper)
			if err != nil {
				return Merged{}, err
			}
			dups, facts.DuplicatesPresent, err = readDuplicates(tx, sc, plan.Duplicates)
			if err != nil {
				return Merged{}, err
			}
		}
		to, err := duplicate.DecideMergeWrite(facts)
		if err != nil {
			return Merged{}, err
		}
		before, err := keeperFacts(tx, keeper)
		if err != nil {
			return Merged{}, err
		}
		for _, d := range plan.Duplicates {
			if plan.Policy.Albums {
				if err := albumstore.CopyMemberships(tx, d, plan.Keeper); err != nil {
					return Merged{}, fmt.Errorf("merge albums for %s: %w", d, err)
				}
			}
			if plan.Policy.Tags {
				if err := tags.Merge(tx, d, plan.Keeper); err != nil {
					return Merged{}, fmt.Errorf("merge tags for %s: %w", d, err)
				}
			}
		}
		out := duplicate.Gather(before.Holder, dups, plan.Policy).Apply(before.Holder, keeper.SpecificMetadata)
		if out.RatingSet {
			if err := assets.SetRating(tx, plan.Keeper, out.Rating); err != nil {
				return Merged{}, fmt.Errorf("apply keeper preferences: %w", err)
			}
		}
		if out.LikedSet {
			if err := assets.SetLiked(tx, plan.Keeper, out.Liked); err != nil {
				return Merged{}, fmt.Errorf("apply keeper preferences: %w", err)
			}
		}
		if out.SpecificSet {
			if err := assets.SetSpecificMetadata(tx, plan.Keeper, []byte(out.Specific)); err != nil {
				return Merged{}, fmt.Errorf("apply keeper preferences: %w", err)
			}
		}
		changes, err := changesSince(tx, plan.Keeper, before)
		if err != nil {
			return Merged{}, err
		}
		if err := setMergedRoles(tx, setMergedRolesParams{KeeperAssetID: plan.Keeper.String(), GroupID: plan.Group.String()}); err != nil {
			return Merged{}, fmt.Errorf("update keeper role: %w", err)
		}
		n, err := markMerged(tx, markMergedParams{
			Status: string(to), KeeperAssetID: optText(plan.Keeper), ResolvedAt: db.TimeOf(tx.Now()), MergeChanges: &changes, GroupID: plan.Group.String(),
		})
		if err != nil {
			return Merged{}, fmt.Errorf("mark group merged: %w", err)
		}
		if n != 1 {
			return Merged{}, fmt.Errorf("mark group merged: %d rows for the pending group %s", n, plan.Group)
		}
		return Merged{Group: plan.Group, Keeper: plan.Keeper, Duplicates: plan.Duplicates, Recovered: plan.RecoveredBytes()}, nil
	}
}

// readKeeper reads the keeper inside the merge's write: ok is false when it is
// no longer an active Asset the scope sees (legacy: service.go:893-896).
func readKeeper(tx db.Tx, sc owner.Scope, aid id.ID) (assetstore.Asset, bool, error) {
	a, err := assets.ActiveByID(tx, aid)
	if errors.Is(err, assetstore.ErrNotFound) {
		return assetstore.Asset{}, false, nil
	}
	if err != nil {
		return assetstore.Asset{}, false, fmt.Errorf("load keeper asset: %w", err)
	}
	if !sc.Sees(a.Owner) {
		return assetstore.Asset{}, false, nil
	}
	return a, true, nil
}

// readDuplicates reads the user facts of the duplicates, in any lifecycle
// state (they are in the trash by now): ok is false when one has no row the
// scope sees (legacy: GetAssetByIDAny, service.go:1035-1037).
func readDuplicates(tx db.Tx, sc owner.Scope, ids []id.ID) ([]duplicate.Holder, bool, error) {
	out := make([]duplicate.Holder, 0, len(ids))
	for _, d := range ids {
		a, err := assets.ByID(tx, d)
		if errors.Is(err, assetstore.ErrNotFound) {
			return nil, false, nil
		}
		if err != nil {
			return nil, false, fmt.Errorf("load duplicate %s: %w", d, err)
		}
		if !sc.Sees(a.Owner) {
			return nil, false, nil
		}
		out = append(out, duplicate.Holder{Rating: a.Rating, Liked: a.Liked, Description: duplicate.DescriptionOf(a.SpecificMetadata)})
	}
	return out, true, nil
}

// Dismiss is the dismiss column: a pending group the scope sees takes the
// state the decision chose (legacy: DismissGroup). The decision is made in the
// transaction, so of a merge and a dismissal racing for one group the later is
// refused; a group outside the scope is Absent (amendment 524).
func (Groups) Dismiss(sc owner.Scope, gid id.ID) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) {
		g, ok, err := loadGroup(tx, sc, gid)
		if err != nil {
			return struct{}{}, err
		}
		to, err := duplicate.DecideDismiss(ok, g.Status)
		if err != nil {
			return struct{}{}, err
		}
		n, err := markDismissed(tx, markDismissedParams{Status: string(to), ResolvedAt: db.TimeOf(tx.Now()), GroupID: gid.String()})
		if err != nil {
			return struct{}{}, fmt.Errorf("mark group dismissed: %w", err)
		}
		if n != 1 {
			return struct{}{}, fmt.Errorf("mark group dismissed: %d rows for the pending group %s", n, gid)
		}
		return struct{}{}, nil
	}
}
