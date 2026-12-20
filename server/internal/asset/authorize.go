package asset

import (
	"errors"

	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/problem"
)

// Caller is who asks. The zero value is nobody: an operation that accepts no
// session was asked without one.
type Caller struct {
	User   owner.UserID
	Signed bool
	Admin  bool
}

// Authorize is the owner check of the per-Asset routes (and of the albums,
// whose owner it is handed). Nobody is auth/authentication-required; a user
// who is neither the owner nor an administrator is auth/out-of-scope, a 404 as
// an unknown id answers, so the answer does not say that the id exists.
// Otherwise the scope is owner.Of(assetOwner), an administrator's too, so
// every later read and write of the request is in the owner's own partition
// (DESIGN 6.3, amendment 445).
func Authorize(assetOwner owner.UserID, c Caller) (owner.Scope, error) {
	if !c.Signed {
		return owner.Scope{}, problem.Refuse(problem.AuthAuthenticationRequired, errors.New("authentication required"))
	}
	if !c.Admin && c.User != assetOwner {
		return owner.Scope{}, problem.Refuse(problem.OutOfScope, errors.New("another user's resource"))
	}
	return owner.Of(assetOwner), nil
}
