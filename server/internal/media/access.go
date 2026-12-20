package media

import (
	"errors"
	"strings"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/problem"
)

// Subject is the user a media request acts as: the signed-in user, or the
// holder of a media token.
type Subject struct {
	User  owner.UserID
	Admin bool
}

// Admission is how a media request proves who it is (legacy: ownerAccess of
// api/assetmedia, `legacy: server/internal/api/assetmedia/assetmedia.go:111-147`).
// A media token stands in for a session where an <img> or a <video> cannot send
// the Authorization header; a session wins over a token.
type Admission struct {
	// Session is true when the request has a session; Subject is then its user.
	Session bool
	Subject Subject
	// Token is the trimmed media token of a request without a session.
	Token string
}

// Admit decides how the request is admitted, before any token is checked: a
// signed-in caller is its own subject; nobody without a token is 401. The
// refusals are the old server's untyped ones, not the typed
// auth/authentication-required of the other per-Asset routes.
func Admit(who asset.Caller, token string) (Admission, error) {
	if who.Signed {
		return Admission{Session: true, Subject: Subject{User: who.User, Admin: who.Admin}}, nil
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return Admission{}, problem.Refuse(problem.AboutUnauthorized, errors.New("authentication required"))
	}
	return Admission{Token: token}, nil
}

// Permit is the second half: the owner of the Asset and an administrator may
// read its media; any other user is auth/out-of-scope, a 404 as an unknown
// Asset answers, so the answer does not say that the Asset exists.
func Permit(assetOwner owner.UserID, s Subject) error {
	if s.Admin || s.User == assetOwner {
		return nil
	}
	return problem.Refuse(problem.OutOfScope, errors.New("another user's asset"))
}

// ErrNoTokenCheck is the answer of a server built with no way to check a media
// token (legacy: "media token authentication unavailable").
var ErrNoTokenCheck = errors.New("media token authentication unavailable")

// InvalidToken is the refusal of a media token that does not check: a bad
// signature, an expired token, a token of another scope, a user that is gone or
// whose credentials changed.
func InvalidToken(cause error) error {
	if cause == nil {
		cause = errors.New("invalid or expired media token")
	}
	return problem.Refuse(problem.AboutUnauthorized, cause)
}
