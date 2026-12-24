// Package owner holds the scope every owner-partitioned read and write takes
// as its first parameter (DESIGN 6.3, INV-07).
//
// A Scope is made only by Of, Everyone and System. Each use of Everyone and
// System outside internal/app is a line a reviewer can count. The zero Scope
// is invalid and sees nothing, so a store that forgets to set one reads
// nothing instead of everything.
package owner

import "strconv"

// UserID is users.user_id as stored and served; a real user's is positive.
type UserID int64

type kind uint8

const (
	none kind = iota // the zero Scope
	one              // a single user
	everyone
	system
)

// Scope says whose rows a statement may touch.
type Scope struct {
	k    kind
	user UserID
}

// Of is the scope of one user. A user id <= 0 gives the invalid scope: no
// real user has it, so nothing is visible.
func Of(user UserID) Scope {
	if user <= 0 {
		return Scope{}
	}
	return Scope{k: one, user: user}
}

// Everyone is the scope of every user's rows: what an administrator may read
// and change, and the read of rows whose visibility to the caller was decided
// before. Work that no user asked for takes System.
func Everyone() Scope { return Scope{k: everyone} }

// System is the scope of work that belongs to no user: loops and deliveries.
func System() Scope { return Scope{k: system} }

// Valid reports a scope made by Of (with a user), Everyone or System.
func (s Scope) Valid() bool { return s.k != none }

// User is the user of an Of scope.
func (s Scope) User() (UserID, bool) { return s.user, s.k == one }

// IsEveryone reports the scope made by Everyone.
func (s Scope) IsEveryone() bool { return s.k == everyone }

// IsSystem reports the scope made by System.
func (s Scope) IsSystem() bool { return s.k == system }

// Sees reports whether a row owned by owner is inside the scope. An Of scope
// sees only its user's rows; Everyone and System see every row; the invalid
// scope sees none.
func (s Scope) Sees(owner UserID) bool {
	switch s.k {
	case one:
		return s.user == owner
	case everyone, system:
		return true
	case none:
		return false
	}
	return false
}

// String names the scope for logs: the user id, "everyone", "system" or "invalid".
func (s Scope) String() string {
	switch s.k {
	case one:
		return strconv.FormatInt(int64(s.user), 10)
	case everyone:
		return "everyone"
	case system:
		return "system"
	case none:
	}
	return "invalid"
}
