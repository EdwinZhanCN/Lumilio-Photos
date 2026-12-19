package store

import (
	"errors"
	"fmt"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/stack"
)

// Info is a stack and its members as the routes answer it. An Info of no
// Kind is a stack that is Absent after the write that answered it: a create
// whose normalize dissolved it (Stacks.CreateManual).
type Info struct {
	ID      id.ID
	Kind    stack.Kind
	Members []InfoMember
}

// InfoMember is one logical media item of a stack; Asset is the item's primary
// component, the zero id when it has none.
type InfoMember struct {
	Item     id.ID
	Asset    id.ID
	Position int64
}

// MediaItemInfo is a logical media item with its components.
type MediaItemInfo struct {
	ID         id.ID
	Kind       asset.MediaKind
	Primary    id.ID
	Components []Component
}

// Component is one Asset of a media item.
type Component struct {
	Asset    id.ID
	Relation asset.Relation
	Position int64
}

// Detected is what a detection did: how many burst stacks it created.
type Detected struct {
	Created int
}

// ownerArg is the owner filter a statement binds from the scope (INV-07):
// NULL for Everyone and System, the user's id for an Of scope. The invalid
// scope sees nothing, so ok is false.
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

func noRows(err error) bool { return errors.Is(err, db.ErrNoRows) }

func parseID(s string) (id.ID, error) {
	v, err := id.Parse(s)
	if err != nil {
		return id.ID{}, fmt.Errorf("stack store: bad identifier %q: %w", s, err)
	}
	return v, nil
}

func optID(s *string) (id.ID, error) {
	if s == nil {
		return id.ID{}, nil
	}
	return parseID(*s)
}

func optArg(i id.ID) *string {
	if i.IsZero() {
		return nil
	}
	v := i.String()
	return &v
}

func userOf(v *int64) owner.UserID {
	if v == nil {
		return 0
	}
	return owner.UserID(*v)
}

func userArg(u owner.UserID) *int64 {
	if u <= 0 {
		return nil
	}
	v := int64(u)
	return &v
}

func textArg(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
