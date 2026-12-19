package httpapi_test

import (
	"bytes"
	"net/http"
	"testing"

	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/httpapi/dto"
	"lumilio.dev/server/internal/httpapi/httpapitest"
)

// The old registrations of five operations whose schemas are the shared
// ones (amendment 483: the spike's tests over the operations of the shared
// schemas), documentation only; their handlers are never run.

type queryInput struct {
	Body dto.AssetQueryRequestDTO
}

type queryOutput struct {
	Body dto.QueryAssetsResponseDTO
}

type searchInput struct {
	Body dto.SearchAssetsRequestDTO
}

type searchOutput struct {
	Body dto.SearchAssetsResponseDTO
}

// TrackInput names a track (legacy: server/internal/api/music/music.go:53-56).
type TrackInput struct {
	ID string `path:"id" format:"uuid" doc:"Track UUID"`
}

// TrackOutput is one track (legacy: server/internal/api/music/music.go:160-163).
type TrackOutput struct {
	Body dto.MusicTrackDTO
}

// AlbumInput names an album (legacy: server/internal/api/assets/albums.go:31-33).
type AlbumInput struct {
	ID int32 `path:"id" doc:"Album ID"`
}

// SuccessOutput (legacy: server/internal/api/assets/assets.go:97-99).
type SuccessOutput struct {
	Body dto.SuccessResponse
}

// AssetInput names an asset (legacy: server/internal/api/assets/assets.go:60-62).
type AssetInput struct {
	ID string `path:"id" format:"uuid" doc:"Asset ID (UUID format)" example:"550e8400-e29b-41d4-a716-446655440000"`
}

// IdempotencyKey (legacy: server/internal/api/assets/lifecycle.go:24-26).
type IdempotencyKey struct {
	Key string `header:"Idempotency-Key" doc:"Journal request ID of the action"`
}

// AssetLifecycleInput (legacy: server/internal/api/assets/lifecycle.go:29-32).
type AssetLifecycleInput struct {
	AssetInput
	IdempotencyKey
}

// MessageOutput (legacy: server/internal/api/assets/assets.go:92-94).
type MessageOutput struct {
	Body dto.MessageResponseDTO
}

func never[I, O any](*httpapi.Call, *I) (*O, error) { return nil, nil }

func problem(status int, description string) httpapi.Problem {
	return httpapi.Problem{Status: status, Description: description}
}

func registerShared(api *httpapi.API) {
	invalid := problem(http.StatusBadRequest, "Invalid request parameters")
	internal := problem(http.StatusInternalServerError, "Internal server error")
	// legacy: server/internal/api/assetbrowse/browse.go:99-118
	httpapi.Register(api, httpapi.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/assets/list",
		Summary:     "Query assets (unified endpoint)",
		Description: "Unified endpoint for listing, filtering, and searching assets. Replaces separate /filter and /search endpoints. A limit outside 1–100 is 20 and a negative offset 0.",
		Tags:        []string{"assets"},
		Access:      httpapi.Read,
		Success:     "Assets queried successfully",
		Problems: []httpapi.Problem{
			invalid,
			problem(http.StatusServiceUnavailable, "Image Semantic Analysis unavailable"),
			internal,
		},
	}, never[queryInput, queryOutput])
	// legacy: server/internal/api/assetbrowse/search.go:62-80
	httpapi.Register(api, httpapi.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/assets/search",
		Summary:     "Search assets",
		Description: "Search assets with optional top results enhancement, filename fallback, or visual similarity to a catalog asset. A limit outside 1–100 is 20 and a negative offset 0.",
		Tags:        []string{"assets"},
		Access:      httpapi.Read,
		Success:     "Assets searched successfully",
		Problems: []httpapi.Problem{
			invalid,
			problem(http.StatusNotFound, "Query asset not found"),
			problem(http.StatusConflict, "Query asset has no Image Semantic Analysis embedding"),
			problem(http.StatusServiceUnavailable, "Image Semantic Analysis unavailable"),
			internal,
		},
	}, never[searchInput, searchOutput])
	// legacy: server/internal/api/music/music.go:242-251, :279
	httpapi.Register(api, httpapi.Operation{
		Method:   http.MethodGet,
		Path:     "/api/v1/music/tracks/{id}",
		Summary:  "Get music track",
		Tags:     []string{"music"},
		Access:   httpapi.Read,
		Problems: []httpapi.Problem{problem(http.StatusNotFound, http.StatusText(http.StatusNotFound))},
	}, never[TrackInput, TrackOutput])
	// legacy: server/internal/api/assets/albums.go:248-262
	httpapi.Register(api, httpapi.Operation{
		Method:      http.MethodDelete,
		Path:        "/api/v1/albums/{id}",
		Summary:     "Delete album",
		Description: "Delete an album by its ID",
		Tags:        []string{"albums"},
		Access:      httpapi.Write,
		Success:     "Album deleted successfully",
		Problems: []httpapi.Problem{
			problem(http.StatusBadRequest, "Invalid album ID"),
			problem(http.StatusUnauthorized, "Unauthorized"),
			problem(http.StatusForbidden, "Forbidden"),
			problem(http.StatusNotFound, "Album not found"),
			problem(http.StatusInternalServerError, "Failed to delete album"),
		},
	}, never[AlbumInput, SuccessOutput])
	// legacy: server/internal/api/assets/lifecycle.go:316-329; its busy 503
	// is Finish's.
	httpapi.Register(api, httpapi.Operation{
		Method:      http.MethodDelete,
		Path:        "/api/v1/assets/{id}",
		Summary:     "Delete asset",
		Description: "Move every file of the asset into its Repository's trash (.lumilio/trash). The asset is hidden from browsing with its metadata kept and can be restored until the trash retention expires. Nothing moves when a Repository is offline or a file changed since the last scan.",
		Tags:        []string{"assets"},
		Access:      httpapi.Write,
		Success:     "Asset deleted successfully",
		Problems: []httpapi.Problem{
			problem(http.StatusBadRequest, "Invalid asset ID format"),
			problem(http.StatusConflict, "asset_offline, asset_missing, or repository/conflict; no files moved"),
			problem(http.StatusInternalServerError, "Internal server error"),
		},
	}, never[AssetLifecycleInput, MessageOutput])
}

// The five operations and every non-Problem schema they reach are the
// contract's, byte for byte.
func TestFragmentIsTheContracts(t *testing.T) {
	httpapitest.Fragment(t, registerShared)
}

// A drift the fragment must see: one tag the old struct did not have.
func TestFragmentSeesADrift(t *testing.T) {
	type drifted struct {
		ID int32 `path:"id" doc:"Album ID" minimum:"1"`
	}
	api := httpapi.NewSpecAPI()
	httpapi.Register(api, httpapi.Operation{
		Method: http.MethodDelete, Path: "/api/v1/albums/{id}", Summary: "Delete album",
		Description: "Delete an album by its ID", Tags: []string{"albums"}, Access: httpapi.Write,
		Success: "Album deleted successfully",
		Problems: []httpapi.Problem{
			problem(http.StatusBadRequest, "Invalid album ID"),
			problem(http.StatusUnauthorized, "Unauthorized"),
			problem(http.StatusForbidden, "Forbidden"),
			problem(http.StatusNotFound, "Album not found"),
			problem(http.StatusInternalServerError, "Failed to delete album"),
		},
	}, never[drifted, SuccessOutput])
	if err := httpapi.Finish(api); err != nil {
		t.Fatal(err)
	}
	exported, err := httpapi.Export(api)
	if err != nil {
		t.Fatal(err)
	}
	ops := api.Operations()
	got, _ := httpapitest.FragmentOf(exported, ops)
	want, _ := httpapitest.FragmentOf(httpapi.ContractDocument(), ops)
	if bytes.Equal(got, want) {
		t.Fatal("a drifted parameter documents as the contract's")
	}
}

// The info block, the security scheme and the OpenAPI version of the
// document are the contract's too.
func TestHeaderIsTheContracts(t *testing.T) {
	api := httpapi.NewSpecAPI()
	registerShared(api)
	if err := httpapi.Finish(api); err != nil {
		t.Fatal(err)
	}
	ours, err := httpapi.Export(api)
	if err != nil {
		t.Fatal(err)
	}
	contract := httpapi.ContractDocument()
	for _, key := range []string{`"openapi": `, `"info": {`, `"securitySchemes": {`} {
		a, b := block(contract, key), block(ours, key)
		if a == nil || !bytes.Equal(a, b) {
			t.Fatalf("%s differs:\ncontract %s\nours %s", key, a, b)
		}
	}
}

// block is the text from key to the end of its value in a document Export
// wrote (four-space indentation, one member per line).
func block(doc []byte, key string) []byte {
	i := bytes.Index(doc, []byte(key))
	if i < 0 {
		return nil
	}
	lineStart := bytes.LastIndexByte(doc[:i], '\n') + 1
	indent := doc[lineStart:i]
	rest := doc[i:]
	if !bytes.HasSuffix([]byte(key), []byte("{")) {
		return rest[:bytes.IndexByte(rest, '\n')]
	}
	end := bytes.Index(rest, append(append([]byte("\n"), indent...), '}'))
	return rest[:end+len(indent)+2]
}
