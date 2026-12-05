package httpx

import (
	"context"

	"server/internal/api/httporigin"
)

type requestOriginKey struct{}

// WithRequestOrigin returns ctx carrying the request's resolved origin. The
// origin policy middleware calls it for every request it admits.
func WithRequestOrigin(ctx context.Context, resolved httporigin.RequestContext) context.Context {
	return context.WithValue(ctx, requestOriginKey{}, resolved)
}

// RequestOrigin returns the request's resolved origin: its browser and target
// origins, client address, and whether it is a secure context for cookies
// and passkeys.
func RequestOrigin(ctx context.Context) (httporigin.RequestContext, bool) {
	resolved, ok := ctx.Value(requestOriginKey{}).(httporigin.RequestContext)
	return resolved, ok
}
