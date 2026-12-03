package music

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"

	"server/internal/api/dto"
	"server/internal/api/httpx"
	"server/internal/api/problem"
	"server/internal/music"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
)

// Page is the paging of a music list. A value out of range is the
// about:blank 400, as it always was.
type Page struct {
	Limit  int `query:"limit" default:"50" minimum:"1" maximum:"200" doc:"Maximum number of results"`
	Offset int `query:"offset" default:"0" minimum:"0" doc:"Number of results to skip"`
}

// ListTracksInput filters and pages the tracks.
type ListTracksInput struct {
	Query     string `query:"query" doc:"Search title, artist, album, or filename"`
	Sort      string `query:"sort" doc:"Sort by title, artist, album, or track"`
	LikedOnly bool   `query:"liked_only" doc:"Only liked tracks"`
	ArtistID  string `query:"artist_id" doc:"Filter by artist identity"`
	Page
}

// ListAlbumsInput filters and pages the albums.
type ListAlbumsInput struct {
	Query         string `query:"query" doc:"Search album title"`
	FavoritesOnly bool   `query:"favorites_only" doc:"Only favorite albums"`
	Page
}

// ListArtistsInput filters and pages the artists.
type ListArtistsInput struct {
	FavoritesOnly bool   `query:"favorites_only" doc:"Only favorite artists"`
	Query         string `query:"query" doc:"Search artist name"`
	Page
}

// ListPlaylistsInput pages the playlists.
type ListPlaylistsInput struct {
	Page
}

// TrackInput names a track.
type TrackInput struct {
	ID string `path:"id" format:"uuid" doc:"Track UUID"`
}

// UpdateTrackInput is a change to a track.
type UpdateTrackInput struct {
	ID   string `path:"id" format:"uuid" doc:"Track UUID"`
	Body MusicTrackPatchRequestDTO
}

// SetTrackDesignationInput changes a track's designation.
type SetTrackDesignationInput struct {
	ID   string `path:"id" format:"uuid" doc:"Track UUID"`
	Body MusicDesignationRequestDTO
}

// AssignTrackAlbumInput assigns or clears a track's album.
type AssignTrackAlbumInput struct {
	ID   string `path:"id" format:"uuid" doc:"Track UUID"`
	Body MusicAlbumAssignmentRequestDTO
}

// UpdateLyricsInput stores a track's lyrics.
type UpdateLyricsInput struct {
	ID   string `path:"id" format:"uuid" doc:"Track UUID"`
	Body MusicLyricsDTO
}

// AlbumInput names an album.
type AlbumInput struct {
	ID string `path:"id" format:"uuid" doc:"Album UUID"`
}

// CreateAlbumInput is a new album.
type CreateAlbumInput struct {
	Body MusicAlbumCreateRequestDTO
}

// UpdateAlbumInput is a change to an album.
type UpdateAlbumInput struct {
	ID   string `path:"id" format:"uuid" doc:"Album UUID"`
	Body MusicAlbumPatchRequestDTO
}

// ArtistInput names an artist.
type ArtistInput struct {
	ID string `path:"id" format:"uuid" doc:"Artist UUID"`
}

// UpdateArtistInput is a change to an artist.
type UpdateArtistInput struct {
	ID   string `path:"id" format:"uuid" doc:"Artist UUID"`
	Body MusicArtistPatchRequestDTO
}

// PlaylistInput names a playlist.
type PlaylistInput struct {
	ID string `path:"id" format:"uuid" doc:"Playlist UUID"`
}

// CreatePlaylistInput is a new playlist.
type CreatePlaylistInput struct {
	Body MusicPlaylistCreateRequestDTO
}

// UpdatePlaylistInput is a change to a playlist.
type UpdatePlaylistInput struct {
	ID   string `path:"id" format:"uuid" doc:"Playlist UUID"`
	Body MusicPlaylistPatchRequestDTO
}

// AddPlaylistEntryInput appends an entry.
type AddPlaylistEntryInput struct {
	ID   string `path:"id" format:"uuid" doc:"Playlist UUID"`
	Body MusicPlaylistEntryCreateRequestDTO
}

// RemovePlaylistEntryInput names the entry to remove.
type RemovePlaylistEntryInput struct {
	ID       string `path:"id" format:"uuid" doc:"Playlist UUID"`
	EntryID  string `path:"entryId" doc:"Entry UUID"`
	Revision int64  `query:"revision" doc:"Expected playlist revision"`
}

// ReorderPlaylistInput is the complete new order.
type ReorderPlaylistInput struct {
	ID   string `path:"id" format:"uuid" doc:"Playlist UUID"`
	Body MusicPlaylistReorderRequestDTO
}

// CreatePlaybackSessionInput is the source to snapshot.
type CreatePlaybackSessionInput struct {
	Body MusicPlaybackSourceRequestDTO
}

// PlaybackSessionInput names a playback session.
type PlaybackSessionInput struct {
	ID string `path:"id" format:"uuid" doc:"Session UUID"`
}

// ListPlaybackEntriesInput pages a playback session.
type ListPlaybackEntriesInput struct {
	ID string `path:"id" format:"uuid" doc:"Session UUID"`
	Page
}

// TrackOutput is one track.
type TrackOutput struct {
	Body dto.MusicTrackDTO
}

// TrackPageOutput is one page of tracks.
type TrackPageOutput struct {
	Body MusicTrackPageDTO
}

// LyricsOutput is a track's lyrics.
type LyricsOutput struct {
	Body MusicLyricsDTO
}

// AlbumOutput is one album.
type AlbumOutput struct {
	Body MusicAlbumDTO
}

// AlbumPageOutput is one page of albums.
type AlbumPageOutput struct {
	Body MusicAlbumPageDTO
}

// ArtistOutput is one artist.
type ArtistOutput struct {
	Body MusicArtistDTO
}

// ArtistPageOutput is one page of artists.
type ArtistPageOutput struct {
	Body MusicArtistPageDTO
}

// PlaylistOutput is one playlist.
type PlaylistOutput struct {
	Body MusicPlaylistDTO
}

// PlaylistPageOutput is one page of playlists.
type PlaylistPageOutput struct {
	Body MusicPlaylistPageDTO
}

// PlaylistEntriesOutput is a playlist's ordered entries.
type PlaylistEntriesOutput struct {
	Body MusicPlaylistEntriesResponseDTO
}

// PlaylistEntryOutput is one playlist entry.
type PlaylistEntryOutput struct {
	Body MusicPlaylistEntryDTO
}

// PlaybackSessionOutput is a playback session.
type PlaybackSessionOutput struct {
	Body MusicPlaybackSessionDTO
}

// PlaybackPageOutput is one page of a playback session.
type PlaybackPageOutput struct {
	Body MusicPlaybackPageDTO
}

// guards are the music group's: a signed-in user on an initialized Server.
var guards = []httpx.Guard{httpx.Auth, httpx.Initialized}

var playbackSorts = map[string]bool{"title": true, "artist": true, "album": true, "track": true}

// Register adds the music library, playlist, and playback operations to
// api. The service is used only when a request arrives.
func Register(api huma.API, service music.Service) {
	registerTracks(api, service)
	registerAlbums(api, service)
	registerArtists(api, service)
	registerPlaylists(api, service)
	registerPlayback(api, service)
}

// operation is a music operation: tagged music, behind the group's guards,
// documenting the Problems with the given statuses.
func operation(method, path, summary string, problemStatuses ...int) httpx.Operation {
	problems := make([]httpx.Problem, 0, len(problemStatuses))
	for _, status := range problemStatuses {
		problems = append(problems, httpx.Problem{Status: status, Description: http.StatusText(status)})
	}
	return httpx.Operation{
		Method: method, Path: path, Summary: summary,
		Tags: []string{"music"}, Guards: guards, Problems: problems,
	}
}

// noContent is a music operation that answers 204.
func noContent(method, path, summary string, problemStatuses ...int) httpx.Operation {
	op := operation(method, path, summary, problemStatuses...)
	op.Status = http.StatusNoContent
	op.Success = http.StatusText(http.StatusNoContent)
	return op
}

func registerTracks(api huma.API, service music.Service) {
	httpx.Register(api, operation(http.MethodGet, "/api/v1/music/tracks", "List music tracks", http.StatusUnauthorized),
		func(ctx context.Context, input *ListTracksInput) (*TrackPageOutput, error) {
			ownerID, err := owner(ctx)
			if err != nil {
				return nil, err
			}
			page, err := service.ListTracks(ctx, ownerID, input.Query, input.Sort, input.ArtistID, input.LikedOnly, input.Limit, input.Offset)
			if err != nil {
				return nil, fail(ctx, err)
			}
			result := MusicTrackPageDTO{Total: page.Total, Offset: page.Offset, Limit: page.Limit, Items: make([]dto.MusicTrackDTO, 0, len(page.Items))}
			for _, track := range page.Items {
				result.Items = append(result.Items, toTrackDTO(track))
			}
			return &TrackPageOutput{Body: result}, nil
		})

	httpx.Register(api, operation(http.MethodGet, "/api/v1/music/tracks/{id}", "Get music track", http.StatusNotFound),
		func(ctx context.Context, input *TrackInput) (*TrackOutput, error) {
			ownerID, trackID, err := ownerAnd(ctx, input.ID, "track id")
			if err != nil {
				return nil, err
			}
			track, err := service.GetTrack(ctx, ownerID, trackID)
			if err != nil {
				return nil, fail(ctx, err)
			}
			return &TrackOutput{Body: toTrackDTO(track)}, nil
		})

	httpx.Register(api, operation(http.MethodPatch, "/api/v1/music/tracks/{id}", "Update music track", http.StatusConflict),
		func(ctx context.Context, input *UpdateTrackInput) (*TrackOutput, error) {
			ownerID, trackID, err := ownerAnd(ctx, input.ID, "track id")
			if err != nil {
				return nil, err
			}
			request := input.Body
			albumID, err := parseOptionalID(ctx, request.AlbumID, "album id")
			if err != nil {
				return nil, err
			}
			patch := music.TrackPatch{
				Title: request.Title, AlbumTitle: request.AlbumTitle, ArtistName: request.ArtistName,
				AlbumArtistName: request.AlbumArtistName, Genre: request.Genre, ReleaseDate: request.ReleaseDate,
				ReleasePrecision: request.ReleasePrecision, Edition: request.Edition, DiscNumber: request.DiscNumber,
				DiscTotal: request.DiscTotal, TrackNumber: request.TrackNumber, TrackTotal: request.TrackTotal,
				Compilation: request.Compilation, Designation: request.Designation, AlbumID: albumID,
				Artists: request.ArtistNames, AlbumArtists: request.AlbumArtistNames,
			}
			track, err := service.UpdateTrack(ctx, ownerID, trackID, patch, request.Revision)
			if err != nil {
				return nil, fail(ctx, err)
			}
			return &TrackOutput{Body: toTrackDTO(track)}, nil
		})

	httpx.Register(api, operation(http.MethodPost, "/api/v1/music/tracks/{id}/reset-overrides", "Reset music track overrides"),
		func(ctx context.Context, input *TrackInput) (*TrackOutput, error) {
			ownerID, trackID, err := ownerAnd(ctx, input.ID, "track id")
			if err != nil {
				return nil, err
			}
			track, err := service.ResetTrackOverrides(ctx, ownerID, trackID)
			if err != nil {
				return nil, fail(ctx, err)
			}
			return &TrackOutput{Body: toTrackDTO(track)}, nil
		})

	httpx.Register(api, operation(http.MethodPut, "/api/v1/music/tracks/{id}/designation", "Set music track designation"),
		func(ctx context.Context, input *SetTrackDesignationInput) (*TrackOutput, error) {
			ownerID, trackID, err := ownerAnd(ctx, input.ID, "track id")
			if err != nil {
				return nil, err
			}
			track, err := service.SetTrackDesignation(ctx, ownerID, trackID, input.Body.Designation, input.Body.Revision)
			if err != nil {
				return nil, fail(ctx, err)
			}
			return &TrackOutput{Body: toTrackDTO(track)}, nil
		})

	httpx.Register(api, noContent(http.MethodPut, "/api/v1/music/tracks/{id}/album", "Assign music album to track"),
		func(ctx context.Context, input *AssignTrackAlbumInput) (*struct{}, error) {
			ownerID, trackID, err := ownerAnd(ctx, input.ID, "track id")
			if err != nil {
				return nil, err
			}
			albumID, err := parseOptionalID(ctx, input.Body.AlbumID, "album id")
			if err != nil {
				return nil, err
			}
			if input.Body.AlbumID == nil {
				cleared := uuid.Nil
				albumID = &cleared
			}
			if err := service.AssignTrackAlbum(ctx, ownerID, trackID, albumID, input.Body.Revision); err != nil {
				return nil, fail(ctx, err)
			}
			return &struct{}{}, nil
		})

	httpx.Register(api, operation(http.MethodGet, "/api/v1/music/tracks/{id}/lyrics", "Get local track lyrics"),
		func(ctx context.Context, input *TrackInput) (*LyricsOutput, error) {
			ownerID, trackID, err := ownerAnd(ctx, input.ID, "track id")
			if err != nil {
				return nil, err
			}
			lyrics, err := service.GetLyrics(ctx, ownerID, trackID)
			if err != nil {
				return nil, fail(ctx, err)
			}
			return &LyricsOutput{Body: MusicLyricsDTO{Content: lyrics.Content, Revision: lyrics.Revision}}, nil
		})

	httpx.Register(api, operation(http.MethodPut, "/api/v1/music/tracks/{id}/lyrics", "Save local track lyrics"),
		func(ctx context.Context, input *UpdateLyricsInput) (*LyricsOutput, error) {
			ownerID, trackID, err := ownerAnd(ctx, input.ID, "track id")
			if err != nil {
				return nil, err
			}
			lyrics, err := service.UpdateLyrics(ctx, ownerID, trackID, input.Body.Content, input.Body.Revision)
			if err != nil {
				return nil, fail(ctx, err)
			}
			return &LyricsOutput{Body: MusicLyricsDTO{Content: lyrics.Content, Revision: lyrics.Revision}}, nil
		})
}

func registerAlbums(api huma.API, service music.Service) {
	httpx.Register(api, operation(http.MethodGet, "/api/v1/music/albums", "List music albums"),
		func(ctx context.Context, input *ListAlbumsInput) (*AlbumPageOutput, error) {
			ownerID, err := owner(ctx)
			if err != nil {
				return nil, err
			}
			page, err := service.ListAlbums(ctx, ownerID, input.Query, input.FavoritesOnly, input.Limit, input.Offset)
			if err != nil {
				return nil, fail(ctx, err)
			}
			result := MusicAlbumPageDTO{Total: page.Total, Offset: page.Offset, Limit: page.Limit, Items: make([]MusicAlbumDTO, 0, len(page.Items))}
			for _, album := range page.Items {
				result.Items = append(result.Items, toAlbumDTO(album))
			}
			return &AlbumPageOutput{Body: result}, nil
		})

	httpx.Register(api, operation(http.MethodGet, "/api/v1/music/albums/{id}", "Get music album"),
		func(ctx context.Context, input *AlbumInput) (*AlbumOutput, error) {
			ownerID, albumID, err := ownerAnd(ctx, input.ID, "album id")
			if err != nil {
				return nil, err
			}
			album, err := service.GetAlbum(ctx, ownerID, albumID)
			if err != nil {
				return nil, fail(ctx, err)
			}
			return &AlbumOutput{Body: toAlbumDTO(album)}, nil
		})

	httpx.Register(api, operation(http.MethodPost, "/api/v1/music/albums", "Create music album"),
		func(ctx context.Context, input *CreateAlbumInput) (*AlbumOutput, error) {
			ownerID, err := owner(ctx)
			if err != nil {
				return nil, err
			}
			request := input.Body
			coverAssetID, err := parseOptionalID(ctx, request.CoverAssetID, "cover asset id")
			if err != nil {
				return nil, err
			}
			album, err := service.CreateAlbum(ctx, ownerID, request.Title, request.ReleaseDate, request.ReleasePrecision, request.Edition, coverAssetID, request.ArtistNames)
			if err != nil {
				return nil, fail(ctx, err)
			}
			return &AlbumOutput{Body: toAlbumDTO(album)}, nil
		})

	httpx.Register(api, operation(http.MethodPatch, "/api/v1/music/albums/{id}", "Update music album", http.StatusConflict),
		func(ctx context.Context, input *UpdateAlbumInput) (*AlbumOutput, error) {
			ownerID, albumID, err := ownerAnd(ctx, input.ID, "album id")
			if err != nil {
				return nil, err
			}
			request := input.Body
			coverAssetID, err := parseOptionalID(ctx, request.CoverAssetID, "cover asset id")
			if err != nil {
				return nil, err
			}
			patch := music.AlbumPatch{
				Favorite: request.Favorite, Title: request.Title, ReleaseDate: request.ReleaseDate,
				ReleasePrecision: request.ReleasePrecision, Edition: request.Edition, ArtistNames: request.ArtistNames,
				CoverAssetID: coverAssetID,
			}
			album, err := service.UpdateAlbum(ctx, ownerID, albumID, patch, request.Revision)
			if err != nil {
				return nil, fail(ctx, err)
			}
			return &AlbumOutput{Body: toAlbumDTO(album)}, nil
		})
}

func registerArtists(api huma.API, service music.Service) {
	httpx.Register(api, operation(http.MethodGet, "/api/v1/music/artists", "List music artists"),
		func(ctx context.Context, input *ListArtistsInput) (*ArtistPageOutput, error) {
			ownerID, err := owner(ctx)
			if err != nil {
				return nil, err
			}
			page, err := service.ListArtists(ctx, ownerID, input.Query, input.FavoritesOnly, input.Limit, input.Offset)
			if err != nil {
				return nil, fail(ctx, err)
			}
			result := MusicArtistPageDTO{Total: page.Total, Offset: page.Offset, Limit: page.Limit, Items: make([]MusicArtistDTO, 0, len(page.Items))}
			for _, artist := range page.Items {
				result.Items = append(result.Items, toArtistDTO(artist))
			}
			return &ArtistPageOutput{Body: result}, nil
		})

	httpx.Register(api, operation(http.MethodGet, "/api/v1/music/artists/{id}", "Get music artist"),
		func(ctx context.Context, input *ArtistInput) (*ArtistOutput, error) {
			ownerID, artistID, err := ownerAnd(ctx, input.ID, "artist id")
			if err != nil {
				return nil, err
			}
			artist, err := service.GetArtist(ctx, ownerID, artistID)
			if err != nil {
				return nil, fail(ctx, err)
			}
			return &ArtistOutput{Body: toArtistDTO(artist)}, nil
		})

	httpx.Register(api, operation(http.MethodPatch, "/api/v1/music/artists/{id}", "Update music artist"),
		func(ctx context.Context, input *UpdateArtistInput) (*ArtistOutput, error) {
			ownerID, artistID, err := ownerAnd(ctx, input.ID, "artist id")
			if err != nil {
				return nil, err
			}
			artist, err := service.UpdateArtist(ctx, ownerID, artistID, music.ArtistPatch{Favorite: input.Body.Favorite, DisplayName: input.Body.DisplayName}, input.Body.Revision)
			if err != nil {
				return nil, fail(ctx, err)
			}
			return &ArtistOutput{Body: toArtistDTO(artist)}, nil
		})
}

func registerPlaylists(api huma.API, service music.Service) {
	httpx.Register(api, operation(http.MethodGet, "/api/v1/music/playlists", "List music playlists"),
		func(ctx context.Context, input *ListPlaylistsInput) (*PlaylistPageOutput, error) {
			ownerID, err := owner(ctx)
			if err != nil {
				return nil, err
			}
			page, err := service.ListPlaylists(ctx, ownerID, input.Limit, input.Offset)
			if err != nil {
				return nil, fail(ctx, err)
			}
			result := MusicPlaylistPageDTO{Total: page.Total, Offset: page.Offset, Limit: page.Limit, Items: make([]MusicPlaylistDTO, 0, len(page.Items))}
			for _, playlist := range page.Items {
				result.Items = append(result.Items, toPlaylistDTO(playlist))
			}
			return &PlaylistPageOutput{Body: result}, nil
		})

	httpx.Register(api, operation(http.MethodPost, "/api/v1/music/playlists", "Create music playlist"),
		func(ctx context.Context, input *CreatePlaylistInput) (*PlaylistOutput, error) {
			ownerID, err := owner(ctx)
			if err != nil {
				return nil, err
			}
			playlist, err := service.CreatePlaylist(ctx, ownerID, input.Body.Title, input.Body.Description)
			if err != nil {
				return nil, fail(ctx, err)
			}
			return &PlaylistOutput{Body: toPlaylistDTO(playlist)}, nil
		})

	httpx.Register(api, operation(http.MethodGet, "/api/v1/music/playlists/{id}", "Get music playlist"),
		func(ctx context.Context, input *PlaylistInput) (*PlaylistOutput, error) {
			ownerID, playlistID, err := ownerAnd(ctx, input.ID, "playlist id")
			if err != nil {
				return nil, err
			}
			playlist, err := service.GetPlaylist(ctx, ownerID, playlistID)
			if err != nil {
				return nil, fail(ctx, err)
			}
			return &PlaylistOutput{Body: toPlaylistDTO(playlist)}, nil
		})

	httpx.Register(api, operation(http.MethodPatch, "/api/v1/music/playlists/{id}", "Update music playlist"),
		func(ctx context.Context, input *UpdatePlaylistInput) (*PlaylistOutput, error) {
			ownerID, playlistID, err := ownerAnd(ctx, input.ID, "playlist id")
			if err != nil {
				return nil, err
			}
			playlist, err := service.UpdatePlaylist(ctx, ownerID, playlistID, input.Body.Title, input.Body.Description, input.Body.Revision)
			if err != nil {
				return nil, fail(ctx, err)
			}
			return &PlaylistOutput{Body: toPlaylistDTO(playlist)}, nil
		})

	httpx.Register(api, noContent(http.MethodDelete, "/api/v1/music/playlists/{id}", "Delete music playlist"),
		func(ctx context.Context, input *PlaylistInput) (*struct{}, error) {
			ownerID, playlistID, err := ownerAnd(ctx, input.ID, "playlist id")
			if err != nil {
				return nil, err
			}
			if err := service.DeletePlaylist(ctx, ownerID, playlistID); err != nil {
				return nil, fail(ctx, err)
			}
			return &struct{}{}, nil
		})

	httpx.Register(api, operation(http.MethodGet, "/api/v1/music/playlists/{id}/entries", "List music playlist entries"),
		func(ctx context.Context, input *PlaylistInput) (*PlaylistEntriesOutput, error) {
			ownerID, playlistID, err := ownerAnd(ctx, input.ID, "playlist id")
			if err != nil {
				return nil, err
			}
			playlist, err := service.GetPlaylist(ctx, ownerID, playlistID)
			if err != nil {
				return nil, fail(ctx, err)
			}
			entries, err := service.ListPlaylistEntries(ctx, ownerID, playlistID)
			if err != nil {
				return nil, fail(ctx, err)
			}
			result := MusicPlaylistEntriesResponseDTO{Revision: playlist.Revision, Items: make([]MusicPlaylistEntryDTO, 0, len(entries))}
			for _, entry := range entries {
				result.Items = append(result.Items, toPlaylistEntryDTO(entry))
			}
			return &PlaylistEntriesOutput{Body: result}, nil
		})

	httpx.Register(api, operation(http.MethodPost, "/api/v1/music/playlists/{id}/entries", "Add music playlist entry", http.StatusConflict),
		func(ctx context.Context, input *AddPlaylistEntryInput) (*PlaylistEntryOutput, error) {
			ownerID, playlistID, err := ownerAnd(ctx, input.ID, "playlist id")
			if err != nil {
				return nil, err
			}
			request := input.Body
			trackID, err := parseID(ctx, request.TrackID, "track id")
			if err != nil {
				return nil, err
			}
			idempotencyKey := ""
			if request.IdempotencyKey != nil {
				idempotencyKey = *request.IdempotencyKey
			}
			entry, err := service.AddPlaylistEntry(ctx, ownerID, playlistID, trackID, idempotencyKey, request.SavedTitle, request.Revision)
			if err != nil {
				return nil, fail(ctx, err)
			}
			return &PlaylistEntryOutput{Body: toPlaylistEntryDTO(entry)}, nil
		})

	httpx.Register(api, noContent(http.MethodDelete, "/api/v1/music/playlists/{id}/entries/{entryId}", "Remove music playlist entry"),
		func(ctx context.Context, input *RemovePlaylistEntryInput) (*struct{}, error) {
			ownerID, playlistID, err := ownerAnd(ctx, input.ID, "playlist id")
			if err != nil {
				return nil, err
			}
			if err := service.RemovePlaylistEntry(ctx, ownerID, playlistID, input.EntryID, input.Revision); err != nil {
				return nil, fail(ctx, err)
			}
			return &struct{}{}, nil
		})

	httpx.Register(api, noContent(http.MethodPut, "/api/v1/music/playlists/{id}/entries/reorder", "Reorder music playlist", http.StatusConflict),
		func(ctx context.Context, input *ReorderPlaylistInput) (*struct{}, error) {
			ownerID, playlistID, err := ownerAnd(ctx, input.ID, "playlist id")
			if err != nil {
				return nil, err
			}
			positions := make([]music.EntryPosition, 0, len(input.Body.Entries))
			for _, item := range input.Body.Entries {
				positions = append(positions, music.EntryPosition{EntryID: item.EntryID, Position: item.Position})
			}
			if err := service.ReorderPlaylist(ctx, ownerID, playlistID, positions, input.Body.Revision); err != nil {
				return nil, fail(ctx, err)
			}
			return &struct{}{}, nil
		})
}

func registerPlayback(api huma.API, service music.Service) {
	httpx.Register(api, operation(http.MethodPost, "/api/v1/music/playback-sessions", "Create music playback session", http.StatusRequestEntityTooLarge),
		func(ctx context.Context, input *CreatePlaybackSessionInput) (*PlaybackSessionOutput, error) {
			ownerID, err := owner(ctx)
			if err != nil {
				return nil, err
			}
			request := input.Body
			if request.Sort != "" && !playbackSorts[request.Sort] {
				return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, errors.New("sort must be one of title, artist, album, track")))
			}
			if request.ArtistID != "" {
				if _, err := uuid.Parse(request.ArtistID); err != nil {
					return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
				}
			}
			session, err := service.CreatePlaybackSession(ctx, ownerID, music.PlaybackSource{
				Sort: request.Sort, ArtistID: request.ArtistID, Kind: request.Kind, ID: request.ID,
				Query: request.Query, LikedOnly: request.LikedOnly,
			})
			if err != nil {
				return nil, fail(ctx, err)
			}
			return &PlaybackSessionOutput{Body: MusicPlaybackSessionDTO{
				SessionID: session.SessionID.String(), OwnerID: session.OwnerID, SourceKind: session.SourceKind,
				SourceID: session.SourceID, SourceRevision: session.SourceRevision, Status: session.Status,
				ExpiresAt: session.ExpiresAt, TotalEntries: session.TotalEntries,
			}}, nil
		})

	httpx.Register(api, operation(http.MethodGet, "/api/v1/music/playback-sessions/{id}/entries", "List playback entries", http.StatusGone),
		func(ctx context.Context, input *ListPlaybackEntriesInput) (*PlaybackPageOutput, error) {
			ownerID, sessionID, err := ownerAnd(ctx, input.ID, "session id")
			if err != nil {
				return nil, err
			}
			page, err := service.ListPlaybackEntries(ctx, ownerID, sessionID, input.Limit, input.Offset)
			if err != nil {
				return nil, fail(ctx, err)
			}
			result := MusicPlaybackPageDTO{Total: page.Total, Offset: page.Offset, Limit: page.Limit, Items: make([]MusicPlaybackEntryDTO, 0, len(page.Items))}
			for _, entry := range page.Items {
				item := MusicPlaybackEntryDTO{
					EntryID: entry.EntryID, Sequence: entry.Sequence, SavedTitle: entry.SavedTitle, Available: entry.Available,
					TrackTitle: entry.TrackTitle, TrackArtist: entry.TrackArtist, TrackAlbum: entry.TrackAlbum,
					MimeType: entry.MimeType, Duration: entry.Duration, SourceEntryID: entry.SourceEntryID,
				}
				if entry.TrackID != nil {
					value := entry.TrackID.String()
					item.TrackID = &value
				}
				result.Items = append(result.Items, item)
			}
			return &PlaybackPageOutput{Body: result}, nil
		})

	httpx.Register(api, noContent(http.MethodDelete, "/api/v1/music/playback-sessions/{id}", "Expire playback session"),
		func(ctx context.Context, input *PlaybackSessionInput) (*struct{}, error) {
			ownerID, sessionID, err := ownerAnd(ctx, input.ID, "session id")
			if err != nil {
				return nil, err
			}
			if err := service.ExpirePlaybackSession(ctx, ownerID, sessionID); err != nil {
				return nil, fail(ctx, err)
			}
			return &struct{}{}, nil
		})
}

// owner is the signed-in user, whose library every operation reads and
// changes; no operation takes an owner from the request.
func owner(ctx context.Context) (int32, error) {
	user, err := httpx.RequirePrincipal(ctx)
	if err != nil {
		return 0, err
	}
	return int32(user.UserID), nil
}

// ownerAnd is the signed-in user and the identifier raw, named name.
func ownerAnd(ctx context.Context, raw, name string) (int32, uuid.UUID, error) {
	ownerID, err := owner(ctx)
	if err != nil {
		return 0, uuid.Nil, err
	}
	id, err := parseID(ctx, raw, name)
	if err != nil {
		return 0, uuid.Nil, err
	}
	return ownerID, id, nil
}

// parseID parses a required identifier; the nil UUID is not one.
func parseID(ctx context.Context, raw, name string) (uuid.UUID, error) {
	id, err := uuid.Parse(strings.TrimSpace(raw))
	if err != nil || id == uuid.Nil {
		if err == nil {
			err = errors.New("invalid " + name)
		}
		return uuid.Nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
	}
	return id, nil
}

// parseOptionalID parses an optional identifier: absent is nil, and an empty
// string is the nil UUID, which clears the reference.
func parseOptionalID(ctx context.Context, raw *string, name string) (*uuid.UUID, error) {
	if raw == nil {
		return nil, nil
	}
	trimmed := strings.TrimSpace(*raw)
	if trimmed == "" {
		id := uuid.Nil
		return &id, nil
	}
	id, err := parseID(ctx, trimmed, name)
	if err != nil {
		return nil, err
	}
	return &id, nil
}

// fail answers a music service error with its Problem.
func fail(ctx context.Context, err error) error {
	switch {
	case errors.Is(err, music.ErrInvalid):
		return httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
	case errors.Is(err, music.ErrConflict), errors.Is(err, music.ErrUnavailable):
		return httpx.Fail(ctx, problem.About(http.StatusConflict, err))
	case errors.Is(err, music.ErrPlaybackExpired):
		return httpx.Fail(ctx, problem.About(http.StatusGone, err))
	case errors.Is(err, music.ErrPlaybackTooLarge):
		return httpx.Fail(ctx, problem.About(http.StatusRequestEntityTooLarge, err))
	case errors.Is(err, music.ErrNotFound), errors.Is(err, sql.ErrNoRows):
		return httpx.Fail(ctx, problem.About(http.StatusNotFound, err))
	default:
		return err
	}
}
