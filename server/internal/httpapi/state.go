package httpapi

import (
	"context"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/problem"
)

type stateKey struct{}

// problemRecord is what the request log knows of an answered Problem.
type problemRecord struct {
	code     problem.Code
	typ      string
	instance string
	cause    error
}

// reqState is what the outermost handler keeps for one request: the resolved
// origin, the identifier source and, once answered, the Problem for the log.
type reqState struct {
	ids      id.Source
	origin   Origin
	resolved bool
	problem  *problemRecord
}

func stateOf(ctx context.Context) *reqState {
	st, _ := ctx.Value(stateKey{}).(*reqState)
	return st
}
