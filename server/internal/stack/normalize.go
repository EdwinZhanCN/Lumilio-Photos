package stack

import (
	"fmt"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
)

// Row is the scope of a stack row: the facts normalization checks its
// members against. Owner is 0 and Repository the zero id for none; Cover is
// the zero id for none.
type Row struct {
	ID         id.ID
	Kind       Kind
	Owner      owner.UserID
	Repository id.ID
	Cover      id.ID
}

// Member is one membership with the scope of its media item, in the order
// (position, created_at, media item).
type Member struct {
	Item       id.ID
	Position   int64
	Owner      owner.UserID
	Repository id.ID
}

// Reposition moves a member to a position.
type Reposition struct {
	Item     id.ID
	Position int64
}

// NormalizePlan is what NormalizePresentationStack writes (legacy:
// stacks/service.go:393-459), in this order: detach the members whose owner or
// Repository differ from the stack's; when fewer than two remain, delete the
// stack with what is left of its memberships (Dissolve); otherwise compact the
// positions to 0..n-1 in order and replace a cover that is not a member with
// the first member.
type NormalizePlan struct {
	Stack     id.ID
	From      State
	To        State
	Detach    []id.ID
	Dissolve  bool
	Positions []Reposition
	// Cover is the new cover, the zero id for no change.
	Cover id.ID
}

// Noop reports a plan that writes nothing.
func (p NormalizePlan) Noop() bool {
	return len(p.Detach) == 0 && !p.Dissolve && len(p.Positions) == 0 && p.Cover.IsZero()
}

// DecideNormalize is event normalize taken after a membership change of the
// stack row, whose members are as given. A row of no kind is Absent and the
// table refuses (nothing to normalize).
func DecideNormalize(row Row, members []Member) (NormalizePlan, error) {
	from := StateOf(row.Kind)
	plan := NormalizePlan{Stack: row.ID, From: from, To: from}
	var kept []Member
	for _, m := range members {
		if m.Owner != row.Owner || m.Repository != row.Repository {
			plan.Detach = append(plan.Detach, m.Item)
			continue
		}
		kept = append(kept, m)
	}
	want := from
	if len(kept) < 2 {
		want, plan.Dissolve = Absent, true
	}
	to, err := take(from, EvNormalize, want)
	if err != nil {
		return NormalizePlan{Stack: row.ID, From: from, To: from}, err
	}
	plan.To = to
	if plan.Dissolve {
		return plan, nil
	}
	coverOK := false
	for i, m := range kept {
		if m.Position != int64(i) {
			plan.Positions = append(plan.Positions, Reposition{Item: m.Item, Position: int64(i)})
		}
		coverOK = coverOK || m.Item == row.Cover
	}
	if !coverOK {
		plan.Cover = kept[0].Item
	}
	return plan, nil
}

// Create is a new stack and its first members, in position order.
type Create struct {
	// To is the state the create stepped to; Kind is KindOf(To), the
	// stack_kind the store binds.
	To         State
	Kind       Kind
	Owner      owner.UserID
	Repository id.ID
	// Cover is the first member.
	Cover   id.ID
	Members []id.ID
	// GroupKey is a burst's key, empty for a manual stack.
	GroupKey string
}

// DecideCreateManual is event create-manual for the distinct media items of
// the asked assets, in order: the cell Absent x create-manual and nothing
// else (DESIGN 5.2 item 7). Fewer than two items is its refusal (ErrTooFew;
// legacy: service.go:751-753, 766-768), decided before the memberships are
// read, as the old code did. existing is the state of the stack any of them
// already belongs to (Absent for none): a member already stacked is that
// stack's refusal (ErrAlreadyStacked). The stack takes the kind of the
// stepped state, the owner and the Repository of the first item, the first
// item as cover and every item as a member at its position (INSERT,
// service.go:785-804). Members of another owner or Repository are not this
// cell's: the event normalize is taken after it from the state it left
// (service.go:805; amendment 502), and detaches them or dissolves the stack.
func DecideCreateManual(existing State, items []Item) (Create, error) {
	if len(items) < 2 {
		return Create{}, refuse(Absent, EvCreateManual, ErrTooFew)
	}
	to, err := take(existing, EvCreateManual, Manual)
	if err != nil {
		if Refused(err) {
			return Create{}, fmt.Errorf("%w: %w", ErrAlreadyStacked, err)
		}
		return Create{}, err
	}
	c := Create{To: to, Kind: KindOf(to), Owner: items[0].Owner, Repository: items[0].Repository, Cover: items[0].ID}
	for _, it := range items {
		c.Members = append(c.Members, it.ID)
	}
	return c, nil
}

// RemovePlan is event remove-member: the membership to remove and the state
// the stack is in after it. The event normalize follows, read again from the
// rows the removal left (amendment 502: remove-member no longer folds it).
type RemovePlan struct {
	Item id.ID
	To   State
}

// DecideRemoveMember is event remove-member of the item from the stack row
// whose members are given as they are before the removal. An item with no
// membership is the refusal of Absent x remove-member: the old code returned
// without writing (service.go:856-858), so the route still answers success.
// The stack keeps its state (service.go:869); its dissolution, when fewer
// than two members are left, is the event normalize taken after this one.
func DecideRemoveMember(row Row, members []Member, item id.ID) (RemovePlan, error) {
	from := StateOf(row.Kind)
	has := false
	for _, m := range members {
		has = has || m.Item == item
	}
	if !has {
		from = Absent
	}
	to, err := take(from, EvRemoveMember, from)
	if err != nil {
		return RemovePlan{}, err
	}
	return RemovePlan{Item: item, To: to}, nil
}
