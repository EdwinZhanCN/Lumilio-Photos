package api

import (
	"strings"
	"testing"

	"server/internal/api/httpx"

	"github.com/danielgtaylor/huma/v2"
)

// Every Huma operation runs the guards its gin route ran, in the same
// order: the setup gate, optional or required authentication, and the
// administrator check. A missing or reordered guard changes which Problem
// a caller gets, or lets one through.
func TestOperationsKeepTheirGuards(t *testing.T) {
	const (
		I  = httpx.Initialized
		OA = httpx.OptionalAuth
		A  = httpx.Auth
		AD = httpx.Admin
	)
	settings := []httpx.Guard{A, AD, I}
	want := map[string][]httpx.Guard{
		"GET /api/v1/health":                        nil,
		"GET /api/v1/health/live":                   nil,
		"GET /api/v1/health/ready":                  nil,
		"GET /api/v1/setup/status":                  nil,
		"GET /api/v1/setup/primary-target":          {A, AD},
		"GET /api/v1/settings/runtime-info":         settings,
		"GET /api/v1/settings/system":               settings,
		"PATCH /api/v1/settings/system":             settings,
		"POST /api/v1/settings/system/validate-llm": settings,
		"GET /api/v1/capabilities":                  {OA},
		"GET /api/v1/admin/lumen/runtime":           {A, AD, I},
		"GET /api/v1/locations/clusters":            {I, OA},
		"GET /api/v1/locations/places":              {I, OA},
		"POST /api/v1/locations/rebuild":            {I, OA, A, AD},
		"GET /api/v1/species/reference":             {I, OA},
	}
	spec := httpx.NewSpecAPI()
	RegisterOperations(spec, Operations{})
	got := map[string][]httpx.Guard{}
	for path, item := range spec.OpenAPI().Paths {
		for method, operation := range map[string]*huma.Operation{
			"GET": item.Get, "POST": item.Post, "PUT": item.Put, "PATCH": item.Patch, "DELETE": item.Delete, "HEAD": item.Head,
		} {
			if operation != nil {
				got[method+" "+path] = httpx.Guards(operation)
			}
		}
	}
	for route, guards := range want {
		registered, ok := got[route]
		if !ok {
			t.Errorf("%s is not registered through Huma", route)
			continue
		}
		if names(registered) != names(guards) {
			t.Errorf("%s runs %s, want %s", route, names(registered), names(guards))
		}
		delete(got, route)
	}
	for route, guards := range got {
		t.Errorf("%s (guards %s) has no expectation here; add it", route, names(guards))
	}
}

func names(guards []httpx.Guard) string {
	parts := make([]string, 0, len(guards))
	for _, guard := range guards {
		parts = append(parts, guard.String())
	}
	return "[" + strings.Join(parts, " ") + "]"
}
