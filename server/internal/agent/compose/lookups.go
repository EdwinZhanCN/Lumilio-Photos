package compose

import (
	"fmt"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
)

// PersonMatch is one named person lookup_people found; Name is nil for an
// unnamed one.
type PersonMatch struct {
	Person     int64
	Name       *string
	AssetCount int64
}

// LookupPeople is the block AgentLookupPeople; a nil query lists the most
// photographed people.
func LookupPeople(sc owner.Scope, query *string, limit int64) db.Read[[]PersonMatch] {
	return func(q db.Query) ([]PersonMatch, error) {
		user, err := userOf(sc)
		if err != nil {
			return nil, err
		}
		rows, err := agentLookupPeople(q, agentLookupPeopleParams{UserID: int64(user), NameQuery: query, Limit: limit})
		if err != nil {
			return nil, fmt.Errorf("look up people: %w", err)
		}
		out := make([]PersonMatch, 0, len(rows))
		for _, r := range rows {
			out = append(out, PersonMatch{Person: r.ClusterID, Name: r.Name, AssetCount: r.AssetCount})
		}
		return out, nil
	}
}

// AlbumMatch is one album lookup_albums found.
type AlbumMatch struct {
	Album      int64
	Title      string
	AssetCount int64
}

// LookupAlbums is the block AgentLookupAlbums; a nil query lists the largest
// albums.
func LookupAlbums(sc owner.Scope, query *string, limit int64) db.Read[[]AlbumMatch] {
	return func(q db.Query) ([]AlbumMatch, error) {
		user, err := userOf(sc)
		if err != nil {
			return nil, err
		}
		rows, err := agentLookupAlbums(q, agentLookupAlbumsParams{UserID: int64(user), TitleQuery: query, Limit: limit})
		if err != nil {
			return nil, fmt.Errorf("look up albums: %w", err)
		}
		out := make([]AlbumMatch, 0, len(rows))
		for _, r := range rows {
			out = append(out, AlbumMatch{Album: r.AlbumID, Title: r.Title, AssetCount: r.AssetCount})
		}
		return out, nil
	}
}

// EventMatch is one Event lookup_events found; StartAt and EndAt are as the
// Event is stored.
type EventMatch struct {
	Event         string
	StartAt       int64
	EndAt         int64
	TitleOverride *string
	MediaCount    int64
}

// LookupEvents is the block AgentLookupEvents; a nil query lists the newest
// Events.
func LookupEvents(sc owner.Scope, query *string, limit int64) db.Read[[]EventMatch] {
	return func(q db.Query) ([]EventMatch, error) {
		user, err := userOf(sc)
		if err != nil {
			return nil, err
		}
		rows, err := agentLookupEvents(q, agentLookupEventsParams{OwnerID: int64(user), TitleQuery: query, Limit: limit})
		if err != nil {
			return nil, fmt.Errorf("look up events: %w", err)
		}
		out := make([]EventMatch, 0, len(rows))
		for _, r := range rows {
			out = append(out, EventMatch{Event: r.EventID, StartAt: r.StartAt, EndAt: r.EndAt, TitleOverride: r.TitleOverride, MediaCount: r.MediaCount})
		}
		return out, nil
	}
}

// PlaylistMatch is one playlist lookup_music_playlists found.
type PlaylistMatch struct {
	Playlist id.ID
	Title    string
	Revision int64
}

// LookupMusicPlaylists is the block LookupAgentMusicPlaylists.
func LookupMusicPlaylists(sc owner.Scope, query string) db.Read[[]PlaylistMatch] {
	return func(q db.Query) ([]PlaylistMatch, error) {
		user, err := userOf(sc)
		if err != nil {
			return nil, err
		}
		rows, err := lookupAgentMusicPlaylists(q, lookupAgentMusicPlaylistsParams{OwnerID: int64(user), Query: query})
		if err != nil {
			return nil, fmt.Errorf("look up playlists: %w", err)
		}
		out := make([]PlaylistMatch, 0, len(rows))
		for _, r := range rows {
			v, err := parseID(r.PlaylistID)
			if err != nil {
				return nil, err
			}
			out = append(out, PlaylistMatch{Playlist: v, Title: r.Title, Revision: r.Revision})
		}
		return out, nil
	}
}
