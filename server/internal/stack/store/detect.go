package store

import (
	"errors"
	"fmt"
	"time"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/stack"
)

// Detect is the stack projection of one Repository (legacy:
// ApplyAutoDetectStacksTx), one write transaction the caller owns:
//
//  1. reconcile the stored component relations with the file's own;
//  2. merge RAW and JPEG files and edited versions into one media item;
//  3. join still and motion Assets that share a content identifier;
//  4. create burst stacks, by the camera's burst identifier and then by file
//     number and time, and extend the ones a key already has;
//  5. re-pick the primary of every item a relation changed.
//
// It reads and changes the rows of the scope's owners only. When a run has
// nothing to write it writes nothing. The pipeline's stack stage and the
// route POST /api/v1/repositories/{id}/stacks/detect are its callers.
// TODO(port): the old detection also gave media_items.group_key the base name
// of a merge and the content identifier of a live photo; nothing reads the
// column and asset/store.MediaItems has no setter, so it stays unset.
func (Stacks) Detect(sc owner.Scope, repository id.ID) db.Write[Detected] {
	return func(tx db.Tx) (Detected, error) {
		if repository.IsZero() {
			// legacy: service.go:230-231, "stack projection transaction is
			// incomplete", answered 500.
			return Detected{}, errNoRepository
		}
		arg, ok := ownerArg(sc)
		if !ok {
			return Detected{}, nil
		}
		cands, err := findStructuralCandidates(tx, arg, repository)
		if err != nil {
			return Detected{}, fmt.Errorf("find structural media candidates: %w", err)
		}
		reconciled, err := reconcileRelations(tx, cands)
		if err != nil {
			return Detected{}, err
		}
		for _, cl := range stack.Clusters(cands) {
			if !cl.Merges() {
				continue
			}
			if err := mergeStructural(sc, tx, cl); err != nil {
				return Detected{}, fmt.Errorf("merge structural media item %q: %w", cl.BaseName, err)
			}
		}
		if err := joinLivePhotos(sc, tx, arg, repository); err != nil {
			return Detected{}, fmt.Errorf("live photo consistency: %w", err)
		}
		created, err := detectBursts(sc, tx, arg, repository)
		if err != nil {
			return Detected{Created: created}, err
		}
		if err := repickReconciled(tx, reconciled); err != nil {
			return Detected{Created: created}, err
		}
		return Detected{Created: created}, nil
	}
}

// Reconcile is steps 1 and 5 of Detect with nothing between them (amendment
// 549; legacy: service.go:239, 279-283, 291-307): every active photo with a
// present file in the Repository whose stored relation is not the one its file
// name gives gets it, unless the relation is a live-photo or edited-version
// one, and the items so written are re-picked. It reads file names and stored
// relations only, which exist from ingest, so the analyze commit runs it
// whether or not other first reads are outstanding. A run with nothing to
// change writes nothing.
func (Stacks) Reconcile(sc owner.Scope, repository id.ID) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) {
		if repository.IsZero() {
			return struct{}{}, errNoRepository
		}
		arg, ok := ownerArg(sc)
		if !ok {
			return struct{}{}, nil
		}
		cands, err := findStructuralCandidates(tx, arg, repository)
		if err != nil {
			return struct{}{}, fmt.Errorf("find structural media candidates: %w", err)
		}
		reconciled, err := reconcileRelations(tx, cands)
		if err != nil {
			return struct{}{}, err
		}
		return struct{}{}, repickReconciled(tx, reconciled)
	}
}

// reconcileRelations is step 1 of Detect and Reconcile (legacy:
// reconcileComponentRelationsWithQueries): each candidate whose stored
// relation differs from its file name's is written through the store's guard,
// and its item is returned as a candidate for a re-pick.
func reconcileRelations(tx db.Tx, cands []stack.Candidate) (map[id.ID]bool, error) {
	reconciled := map[id.ID]bool{}
	for _, c := range cands {
		want := stack.InitialRelation(c.Filename, "")
		if c.Relation == want {
			continue
		}
		if err := mediaItems.ReconcileRelation(tx, c.Asset, want); err != nil {
			return nil, fmt.Errorf("reconcile component relation for asset %s: %w", c.Asset, err)
		}
		reconciled[c.Item] = true
	}
	return reconciled, nil
}

// repickReconciled is step 5 of Detect and Reconcile: the primary of every
// item step 1 wrote is re-picked.
func repickReconciled(tx db.Tx, items map[id.ID]bool) error {
	for item := range items {
		if err := mediaItems.Repick(tx, item); err != nil {
			return fmt.Errorf("normalize reconciled media item %s: %w", item, err)
		}
	}
	return nil
}

// errNoRepository refuses a detection of the nil Repository id.
var errNoRepository = errors.New("stack projection transaction is incomplete")

func microsTime(t db.Time) time.Time {
	if !t.Valid {
		return time.Time{}
	}
	return t.Time
}

// findStructuralCandidates reads the active photo Assets with a present file in the
// Repository, with the media item and relation they hold (legacy:
// FindCandidatesForStackingByName), in file name order.
func findStructuralCandidates(q db.Query, ownerFilter *int64, repository id.ID) ([]stack.Candidate, error) {
	rows, err := structuralCandidates(q, structuralCandidatesParams{RepositoryID: repository.String(), OwnerID: ownerFilter})
	if err != nil {
		return nil, err
	}
	out := make([]stack.Candidate, 0, len(rows))
	for _, r := range rows {
		c := stack.Candidate{
			Relation: asset.Relation(r.Relation), Owner: owner.UserID(r.OwnerID), Filename: r.OriginalFilename,
			Taken: microsTime(r.TakenTime), Upload: microsTime(r.UploadTime), Component: len(out),
		}
		if c.Asset, err = parseID(r.AssetID); err != nil {
			return nil, err
		}
		if c.Item, err = parseID(r.MediaItemID); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

// stackPositions reads the stacks the items belong to, one per stack, with
// the lowest position held (legacy: GetStackMembershipsByMediaItemIDs), and
// how many of the items are stacked.
func stackPositions(q db.Query, items []id.ID) (positions []stack.StackPosition, stacked int, err error) {
	seen := map[id.ID]bool{}
	for _, item := range items {
		if seen[item] {
			continue
		}
		seen[item] = true
		r, err := stackPosition(q, stackPositionParams{MediaItemID: item.String()})
		if noRows(err) {
			continue
		}
		if err != nil {
			return nil, 0, err
		}
		stacked++
		kind, pos := r.StackKind, r.Position
		sid, err := parseID(r.StackID)
		if err != nil {
			return nil, 0, err
		}
		merged := false
		for i := range positions {
			if positions[i].Stack == sid {
				positions[i].Position = min(positions[i].Position, pos)
				merged = true
			}
		}
		if !merged {
			positions = append(positions, stack.StackPosition{Stack: sid, State: stack.StateOf(stack.Kind(kind)), Position: pos})
		}
	}
	return positions, stacked, nil
}

// mergeStructural makes one media item of a cluster (legacy:
// mergeStructuralMediaItemTx): the target's item keeps its record, takes every
// component of the other items, and a single shared stack membership moves to
// it. Items of two stacks are left alone.
func mergeStructural(sc owner.Scope, tx db.Tx, cl stack.Cluster) error {
	if len(cl.Members) < 2 {
		return nil
	}
	target := stack.MergeTarget(cl.Members)
	targetItem, ok, err := mediaItems.ForAsset(tx, target.Asset)
	if err != nil || !ok {
		return err
	}
	var all, sources []id.ID
	have := map[id.ID]bool{}
	for _, m := range cl.Members {
		it, ok, err := mediaItems.ForAsset(tx, m.Asset)
		if err != nil {
			return err
		}
		if !ok || have[it.ID] {
			continue
		}
		have[it.ID] = true
		all = append(all, it.ID)
		if it.ID != targetItem.ID {
			sources = append(sources, it.ID)
		}
	}
	positions, _, err := stackPositions(tx, all)
	if err != nil {
		return err
	}
	plan, err := stack.DecideMerge(positions)
	if err != nil || plan.Skip {
		return err
	}
	ch := change{Owner: target.Owner, Reason: reasonMerged}
	if plan.Keep != nil {
		ch.DropItems = all
		ch.Add = []placement{{Stack: plan.Keep.Stack, Item: targetItem.ID, Position: plan.Keep.Position}}
	}
	if err := applyMembers(sc, tx, ch); err != nil {
		return err
	}
	// Every component of the other items moves, not just the photos, so an
	// already joined live photo motion stays with its still.
	for _, source := range sources {
		comps, err := mediaItems.Components(tx, source)
		if err != nil {
			return err
		}
		for _, c := range comps {
			if err := mediaItems.Attach(tx, targetItem.ID, c.Asset, c.Relation, c.Position); err != nil {
				return err
			}
		}
	}
	for i, m := range cl.Members {
		if err := mediaItems.Attach(tx, targetItem.ID, m.Asset, stack.MergeRelation(m.Filename), int64(i)); err != nil {
			return err
		}
	}
	if err := setKind(tx, targetItem.ID); err != nil {
		return err
	}
	if err := mediaItems.Repick(tx, targetItem.ID); err != nil {
		return err
	}
	if plan.Keep != nil {
		return normalize(sc, tx, plan.Keep.Stack)
	}
	return nil
}

// setKind makes an item a live photo while it has a motion component and a
// photo otherwise (legacy: UpdateMediaItemAfterStructuralMerge).
func setKind(tx db.Tx, item id.ID) error {
	comps, err := mediaItems.Components(tx, item)
	if err != nil {
		return err
	}
	kind := asset.KindPhoto
	for _, c := range comps {
		if c.Relation == asset.RelLivePhotoVideo {
			kind = asset.KindLivePhoto
		}
	}
	return mediaItems.SetKind(tx, item, kind)
}

// joinLivePhotos joins the still/motion pairs of the Repository that share a
// content identifier and were never matched (legacy:
// runLivePhotoConsistencyWithQueries).
func joinLivePhotos(sc owner.Scope, tx db.Tx, ownerFilter *int64, repository id.ID) error {
	rows, err := livePhotoCandidates(tx, livePhotoCandidatesParams{RepositoryID: repository.String(), OwnerID: ownerFilter})
	if err != nil {
		return err
	}
	live := make([]stack.LiveRow, 0, len(rows))
	for _, r := range rows {
		l := stack.LiveRow{Owner: owner.UserID(r.OwnerID), Type: asset.Type(r.AssetType), Identifier: r.ContentIdentifier}
		if l.Asset, err = parseID(r.AssetID); err != nil {
			return err
		}
		if l.Item, err = parseID(r.MediaItemID); err != nil {
			return err
		}
		live = append(live, l)
	}
	for _, p := range stack.LivePairs(live) {
		if err := joinLive(sc, tx, p); err != nil {
			return fmt.Errorf("match live photo pair %q: %w", p.Identifier, err)
		}
	}
	return nil
}

// joinLive joins one pair into the still's media item (legacy:
// matchLivePhotoPairTx).
func joinLive(sc owner.Scope, tx db.Tx, p stack.LivePair) error {
	photo, ok, err := mediaItems.ForAsset(tx, p.Photo)
	if err != nil {
		return err
	}
	video, vok, err := mediaItems.ForAsset(tx, p.Video)
	if err != nil {
		return err
	}
	if !ok || !vok {
		return fmt.Errorf("%w: a live photo pair has no media item", stack.ErrNoMediaItem)
	}
	positions, stacked, err := stackPositions(tx, []id.ID{photo.ID, video.ID})
	if err != nil {
		return err
	}
	join, err := stack.DecideLiveJoin(photo.ID == video.ID, stacked, positions)
	if err != nil || join.Skip {
		return err
	}
	if err := mediaItems.Attach(tx, photo.ID, p.Photo, asset.RelLivePhotoStill, 0); err != nil {
		return err
	}
	if err := mediaItems.Attach(tx, photo.ID, p.Video, asset.RelLivePhotoVideo, 1); err != nil {
		return err
	}
	if err := mediaItems.SetKind(tx, photo.ID, asset.KindLivePhoto); err != nil {
		return err
	}
	if err := mediaItems.Repick(tx, photo.ID); err != nil {
		return err
	}
	for _, s := range join.Stacks {
		if err := normalize(sc, tx, s.Stack); err != nil {
			return err
		}
	}
	return applyMembers(sc, tx, change{Owner: photo.Owner, Reason: reasonLivePhoto})
}

// findBurstCandidates reads the photo media items of the Repository in no stack
// whose primary Asset is active (legacy: FindMediaItemsForBurstDetection).
func findBurstCandidates(q db.Query, ownerFilter *int64, repository id.ID) ([]stack.BurstCandidate, error) {
	rows, err := burstCandidates(q, burstCandidatesParams{RepositoryID: optArg(repository), OwnerID: ownerFilter})
	if err != nil {
		return nil, err
	}
	out := make([]stack.BurstCandidate, 0, len(rows))
	for _, r := range rows {
		c := stack.BurstCandidate{
			Filename: r.OriginalFilename, Owner: userOf(r.OwnerID), Taken: microsTime(r.TakenTime), Upload: microsTime(r.UploadTime),
			Camera: r.CameraModel, BurstID: r.BurstID,
		}
		if c.Item, err = parseID(r.MediaItemID); err != nil {
			return nil, err
		}
		if c.Repository, err = optID(r.RepositoryID); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

// burstStack reads the burst stack of a group key and the position after its
// last member.
func burstStack(q db.Query, key string) (*stack.Existing, error) {
	r, err := burstStackOfKey(q, burstStackOfKeyParams{GroupKey: &key})
	if noRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	sid, err := parseID(r.StackID)
	if err != nil {
		return nil, err
	}
	next, err := nextStackPosition(q, nextStackPositionParams{StackID: r.StackID})
	if err != nil {
		return nil, err
	}
	return &stack.Existing{Stack: stack.StateOf(stack.Kind(r.StackKind)), ID: sid, Next: next.NextPosition}, nil
}

// detectBursts persists the bursts of the Repository and counts the stacks it
// created.
func detectBursts(sc owner.Scope, tx db.Tx, ownerFilter *int64, repository id.ID) (int, error) {
	cands, err := findBurstCandidates(tx, ownerFilter, repository)
	if err != nil {
		return 0, fmt.Errorf("find burst candidates: %w", err)
	}
	created := 0
	for _, cl := range stack.BurstClusters(cands) {
		existing, err := burstStack(tx, cl.GroupKey)
		if err != nil {
			return created, err
		}
		plan, err := stack.DecideBurst(cl, existing)
		if err != nil {
			return created, fmt.Errorf("create burst stack %q: %w", cl.GroupKey, err)
		}
		first := cl.Members[0]
		switch plan.Action {
		case stack.BurstSkip:
		case stack.BurstExtend:
			ch := change{Owner: first.Owner, Reason: reasonExtended}
			for i, item := range plan.Items {
				ch.Add = append(ch.Add, placement{Stack: plan.Stack, Item: item, Position: plan.First + int64(i)})
			}
			if err := applyMembers(sc, tx, ch); err != nil {
				return created, err
			}
			if err := normalize(sc, tx, plan.Stack); err != nil {
				return created, err
			}
		case stack.BurstNew:
			c := plan.Create
			sid := tx.NewID()
			ch := change{Owner: c.Owner, Reason: reasonCreated, Create: &newStack{
				ID: sid, State: c.To, Owner: c.Owner, Repository: c.Repository, Cover: c.Cover, GroupKey: c.GroupKey,
			}}
			for i, item := range c.Members {
				ch.Add = append(ch.Add, placement{Stack: sid, Item: item, Position: int64(i)})
			}
			if err := applyMembers(sc, tx, ch); err != nil {
				return created, err
			}
			if err := normalize(sc, tx, sid); err != nil {
				return created, err
			}
			created++
		}
	}
	return created, nil
}
