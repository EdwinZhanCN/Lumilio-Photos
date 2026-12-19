package store

import (
	"fmt"

	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/stack"
)

// Stacks is the only Go writer of asset_stacks and asset_stack_members:
// machine asset-stack. Every transition is one write transaction.
type Stacks struct{}

var mediaItems = assetstore.MediaItems{}

// Reasons of the owner's event invalidation (legacy: stacks/service.go).
const (
	reasonCreated       = "stack_created"
	reasonExtended      = "stack_extended"
	reasonMemberRemoved = "stack_member_removed"
	reasonMerged        = "logical_media_merged"
	reasonLivePhoto     = "live_photo_merged"
)

// loadRow reads a stack row; ok is false when there is none or the scope does
// not see its owner.
func loadRow(q db.Query, sc owner.Scope, sid id.ID) (stack.Row, bool, error) {
	r, err := stackRow(q, stackRowParams{StackID: sid.String()})
	if noRows(err) {
		return stack.Row{}, false, nil
	}
	if err != nil {
		return stack.Row{}, false, fmt.Errorf("read stack %s: %w", sid, err)
	}
	row := stack.Row{ID: sid, Kind: stack.Kind(r.StackKind), Owner: userOf(r.OwnerID)}
	if !sc.Sees(row.Owner) {
		return stack.Row{}, false, nil
	}
	if row.Repository, err = optID(r.RepositoryID); err != nil {
		return stack.Row{}, false, err
	}
	if row.Cover, err = optID(r.CoverMediaItemID); err != nil {
		return stack.Row{}, false, err
	}
	return row, true, nil
}

// loadMembers reads the memberships of a stack with the scope of their media
// items, in order. A membership is read whatever the lifecycle of its Assets
// (a restore from the trash keeps it).
func loadMembers(q db.Query, sid id.ID) ([]stack.Member, error) {
	rows, err := stackMembers(q, stackMembersParams{StackID: sid.String()})
	if err != nil {
		return nil, err
	}
	out := make([]stack.Member, 0, len(rows))
	for _, r := range rows {
		m := stack.Member{Position: r.Position, Owner: userOf(r.OwnerID)}
		if m.Item, err = parseID(r.MediaItemID); err != nil {
			return nil, err
		}
		if m.Repository, err = optID(r.RepositoryID); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}

// normalize is event normalize after a membership change of one stack
// (legacy: NormalizePresentationStack): the state is read again from the rows
// the change left, the plan is decided by stack.DecideNormalize and applied
// here; a stack that no longer exists (or that the scope does not see) is
// Absent, whose cell refuses (service.go:394-396), and is nothing to do. Its
// invalidation is the operation's own (reason "").
func normalize(sc owner.Scope, tx db.Tx, sid id.ID) error {
	_, err := normalizeTo(sc, tx, sid)
	return err
}

// normalizeTo is normalize answering the state it left the stack in: the
// state its cell stepped to, Absent for a stack it dissolved or one that was
// already gone.
func normalizeTo(sc owner.Scope, tx db.Tx, sid id.ID) (stack.State, error) {
	row, ok, err := loadRow(tx, sc, sid)
	if err != nil {
		return stack.Absent, err
	}
	var members []stack.Member
	if ok {
		if members, err = loadMembers(tx, sid); err != nil {
			return stack.Absent, err
		}
	} else {
		row = stack.Row{ID: sid}
	}
	plan, err := stack.DecideNormalize(row, members)
	if stack.Refused(err) {
		return stack.Absent, nil
	}
	if err != nil {
		return stack.Absent, err
	}
	ch := change{}
	for _, item := range plan.Detach {
		ch.Drop = append(ch.Drop, membership{Stack: sid, Item: item})
	}
	if plan.Dissolve {
		ch.Dissolve = []id.ID{sid}
	}
	if len(ch.Drop) > 0 || len(ch.Dissolve) > 0 {
		if err := applyMembers(sc, tx, ch); err != nil {
			return stack.Absent, err
		}
	}
	if plan.Dissolve {
		return plan.To, nil
	}
	for _, p := range plan.Positions {
		if err := compactMemberPosition(tx, compactMemberPositionParams{
			Position: p.Position, StackID: sid.String(), MediaItemID: p.Item.String(),
		}); err != nil {
			return stack.Absent, fmt.Errorf("compact member positions: %w", err)
		}
	}
	if !plan.Cover.IsZero() {
		if err := repairStackCover(tx, repairStackCoverParams{
			CoverMediaItemID: optArg(plan.Cover), UpdatedAt: db.TimeOf(tx.Now()), StackID: sid.String(),
		}); err != nil {
			return stack.Absent, fmt.Errorf("repair stack cover: %w", err)
		}
	}
	return plan.To, nil
}

// itemOf reads the media item an Asset is a component of when the scope sees
// it; ok is false for an Asset with no item or an item of another owner.
func itemOf(q db.Query, sc owner.Scope, aid id.ID) (assetstore.MediaItem, bool, error) {
	it, ok, err := mediaItems.ForAsset(q, aid)
	if err != nil || !ok || !sc.Sees(it.Owner) {
		return assetstore.MediaItem{}, false, err
	}
	return it, true, nil
}

// membershipOf reads the stack a media item is a member of; ok is false for none.
func membershipOf(q db.Query, item id.ID) (id.ID, bool, error) {
	r, err := stackOfItem(q, stackOfItemParams{MediaItemID: item.String()})
	if noRows(err) {
		return id.ID{}, false, nil
	}
	if err != nil {
		return id.ID{}, false, err
	}
	sid, err := parseID(r.StackID)
	return sid, err == nil, err
}

// CreateManual is event create-manual (legacy: CreateManualStack): the media
// items of the assets, in order and without repeats, become one manual stack
// with the first as cover. An Asset with no media item the scope sees is an
// error; fewer than two items is stack.ErrTooFew; an item already stacked,
// stack.ErrAlreadyStacked (both creates are decided inside write
// transactions, so the loser of a race is refused, E52). The stack is made
// with every item, then the event normalize is taken from the state the
// create left (service.go:785-805; amendment 502): it detaches the items of
// another owner or Repository than the first's and dissolves the stack when
// fewer than two remain. The transaction commits what both wrote, the
// owner's invalidation included, as the old one did (service.go:807-815);
// a stack the normalize dissolved is answered as an Info of no kind (the old
// code then failed to read it, service.go:816, :1037-1040, B7). The answer
// lists the members whose primary Asset is active.
func (Stacks) CreateManual(sc owner.Scope, assets []id.ID) db.Write[Info] {
	return func(tx db.Tx) (Info, error) {
		if len(assets) < 2 {
			// The old code refused fewer than two ids before it resolved
			// any (service.go:751-753): the cell's refusal, through Step.
			_, err := stack.DecideCreateManual(stack.Absent, nil)
			return Info{}, err
		}
		var items []stack.Item
		seen := map[id.ID]bool{}
		existing := stack.Absent
		for _, a := range assets {
			it, ok, err := itemOf(tx, sc, a)
			if err != nil {
				return Info{}, err
			}
			if !ok {
				return Info{}, fmt.Errorf("resolve media item for %s: %w", a, stack.ErrNoMediaItem)
			}
			if seen[it.ID] {
				continue
			}
			seen[it.ID] = true
			items = append(items, stack.Item{ID: it.ID, Owner: it.Owner, Repository: it.Repository})
			kind, found, err := stackKindOf(tx, it.ID)
			if err != nil {
				return Info{}, err
			}
			if found && existing == stack.Absent {
				existing = stack.StateOf(kind)
			}
		}
		c, err := stack.DecideCreateManual(existing, items)
		if err != nil {
			return Info{}, err
		}
		sid := tx.NewID()
		ch := change{Owner: c.Owner, Reason: reasonCreated, Create: &newStack{
			ID: sid, State: c.To, Owner: c.Owner, Repository: c.Repository, Cover: c.Cover,
		}}
		for i, m := range c.Members {
			ch.Add = append(ch.Add, placement{Stack: sid, Item: m, Position: int64(i)})
		}
		if err := applyMembers(sc, tx, ch); err != nil {
			return Info{}, err
		}
		// The event normalize, taken after the create from the state it
		// left (service.go:805; amendment 502), through its own cell.
		to, err := normalizeTo(sc, tx, sid)
		if err != nil {
			return Info{}, err
		}
		if to == stack.Absent {
			return Info{ID: sid}, nil
		}
		return info(tx, sc, sid, true)
	}
}

// stackKindOf reads the kind of the stack a media item is in.
func stackKindOf(q db.Query, item id.ID) (stack.Kind, bool, error) {
	r, err := kindOfItem(q, kindOfItemParams{MediaItemID: item.String()})
	if noRows(err) {
		return "", false, nil
	}
	return stack.Kind(r.StackKind), err == nil, err
}

// RemoveMember is event remove-member (legacy: RemoveFromStack): the media
// item of the Asset leaves its stack, which keeps its state, and then the
// event normalize is taken from the rows the removal left (service.go:869,
// 872; amendment 502). It reports whether there was a membership to remove;
// an Asset in no stack is the refusal of Absent x remove-member and nothing
// is written, which the route answers as success (service.go:856-858).
func (Stacks) RemoveMember(sc owner.Scope, aid id.ID) db.Write[bool] {
	return func(tx db.Tx) (bool, error) {
		var (
			row     stack.Row
			members []stack.Member
			item    id.ID
		)
		it, ok, err := itemOf(tx, sc, aid)
		if err != nil {
			return false, err
		}
		if ok {
			item = it.ID
			sid, found, err := membershipOf(tx, it.ID)
			if err != nil {
				return false, err
			}
			if found {
				if row, found, err = loadRow(tx, sc, sid); err != nil {
					return false, err
				}
			}
			if found {
				if members, err = loadMembers(tx, sid); err != nil {
					return false, err
				}
			} else {
				row = stack.Row{}
			}
		}
		plan, err := stack.DecideRemoveMember(row, members, item)
		if stack.Refused(err) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if err := applyMembers(sc, tx, change{
			Owner: it.Owner, Reason: reasonMemberRemoved, Drop: []membership{{Stack: row.ID, Item: plan.Item}},
		}); err != nil {
			return false, err
		}
		return true, normalize(sc, tx, row.ID)
	}
}

// ByAsset reads the stack the Asset's media item is in, with every member
// whatever the lifecycle of its primary Asset (legacy: GetStackByAssetAny); a
// member of another owner than the scope's is left out. stack.ErrNotFound when
// there is no stack.
func (Stacks) ByAsset(sc owner.Scope, aid id.ID) db.Read[Info] {
	return func(q db.Query) (Info, error) {
		it, ok, err := itemOf(q, sc, aid)
		if err != nil {
			return Info{}, err
		}
		if !ok {
			return Info{}, stack.ErrNotFound
		}
		sid, ok, err := membershipOf(q, it.ID)
		if err != nil {
			return Info{}, err
		}
		if !ok {
			return Info{}, stack.ErrNotFound
		}
		return info(q, sc, sid, false)
	}
}

// info builds the answer for a stack; activeOnly keeps the members whose
// primary Asset is active (the answer of a create), otherwise every member.
func info(q db.Query, sc owner.Scope, sid id.ID, activeOnly bool) (Info, error) {
	arg, ok := ownerArg(sc)
	if !ok {
		return Info{}, stack.ErrNotFound
	}
	row, found, err := loadRow(q, sc, sid)
	if err != nil {
		return Info{}, err
	}
	if !found {
		return Info{}, stack.ErrNotFound
	}
	var rows []stackInfoMembersRow
	if activeOnly {
		active, err := stackActiveMembers(q, stackActiveMembersParams{StackID: sid.String(), OwnerID: arg})
		if err != nil {
			return Info{}, err
		}
		for _, r := range active {
			rows = append(rows, stackInfoMembersRow(r))
		}
	} else if rows, err = stackInfoMembers(q, stackInfoMembersParams{StackID: sid.String(), OwnerID: arg}); err != nil {
		return Info{}, err
	}
	out := Info{ID: sid, Kind: row.Kind, Members: []InfoMember{}}
	for _, r := range rows {
		m := InfoMember{Position: r.Position}
		if m.Item, err = parseID(r.MediaItemID); err != nil {
			return Info{}, err
		}
		if m.Asset, err = optID(r.PrimaryAssetID); err != nil {
			return Info{}, err
		}
		out.Members = append(out.Members, m)
	}
	return out, nil
}

// MediaItem reads the logical media item of an Asset with its components of
// the scope's owner (legacy: GetMediaItemByAsset). stack.ErrNoMediaItem when
// the Asset is a component of none.
func (Stacks) MediaItem(sc owner.Scope, aid id.ID) db.Read[MediaItemInfo] {
	return func(q db.Query) (MediaItemInfo, error) {
		arg, ok := ownerArg(sc)
		if !ok {
			return MediaItemInfo{}, stack.ErrNoMediaItem
		}
		it, found, err := itemOf(q, sc, aid)
		if err != nil {
			return MediaItemInfo{}, err
		}
		if !found {
			return MediaItemInfo{}, fmt.Errorf("get media item: %w", stack.ErrNoMediaItem)
		}
		rows, err := mediaItemComponents(q, mediaItemComponentsParams{MediaItemID: it.ID.String(), OwnerID: arg})
		if err != nil {
			return MediaItemInfo{}, err
		}
		out := MediaItemInfo{ID: it.ID, Kind: it.Kind, Primary: it.Primary, Components: []Component{}}
		for _, r := range rows {
			c := Component{Relation: asset.Relation(r.Relation), Position: r.Position}
			if c.Asset, err = parseID(r.AssetID); err != nil {
				return MediaItemInfo{}, err
			}
			out.Components = append(out.Components, c)
		}
		return out, nil
	}
}

// State reads the state of a stack: Absent when it does not exist or the scope
// does not see it.
func (Stacks) State(sc owner.Scope, sid id.ID) db.Read[stack.State] {
	return func(q db.Query) (stack.State, error) {
		row, ok, err := loadRow(q, sc, sid)
		if err != nil || !ok {
			return stack.Absent, err
		}
		return stack.StateOf(row.Kind), nil
	}
}

// RehomeStacks gives every stack of a Repository that has a member whose media
// item lives in another Repository to that Repository, before the Repository
// is removed (legacy: storage/repo_manager.go:1084-1109; event
// repository-delete, amendment 304). It runs after the media items were
// re-homed and reads them as that left them; the stacks it leaves are removed
// by the cascade of asset_stacks.repository_id. It returns how many moved.
func (Stacks) RehomeStacks(sc owner.Scope, repository id.ID) db.Write[int64] {
	return func(tx db.Tx) (int64, error) {
		arg, ok := ownerArg(sc)
		if !ok {
			return 0, nil
		}
		n, err := rehomeStacks(tx, rehomeStacksParams{RepositoryID: optArg(repository), OwnerID: arg})
		if err != nil {
			return 0, fmt.Errorf("rehome repository stacks: %w", err)
		}
		return n, nil
	}
}
