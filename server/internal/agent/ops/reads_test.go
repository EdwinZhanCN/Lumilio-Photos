package ops

import (
	"errors"
	"testing"

	"lumilio.dev/server/internal/agent"
	agentstore "lumilio.dev/server/internal/agent/store"
	assetstore "lumilio.dev/server/internal/asset/store"
	authstore "lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/id"
	storagestore "lumilio.dev/server/internal/storage/store"
)

// TestRefFacetsUnauthorized: a snapshot with a member that is not the user's
// active Asset fails the facets with the authorization's error, not the 404:
// the old BuildFacets returned it bare and the router served it as the 500
// (legacy: core/authorized_library.go:70-90, :208-213; api/httpx/problem.go:116-120).
func TestRefFacetsUnauthorized(t *testing.T) {
	d := catalogtest.Open(t, authstore.Schema, storagestore.Schema, assetstore.Schema, agentstore.Schema)
	s, _ := newTestSession(t)
	_, err := RefFacets(d.Reader(), dl(s), 1, []id.ID{id.Nth(77)})
	if !errors.Is(err, agent.ErrUnauthorized) || errors.Is(err, ErrNotFound) {
		t.Fatalf("facets of a set that is not the user's: %v", err)
	}
}
