package http

import (
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/httpapi/dto"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/music"
	"lumilio.dev/server/internal/music/ops"
)

// The answers, as the old converters built them (legacy: api/music/convert.go).

type dtoTrack = dto.MusicTrackDTO

// optID is a nullable identifier field: absent for the zero id.
func optID(v id.ID) *string {
	if v.IsZero() {
		return nil
	}
	s := v.String()
	return &s
}

func optText(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func creditDTO(c music.Credit) dto.MusicCreditDTO {
	return dto.MusicCreditDTO{ArtistID: c.Artist.String(), DisplayName: c.DisplayName, Position: c.Position, Role: c.Role}
}

// trackDTO is a track; its credits and overrides are left out when there are
// none (legacy: convert.go:11-37, omitempty).
func trackDTO(t music.Track) dto.MusicTrackDTO {
	out := dto.MusicTrackDTO{
		TrackID: t.ID.String(), OwnerID: int32(t.Owner), Designation: string(t.Designation), AlbumID: optID(t.Album),
		Title: t.Title, AlbumTitle: t.AlbumTitle, ArtistName: t.ArtistName, AlbumArtistName: t.AlbumArtistName,
		Genre: t.Genre, ReleaseDate: t.ReleaseDate, ReleasePrecision: t.ReleasePrecision, Edition: t.Edition,
		ReleaseIdentifier: t.ReleaseIdentifier, DiscNumber: t.DiscNumber, DiscTotal: t.DiscTotal,
		TrackNumber: t.TrackNumber, TrackTotal: t.TrackTotal, Compilation: t.Compilation,
		ExtractedSourceRevision: t.ExtractedSourceRevision, Revision: t.Revision, OriginalFilename: t.OriginalFilename,
		MimeType: t.MimeType, Duration: t.Duration, LifecycleState: t.Lifecycle, Liked: t.Liked, Rating: t.Rating,
	}
	if t.TakenAt != nil {
		v := t.TakenAt.UTC()
		out.TakenAt = &v
	}
	if len(t.Artists) > 0 {
		out.Artists = make(httpapi.List[dto.MusicCreditDTO], 0, len(t.Artists))
		for _, c := range t.Artists {
			out.Artists = append(out.Artists, creditDTO(c))
		}
	}
	if len(t.Overrides) > 0 {
		out.Overrides = make(httpapi.List[dto.MusicOverrideDTO], 0, len(t.Overrides))
		for _, o := range t.Overrides {
			out.Overrides = append(out.Overrides, dto.MusicOverrideDTO{Field: o.Field, Value: o.Value, Present: o.Present})
		}
	}
	return out
}

// albumDTO is an album; its credits and tracks are left out when there are
// none (legacy: convert.go:39-56, omitempty). Cover is the explicit cover or
// the derived one the operations gave it.
func albumDTO(al music.Album) MusicAlbumDTO {
	out := MusicAlbumDTO{
		AlbumID: al.ID.String(), OwnerID: int32(al.Owner), Title: al.Title, ReleaseDate: al.ReleaseDate,
		ReleasePrecision: al.ReleasePrecision, Edition: al.Edition, Favorite: al.Favorite,
		ReleaseIdentifier: al.ReleaseIdentifier, Revision: al.Revision, TrackCount: al.TrackCount, CoverAssetID: optID(al.Cover),
	}
	if len(al.Artists) > 0 {
		out.Artists = make(httpapi.List[dto.MusicCreditDTO], 0, len(al.Artists))
		for _, c := range al.Artists {
			out.Artists = append(out.Artists, creditDTO(c))
		}
	}
	if len(al.Tracks) > 0 {
		out.Tracks = make(httpapi.List[dto.MusicTrackDTO], 0, len(al.Tracks))
		for _, t := range al.Tracks {
			out.Tracks = append(out.Tracks, trackDTO(t))
		}
	}
	return out
}

func artistDTO(a music.Artist) MusicArtistDTO {
	return MusicArtistDTO{
		Favorite: a.Favorite, ArtistID: a.ID.String(), OwnerID: int32(a.Owner), DisplayName: a.DisplayName,
		Revision: a.Revision, TrackCount: a.TrackCount, AlbumCount: a.AlbumCount,
	}
}

// playlistDTO is a playlist; no derived cover is an absent cover_asset_id
// (legacy: convert.go:66-71, the empty text of the old query, omitempty).
func playlistDTO(p ops.Playlist) MusicPlaylistDTO {
	cover := ""
	if !p.Cover.IsZero() {
		cover = p.Cover.String()
	}
	return MusicPlaylistDTO{
		PlaylistID: p.ID.String(), OwnerID: int32(p.Owner), Title: p.Title, Description: p.Description,
		Revision: p.Revision, EntryCount: p.EntryCount, CoverAssetID: cover,
		DurationSeconds: p.Duration, UpdatedAt: p.UpdatedAt.UTC(),
	}
}

func entryDTO(e music.PlaylistEntry) MusicPlaylistEntryDTO {
	out := MusicPlaylistEntryDTO{
		EntryID: e.ID, PlaylistID: e.Playlist.String(), TrackID: optID(e.Track), SavedTitle: e.SavedTitle,
		Position: e.Position, IdempotencyKey: e.IdempotencyKey, Available: e.Available,
	}
	if e.TrackValue != nil {
		t := trackDTO(*e.TrackValue)
		out.Track = &t
	}
	return out
}

func playbackEntryDTO(e music.PlaybackEntry) MusicPlaybackEntryDTO {
	return MusicPlaybackEntryDTO{
		EntryID: e.ID, Sequence: e.Sequence, TrackID: optID(e.Track), SourceEntryID: optText(e.SourceEntry),
		SavedTitle: e.SavedTitle, Available: e.Available, TrackTitle: e.TrackTitle, TrackArtist: e.TrackArtist,
		TrackAlbum: e.TrackAlbum, MimeType: e.MimeType, Duration: e.Duration,
	}
}
