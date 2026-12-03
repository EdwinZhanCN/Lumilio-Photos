package httpx

import (
	"context"
	"errors"

	"server/internal/api/problem"
	"server/internal/auth"
)

type principalKey struct{}

// WithPrincipal returns ctx carrying the signed-in user. The authentication
// middleware calls it once it has verified the session.
func WithPrincipal(ctx context.Context, user *auth.UserResponse) context.Context {
	return context.WithValue(ctx, principalKey{}, user)
}

// Principal returns the signed-in user of the request, if any.
func Principal(ctx context.Context) (*auth.UserResponse, bool) {
	user, ok := ctx.Value(principalKey{}).(*auth.UserResponse)
	return user, ok && user != nil
}

// RequirePrincipal returns the signed-in user, or the
// auth/authentication-required Problem to answer with.
func RequirePrincipal(ctx context.Context) (*auth.UserResponse, error) {
	user, ok := Principal(ctx)
	if !ok {
		return nil, Fail(ctx, problem.New(problem.AuthenticationRequired, errors.New("user not found in context")))
	}
	return user, nil
}

// OwnerScope returns the signed-in non-administrator's user ID, which scopes
// owner-filtered reads, or nil for an administrator or an anonymous caller.
func OwnerScope(ctx context.Context) *int32 {
	user, ok := Principal(ctx)
	if !ok || auth.IsAdminRole(user.Role) {
		return nil
	}
	ownerID := int32(user.UserID)
	return &ownerID
}
