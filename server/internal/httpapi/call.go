package httpapi

import (
	"context"
	"errors"
	"net/http"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
)

// Access says whether an operation's handler may change the catalog (DESIGN
// 9.3).
type Access uint8

const (
	// Read: the handler gets a ReadScope and holds no writer. GET and HEAD
	// operations are Read unless read-writes.tsv lists them.
	Read Access = iota + 1
	// Write: the handler's unit gives it whatever writers it needs.
	Write
)

// Principal is the signed-in user a guard attached.
type Principal struct {
	User owner.UserID
	// Admin is the administrator role (auth.IsAdminRole of the user's role).
	Admin bool
}

// IsAdmin reports the administrator role.
func (p Principal) IsAdmin() bool { return p.Admin }

// Scope is the caller's owner scope: everything for an administrator, as the
// old server's nil owner filter (legacy: server/internal/api/httpx/principal.go:35-44),
// and the caller's own rows otherwise.
func (p Principal) Scope() owner.Scope {
	if p.IsAdmin() {
		return owner.Everyone()
	}
	return owner.Of(p.User)
}

// ReadScope is all a Read operation's handler holds: the caller's scope, the
// catalog's read side, the read capability of repofs and a clock. It has no
// catalog.Writer, no work handle and no inference client, so a read cannot
// change the catalog, start a delivery or start inference (DESIGN 9.3).
type ReadScope struct {
	// Scope is the caller's; the invalid scope (sees nothing) for an
	// anonymous caller of an OptionalUser operation.
	Scope  owner.Scope
	Reader *catalog.Reader
	Reads  repofs.Reads
	Clock  clock.Clock
}

// Call is one request as a handler sees it: the principal the gate
// attached, the resolved origin, the ReadScope of a Read operation, the
// request's deadline, and the request itself, whose headers a handler reads
// and whose body an operation that documents its own (Operation.Request)
// reads. Parameters and a JSON body are fields of the handler's input.
type Call struct {
	W http.ResponseWriter
	R *http.Request
	// Principal is nil for an anonymous caller.
	Principal *Principal
	// Origin is the resolved origin of the request.
	Origin Origin
	// Read is set on Read operations only.
	Read ReadScope

	clock clock.Clock
}

// BodyStalled is the stalled mark of the request's bodyMeter (DESIGN 9.1,
// amendments 569 and 570): a read of the body failed on its deadline, the
// meter having waited BodyStallWindow inside its reads without
// BodyStallBytes arriving. It is true from that read on. A handler whose
// body read fails checks it before its MaxBytesError check and answers
// problem.AboutRequestTimeout (408).
func (c *Call) BodyStalled() bool {
	if c.R == nil {
		return false
	}
	m := meterOf(c.R.Context())
	return m != nil && m.stalled()
}

// Deadline is a deadline of budget b over the request's own end.
func (c *Call) Deadline(b wait.Budget) wait.Deadline {
	return wait.FromRequest(c.R.Context(), b, c.clock)
}

// RequirePrincipal is the old httpx.RequirePrincipal (legacy:
// server/internal/api/httpx/principal.go:25-32): the signed-in caller the gate
// attached, or, for an anonymous one,
// problem.Refuse(problem.AuthAuthenticationRequired, errors.New("user not found in context")),
// 401 https://lumilio.org/problems/auth/authentication-required (amendment 567).
// It is the first statement of the handler of an OptionalUser route that needs
// a signed-in caller (DESIGN 6.3, 9.2). An invalid, expired or malformed token
// on such a route is anonymous, as the guard leaves it, and gets this refusal,
// not the User guard's auth/session-expired. The router answers the same
// refusal on the operations of unboundedBodies before their handler runs
// (admitCall, amendment 571).
//
// TODO(port): amendments 567 and 571: 26 of the operations that call it
// (567's 22 and four of 571's five, the four whose contract lists no 401)
// list no 401 in the contract; the answer is the old transport's for this
// refusal, as the Initialized guard's 409 is on the same operations, and no
// Problems entry is added.
func (c *Call) RequirePrincipal() (Principal, error) {
	if c.Principal == nil {
		return Principal{}, authenticationRequired()
	}
	return *c.Principal, nil
}

// authenticationRequired is RequirePrincipal's refusal of an anonymous
// caller, which admitCall writes too (DESIGN 9.1, 9.2).
func authenticationRequired() problem.Refusal {
	return problem.Refuse(problem.AuthAuthenticationRequired, errors.New("user not found in context"))
}

type callKey struct{}

// callOf is the Call of the request ctx belongs to, if any.
func callOf(ctx context.Context) *Call {
	c, _ := ctx.Value(callKey{}).(*Call)
	return c
}
