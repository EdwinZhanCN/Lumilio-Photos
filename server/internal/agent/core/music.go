package core

import (
	"context"
	"database/sql"
	"errors"
	"github.com/google/uuid"
	"server/internal/catalog/dbtypes"
	"server/internal/catalog/repo"
	"strings"
)

const MaxMusicSelection = 100

type MusicSearch struct {
	RefID                 string  `json:"ref_id,omitempty" jsonschema:"description=Optional existing selection ref to refine; always use the latest attached selection when refining"`
	Query                 string  `json:"query,omitempty"`
	Artist                string  `json:"artist,omitempty"`
	ExcludeArtist         string  `json:"exclude_artist,omitempty"`
	Genre                 string  `json:"genre,omitempty"`
	LikedOnly             bool    `json:"liked_only,omitempty"`
	MinRating             int     `json:"min_rating,omitempty" jsonschema:"minimum=0,maximum=5"`
	MissingCover          bool    `json:"missing_cover,omitempty"`
	MissingLyrics         bool    `json:"missing_lyrics,omitempty"`
	DurationBudgetSeconds float64 `json:"duration_budget_seconds,omitempty" jsonschema:"description=Maximum total duration; excludes tracks with unknown duration"`
	DiverseArtists        bool    `json:"diverse_artists,omitempty" jsonschema:"description=Round-robin artist ordering before selection"`
	Limit                 int     `json:"limit,omitempty" jsonschema:"minimum=1,maximum=100"`
}

// MusicTrack is an owner-visible music track as the Agent selects and shows
// it.
type MusicTrack struct {
	TrackID    uuid.UUID
	Title      string
	ArtistName string
	AlbumTitle string
	Genre      string
	// Duration is nil when the length is unknown.
	Duration         *float64
	Rating           *int64
	Liked            bool
	OriginalFilename string
	MimeType         string
}

func toMusicTracks(rows []repo.SearchAgentMusicRow) []MusicTrack {
	if rows == nil {
		return nil
	}
	out := make([]MusicTrack, len(rows))
	for i, row := range rows {
		out[i] = MusicTrack{
			TrackID: row.TrackID, Title: row.Title, ArtistName: row.ArtistName,
			AlbumTitle: row.AlbumTitle, Genre: row.Genre, Duration: row.Duration,
			Rating: row.Rating, Liked: row.Liked,
			OriginalFilename: row.OriginalFilename, MimeType: row.MimeType,
		}
	}
	return out
}

// MusicPlaylist is an owner's music playlist as an append target.
type MusicPlaylist struct {
	PlaylistID uuid.UUID
	Title      string
	// Revision is the playlist's optimistic-concurrency revision.
	Revision int64
}

func (l *AuthorizedLibrary) SearchMusic(ctx context.Context, in MusicSearch, scope []uuid.UUID) ([]MusicTrack, bool, error) {
	if in.MinRating < 0 || in.MinRating > 5 || in.DurationBudgetSeconds < 0 || in.Limit < 0 || in.Limit > MaxMusicSelection {
		return nil, false, errors.New("invalid music limits")
	}
	if scope != nil {
		if _, err := l.AuthorizeAssetIDs(ctx, l.userID, scope); err != nil {
			return nil, false, err
		}
	}
	found, err := l.queries.SearchAgentMusic(ctx, repo.SearchAgentMusicParams{OwnerID: l.userID, AssetIds: dbtypes.UUIDsJSONParam(scope), Scoped: scope != nil, Query: in.Query, Artist: in.Artist, ExcludeArtist: in.ExcludeArtist, Genre: in.Genre, LikedOnly: in.LikedOnly, MinRating: in.MinRating, MissingCover: in.MissingCover, MissingLyrics: in.MissingLyrics})
	if err != nil {
		return nil, false, err
	}
	rows := toMusicTracks(found)
	truncated := len(rows) > 2000
	if truncated {
		rows = rows[:2000]
	}
	if scope != nil {
		byID := make(map[uuid.UUID]MusicTrack, len(rows))
		for _, row := range rows {
			byID[row.TrackID] = row
		}
		rows = nil
		for _, id := range scope {
			if row, ok := byID[id]; ok {
				rows = append(rows, row)
			}
		}
	}
	selected, limited := selectMusic(rows, in)
	return selected, truncated || limited, nil
}

func selectMusic(rows []MusicTrack, in MusicSearch) ([]MusicTrack, bool) {
	if in.DiverseArtists {
		groups := map[string][]MusicTrack{}
		artists := []string{}
		for _, row := range rows {
			key := strings.ToLower(strings.TrimSpace(row.ArtistName))
			if _, ok := groups[key]; !ok {
				artists = append(artists, key)
			}
			groups[key] = append(groups[key], row)
		}
		ordered := make([]MusicTrack, 0, len(rows))
		for len(ordered) < len(rows) {
			for _, artist := range artists {
				if len(groups[artist]) > 0 {
					ordered = append(ordered, groups[artist][0])
					groups[artist] = groups[artist][1:]
				}
			}
		}
		rows = ordered
	}
	limit := in.Limit
	if limit == 0 {
		limit = 30
	}
	out := make([]MusicTrack, 0, min(limit, len(rows)))
	duration := 0.0
	for _, row := range rows {
		if len(out) >= limit {
			break
		}
		if in.DurationBudgetSeconds > 0 {
			if row.Duration == nil || *row.Duration <= 0 || duration+*row.Duration > in.DurationBudgetSeconds {
				continue
			}
			duration += *row.Duration
		}
		out = append(out, row)
	}
	return out, len(out) < len(rows)
}

// MusicTracks rejects partial snapshots and restores the exact authorized order.
func (l *AuthorizedLibrary) MusicTracks(ctx context.Context, ids []uuid.UUID) ([]MusicTrack, error) {
	if len(ids) > MaxMusicSelection {
		return nil, errors.New("music snapshot too large")
	}
	rows, _, err := l.SearchMusic(ctx, MusicSearch{Limit: MaxMusicSelection}, ids)
	if err != nil {
		return nil, err
	}
	if len(rows) != len(ids) {
		return nil, sql.ErrNoRows
	}
	return rows, nil
}

func (l *AuthorizedLibrary) LookupMusicPlaylists(ctx context.Context, query string) ([]MusicPlaylist, error) {
	rows, err := l.queries.LookupAgentMusicPlaylists(ctx, repo.LookupAgentMusicPlaylistsParams{OwnerID: l.userID, Query: &query})
	if rows == nil {
		return nil, err
	}
	out := make([]MusicPlaylist, len(rows))
	for i, row := range rows {
		out[i] = MusicPlaylist{PlaylistID: row.PlaylistID, Title: row.Title, Revision: row.Revision}
	}
	return out, err
}
func (l *AuthorizedLibrary) MusicPlaylist(ctx context.Context, id uuid.UUID) (MusicPlaylist, error) {
	row, err := l.queries.GetMusicPlaylist(ctx, repo.GetMusicPlaylistParams{OwnerID: l.userID, PlaylistID: id})
	if err != nil {
		return MusicPlaylist{}, err
	}
	return MusicPlaylist{PlaylistID: row.PlaylistID, Title: row.Title, Revision: row.Revision}, nil
}
