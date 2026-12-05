package music

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"server/internal/api/httpx"
	"server/internal/api/problem"
	"server/internal/auth"
	"server/internal/music"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/humatest"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// fakeService records what the operations asked for; a method the test does
// not set panics through the embedded nil interface.
type fakeService struct {
	music.Service
	listTracks   func(ownerID int32, query, sort, artistID string, likedOnly bool, limit, offset int) (music.TrackPage, error)
	listAlbums   func(ownerID int32, query string, favoritesOnly bool, limit, offset int) (music.AlbumPage, error)
	getTrack     func(ownerID int32, trackID uuid.UUID) (music.Track, error)
	assignAlbum  func(ownerID int32, trackID uuid.UUID, albumID *uuid.UUID, revision int64) error
	updateTrack  func(ownerID int32, trackID uuid.UUID, patch music.TrackPatch, revision int64) (music.Track, error)
	updateLyrics func(ownerID int32, trackID uuid.UUID, content string, revision int64) (music.Lyrics, error)
	removeEntry  func(ownerID int32, playlistID uuid.UUID, entryID string, revision int64) error
	createSess   func(ownerID int32, source music.PlaybackSource) (music.PlaybackSession, error)
	listPlayback func(ownerID int32, sessionID uuid.UUID, limit, offset int) (music.PlaybackPage, error)
}

func (f *fakeService) ListTracks(_ context.Context, ownerID int32, query, sort, artistID string, likedOnly bool, limit, offset int) (music.TrackPage, error) {
	return f.listTracks(ownerID, query, sort, artistID, likedOnly, limit, offset)
}

func (f *fakeService) ListAlbums(_ context.Context, ownerID int32, query string, favoritesOnly bool, limit, offset int) (music.AlbumPage, error) {
	return f.listAlbums(ownerID, query, favoritesOnly, limit, offset)
}

func (f *fakeService) GetTrack(_ context.Context, ownerID int32, trackID uuid.UUID) (music.Track, error) {
	return f.getTrack(ownerID, trackID)
}

func (f *fakeService) AssignTrackAlbum(_ context.Context, ownerID int32, trackID uuid.UUID, albumID *uuid.UUID, revision int64) error {
	return f.assignAlbum(ownerID, trackID, albumID, revision)
}

func (f *fakeService) UpdateTrack(_ context.Context, ownerID int32, trackID uuid.UUID, patch music.TrackPatch, revision int64) (music.Track, error) {
	return f.updateTrack(ownerID, trackID, patch, revision)
}

func (f *fakeService) UpdateLyrics(_ context.Context, ownerID int32, trackID uuid.UUID, content string, revision int64) (music.Lyrics, error) {
	return f.updateLyrics(ownerID, trackID, content, revision)
}

func (f *fakeService) RemovePlaylistEntry(_ context.Context, ownerID int32, playlistID uuid.UUID, entryID string, revision int64) error {
	return f.removeEntry(ownerID, playlistID, entryID, revision)
}

func (f *fakeService) CreatePlaybackSession(_ context.Context, ownerID int32, source music.PlaybackSource) (music.PlaybackSession, error) {
	return f.createSess(ownerID, source)
}

func (f *fakeService) ListPlaybackEntries(_ context.Context, ownerID int32, sessionID uuid.UUID, limit, offset int) (music.PlaybackPage, error) {
	return f.listPlayback(ownerID, sessionID, limit, offset)
}

// newTestAPI registers the operations for the signed-in user 7, as the Auth
// guard would leave the request.
func newTestAPI(t *testing.T, service music.Service) humatest.TestAPI {
	t.Helper()
	_, api := humatest.New(t, httpx.Config())
	api.UseMiddleware(func(ctx huma.Context, next func(huma.Context)) {
		next(huma.WithContext(ctx, httpx.WithPrincipal(ctx.Context(), &auth.UserResponse{UserID: 7, Role: "user"})))
	})
	Register(api, service)
	return api
}

func requireProblem(t *testing.T, status int, response interface {
	Result() *http.Response
}) {
	t.Helper()
	result := response.Result()
	require.Equal(t, status, result.StatusCode)
	require.Equal(t, problem.MediaType, result.Header.Get("Content-Type"))
	var details problem.Details
	require.NoError(t, json.NewDecoder(result.Body).Decode(&details))
	require.Equal(t, status, details.Status)
}

func TestListsArePagedWithinTheirBoundsForTheSignedInUser(t *testing.T) {
	var gotLimit, gotOffset int
	var gotLiked bool
	service := &fakeService{listTracks: func(ownerID int32, query, sort, artistID string, likedOnly bool, limit, offset int) (music.TrackPage, error) {
		require.Equal(t, int32(7), ownerID)
		require.Equal(t, "rain", query)
		require.Equal(t, "artist", sort)
		gotLimit, gotOffset, gotLiked = limit, offset, likedOnly
		return music.TrackPage{Limit: limit, Offset: offset}, nil
	}}
	api := newTestAPI(t, service)

	response := api.Get("/api/v1/music/tracks?query=rain&sort=artist")
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	require.Equal(t, 50, gotLimit)
	require.Equal(t, 0, gotOffset)
	require.False(t, gotLiked)
	require.JSONEq(t, `{"items":[],"total":0,"offset":0,"limit":50}`, response.Body.String())

	require.Equal(t, http.StatusOK, api.Get("/api/v1/music/tracks?query=rain&sort=artist&limit=200&offset=3&liked_only=true").Code)
	require.Equal(t, 200, gotLimit)
	require.Equal(t, 3, gotOffset)
	require.True(t, gotLiked)

	for _, query := range []string{"limit=0", "limit=201", "limit=x", "offset=-1", "liked_only=maybe"} {
		requireProblem(t, http.StatusBadRequest, api.Get("/api/v1/music/tracks?query=rain&sort=artist&"+query))
	}
}

func TestFavoritesOnlyFiltersAlbums(t *testing.T) {
	var favorites bool
	api := newTestAPI(t, &fakeService{listAlbums: func(_ int32, _ string, favoritesOnly bool, limit, _ int) (music.AlbumPage, error) {
		favorites = favoritesOnly
		return music.AlbumPage{Limit: limit}, nil
	}})
	require.Equal(t, http.StatusOK, api.Get("/api/v1/music/albums?favorites_only=true").Code)
	require.True(t, favorites)
	require.Equal(t, http.StatusOK, api.Get("/api/v1/music/albums").Code)
	require.False(t, favorites)
}

func TestIdentifiersAreUUIDsAndNeverTheNilUUID(t *testing.T) {
	trackID := uuid.New()
	api := newTestAPI(t, &fakeService{getTrack: func(_ int32, id uuid.UUID) (music.Track, error) {
		if id != trackID {
			return music.Track{}, music.ErrNotFound
		}
		return music.Track{TrackID: id, Designation: "music", ReleasePrecision: "unknown", LifecycleState: "active"}, nil
	}})
	requireProblem(t, http.StatusBadRequest, api.Get("/api/v1/music/tracks/not-a-uuid"))
	requireProblem(t, http.StatusBadRequest, api.Get("/api/v1/music/tracks/"+uuid.Nil.String()))
	requireProblem(t, http.StatusNotFound, api.Get("/api/v1/music/tracks/"+uuid.NewString()))

	response := api.Get("/api/v1/music/tracks/" + trackID.String())
	require.Equal(t, http.StatusOK, response.Code)
	var track map[string]any
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &track))
	require.Equal(t, trackID.String(), track["track_id"])
}

// An absent album_id clears the album, an empty one also clears it, and an
// absent revision is revision 0, as the binding rules accepted.
func TestAssigningAnAlbumAcceptsAbsenceAndAnEmptyID(t *testing.T) {
	var got *uuid.UUID
	var revision int64 = -1
	api := newTestAPI(t, &fakeService{assignAlbum: func(_ int32, _ uuid.UUID, albumID *uuid.UUID, rev int64) error {
		got, revision = albumID, rev
		return nil
	}})
	path := "/api/v1/music/tracks/" + uuid.NewString() + "/album"

	response := api.Put(path, map[string]any{})
	require.Equal(t, http.StatusNoContent, response.Code, response.Body.String())
	require.Empty(t, response.Body.Bytes())
	require.NotNil(t, got)
	require.Equal(t, uuid.Nil, *got)
	require.Equal(t, int64(0), revision)

	require.Equal(t, http.StatusNoContent, api.Put(path, map[string]any{"album_id": "", "revision": 4}).Code)
	require.Equal(t, uuid.Nil, *got)
	require.Equal(t, int64(4), revision)

	albumID := uuid.New()
	require.Equal(t, http.StatusNoContent, api.Put(path, map[string]any{"album_id": albumID.String()}).Code)
	require.Equal(t, albumID, *got)

	requireProblem(t, http.StatusBadRequest, api.Put(path, map[string]any{"album_id": "nope"}))
}

func TestTrackPatchLeavesAnAbsentAlbumUnchanged(t *testing.T) {
	var patch music.TrackPatch
	api := newTestAPI(t, &fakeService{updateTrack: func(_ int32, id uuid.UUID, p music.TrackPatch, _ int64) (music.Track, error) {
		patch = p
		return music.Track{TrackID: id}, nil
	}})
	path := "/api/v1/music/tracks/" + uuid.NewString()
	require.Equal(t, http.StatusOK, api.Patch(path, map[string]any{"title": "New"}).Code)
	require.Nil(t, patch.AlbumID)
	require.Equal(t, "New", *patch.Title)
}

func TestServiceErrorsAnswerWithTheirStatus(t *testing.T) {
	for err, status := range map[error]int{
		music.ErrInvalid:          http.StatusBadRequest,
		music.ErrConflict:         http.StatusConflict,
		music.ErrUnavailable:      http.StatusConflict,
		music.ErrPlaybackExpired:  http.StatusGone,
		music.ErrPlaybackTooLarge: http.StatusRequestEntityTooLarge,
		music.ErrNotFound:         http.StatusNotFound,
		fmt.Errorf("boom"):        http.StatusInternalServerError,
	} {
		api := newTestAPI(t, &fakeService{listPlayback: func(int32, uuid.UUID, int, int) (music.PlaybackPage, error) {
			return music.PlaybackPage{}, fmt.Errorf("wrapped: %w", err)
		}})
		requireProblem(t, status, api.Get("/api/v1/music/playback-sessions/"+uuid.NewString()+"/entries"))
	}
}

func TestLyricsAreBoundedAndEitherFieldMayBeAbsent(t *testing.T) {
	api := newTestAPI(t, &fakeService{updateLyrics: func(_ int32, _ uuid.UUID, content string, revision int64) (music.Lyrics, error) {
		return music.Lyrics{Content: content, Revision: revision + 1}, nil
	}})
	path := "/api/v1/music/tracks/" + uuid.NewString() + "/lyrics"
	response := api.Put(path, map[string]any{})
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	require.JSONEq(t, `{"content":"","revision":1}`, response.Body.String())

	requireProblem(t, http.StatusBadRequest, api.Put(path, map[string]any{"revision": -1}))
	long := make([]rune, 65537)
	for index := range long {
		long[index] = 'é'
	}
	requireProblem(t, http.StatusBadRequest, api.Put(path, map[string]any{"content": string(long)}))
	require.Equal(t, http.StatusOK, api.Put(path, map[string]any{"content": string(long[:65536])}).Code)
}

func TestRemovingAnEntryParsesTheOptionalRevision(t *testing.T) {
	var revision int64 = -1
	var entry string
	api := newTestAPI(t, &fakeService{removeEntry: func(_ int32, _ uuid.UUID, entryID string, rev int64) error {
		entry, revision = entryID, rev
		return nil
	}})
	path := "/api/v1/music/playlists/" + uuid.NewString() + "/entries/e-1"
	require.Equal(t, http.StatusNoContent, api.Delete(path).Code)
	require.Equal(t, int64(0), revision)
	require.Equal(t, "e-1", entry)
	require.Equal(t, http.StatusNoContent, api.Delete(path+"?revision=9").Code)
	require.Equal(t, int64(9), revision)
	requireProblem(t, http.StatusBadRequest, api.Delete(path+"?revision=x"))
}

// Sort and artist_id are checked only when present; kind is required.
func TestPlaybackSourceIsValidatedAsTheBindingRulesDid(t *testing.T) {
	var source music.PlaybackSource
	api := newTestAPI(t, &fakeService{createSess: func(_ int32, s music.PlaybackSource) (music.PlaybackSession, error) {
		source = s
		return music.PlaybackSession{SessionID: uuid.New(), SourceKind: s.Kind}, nil
	}})
	const path = "/api/v1/music/playback-sessions"
	require.Equal(t, http.StatusOK, api.Post(path, map[string]any{"kind": "query", "sort": "", "artist_id": "", "id": ""}).Code)
	require.Equal(t, "query", source.Kind)
	require.Equal(t, http.StatusOK, api.Post(path, map[string]any{"kind": "album", "id": "a", "sort": "track", "artist_id": uuid.NewString()}).Code)
	require.Equal(t, "a", source.ID)

	for _, body := range []map[string]any{
		{},
		{"kind": "everything"},
		{"kind": "query", "sort": "random"},
		{"kind": "query", "artist_id": "nope"},
	} {
		requireProblem(t, http.StatusBadRequest, api.Post(path, body))
	}
}
