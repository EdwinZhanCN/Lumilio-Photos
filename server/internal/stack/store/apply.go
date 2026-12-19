package store

import (
	"fmt"

	eventstore "lumilio.dev/server/internal/event/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/stack"
)

// placement puts a media item in a stack at a position.
type placement struct {
	Stack    id.ID
	Item     id.ID
	Position int64
}

// membership names the membership of an item in a stack.
type membership struct {
	Stack id.ID
	Item  id.ID
}

// change is every write to asset_stack_members and every delete of an
// asset_stacks row an operation makes, in the order applyMembers applies it:
// the stack row, the memberships dropped by item, the memberships dropped,
// the members added, and the stacks dissolved with what is left of them.
type change struct {
	// Owner is the owner of the media; Reason the invalidation of their
	// events. An operation names its Reason on one call and "" on the others
	// (normalization after it): the operation is one change of facts.
	Owner  owner.UserID
	Reason string

	Create *newStack

	DropItems []id.ID
	Drop      []membership
	Add       []placement
	Dissolve  []id.ID
}

// newStack is a stack row to insert. State is the state its create stepped
// to (stack.Create.To); the row's stack_kind is that state's kind (DESIGN 5.3,
// amendment 443).
type newStack struct {
	ID         id.ID
	State      stack.State
	Owner      owner.UserID
	Repository id.ID
	Cover      id.ID
	GroupKey   string
}

// applyMembers is the one function that creates a stack, adds and removes
// members and deletes a stack (followers.tsv, confine row of INV-22,
// amendment 303): the change and the owner's event invalidation are one
// transaction, so a rebuild never reverts an edit. The decision is the
// caller's, made by a pure function of internal/stack; this applies it.
func applyMembers(sc owner.Scope, tx db.Tx, ch change) error {
	at := db.TimeOf(tx.Now())
	if c := ch.Create; c != nil {
		kind := stack.KindOf(c.State)
		if !kind.Valid() {
			return fmt.Errorf("create stack: %w: state %q has no kind", stack.ErrTarget, c.State)
		}
		if err := createStack(tx, createStackParams{
			StackID: c.ID.String(), OwnerID: userArg(c.Owner), RepositoryID: optArg(c.Repository), StackKind: string(kind),
			CoverMediaItemID: optArg(c.Cover), GroupKey: textArg(c.GroupKey), CreatedAt: at,
		}); err != nil {
			return fmt.Errorf("create stack: %w", err)
		}
	}
	for _, item := range ch.DropItems {
		// sqlc:unsupported confine applyMembers
		if _, err := tx.Exec("DELETE FROM asset_stack_members WHERE media_item_id = ?1", item.String()); err != nil {
			return fmt.Errorf("drop membership of %s: %w", item, err)
		}
	}
	for _, m := range ch.Drop {
		// sqlc:unsupported confine applyMembers
		if _, err := tx.Exec("DELETE FROM asset_stack_members WHERE stack_id = ?1 AND media_item_id = ?2", m.Stack.String(), m.Item.String()); err != nil {
			return fmt.Errorf("drop membership of %s: %w", m.Item, err)
		}
	}
	for _, p := range ch.Add {
		// sqlc:unsupported confine applyMembers
		if _, err := tx.Exec(`INSERT INTO asset_stack_members (media_item_id, stack_id, position, created_at)
			VALUES (?1, ?2, ?3, ?4) ON CONFLICT (media_item_id) DO NOTHING`,
			p.Item.String(), p.Stack.String(), p.Position, at); err != nil {
			return fmt.Errorf("add member %s: %w", p.Item, err)
		}
	}
	for _, s := range ch.Dissolve {
		// sqlc:unsupported confine applyMembers
		if _, err := tx.Exec("DELETE FROM asset_stack_members WHERE stack_id = ?1", s.String()); err != nil {
			return fmt.Errorf("empty stack %s: %w", s, err)
		}
		// sqlc:unsupported confine applyMembers
		if _, err := tx.Exec("DELETE FROM asset_stacks WHERE stack_id = ?1", s.String()); err != nil {
			return fmt.Errorf("delete stack %s: %w", s, err)
		}
	}
	if ch.Reason != "" && ch.Owner > 0 {
		if _, err := eventstore.MarkFactsChanged(sc, ch.Owner, ch.Reason)(tx); err != nil {
			return err
		}
	}
	return nil
}
