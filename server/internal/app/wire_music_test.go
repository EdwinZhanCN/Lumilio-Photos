package app

import (
	"slices"
	"testing"

	"lumilio.dev/server/internal/httpapi"
)

// The music wiring adds the twenty-seven operations and nothing else: no
// loop, no startup step, no fence.
func TestMusicWiringAddsOnlyItsRoutes(t *testing.T) {
	g := trashGen(t, false, false)
	if err := wireMusic(g); err != nil {
		t.Fatal(err)
	}
	if len(g.steps) != 0 || len(g.loops) != 0 || len(g.quiescers) != 0 {
		t.Errorf("steps %d, loops %d, quiescers %d", len(g.steps), len(g.loops), len(g.quiescers))
	}
	if len(g.registrations) != 1 {
		t.Fatalf("%d registrations", len(g.registrations))
	}
	api := httpapi.NewSpecAPI()
	g.registrations[0].register(api)
	if err := api.Err(); err != nil {
		t.Fatal(err)
	}
	got := api.Operations()
	slices.Sort(got)
	want := []string{
		"DELETE /api/v1/music/playback-sessions/{id}",
		"DELETE /api/v1/music/playlists/{id}",
		"DELETE /api/v1/music/playlists/{id}/entries/{entryId}",
		"GET /api/v1/music/albums",
		"GET /api/v1/music/albums/{id}",
		"GET /api/v1/music/artists",
		"GET /api/v1/music/artists/{id}",
		"GET /api/v1/music/playback-sessions/{id}/entries",
		"GET /api/v1/music/playlists",
		"GET /api/v1/music/playlists/{id}",
		"GET /api/v1/music/playlists/{id}/entries",
		"GET /api/v1/music/tracks",
		"GET /api/v1/music/tracks/{id}",
		"GET /api/v1/music/tracks/{id}/lyrics",
		"PATCH /api/v1/music/albums/{id}",
		"PATCH /api/v1/music/artists/{id}",
		"PATCH /api/v1/music/playlists/{id}",
		"PATCH /api/v1/music/tracks/{id}",
		"POST /api/v1/music/albums",
		"POST /api/v1/music/playback-sessions",
		"POST /api/v1/music/playlists",
		"POST /api/v1/music/playlists/{id}/entries",
		"POST /api/v1/music/tracks/{id}/reset-overrides",
		"PUT /api/v1/music/playlists/{id}/entries/reorder",
		"PUT /api/v1/music/tracks/{id}/album",
		"PUT /api/v1/music/tracks/{id}/designation",
		"PUT /api/v1/music/tracks/{id}/lyrics",
	}
	if !slices.Equal(got, want) {
		t.Errorf("operations = %v", got)
	}
}

func TestMusicWiringIsAtItsBatch(t *testing.T) {
	found := false
	for _, w := range sortedWirings() {
		if w.Unit == "music-svc" {
			found = w.Batch == 27
		}
	}
	if !found {
		t.Error("music-svc is not wired at batch 27")
	}
}
