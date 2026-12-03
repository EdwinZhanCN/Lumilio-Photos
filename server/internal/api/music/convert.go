package music

import (
	"server/internal/api/dto"
	"server/internal/music"
)

func toCreditDTO(credit music.Credit) dto.MusicCreditDTO {
	return dto.MusicCreditDTO{ArtistID: credit.ArtistID.String(), DisplayName: credit.DisplayName, Position: credit.Position, Role: credit.Role}
}

func toTrackDTO(track music.Track) dto.MusicTrackDTO {
	result := dto.MusicTrackDTO{
		TrackID: track.TrackID.String(), OwnerID: track.OwnerID, Designation: track.Designation,
		Title: track.Title, AlbumTitle: track.AlbumTitle, ArtistName: track.ArtistName,
		AlbumArtistName: track.AlbumArtistName, Genre: track.Genre, ReleaseDate: track.ReleaseDate,
		ReleasePrecision: track.ReleasePrecision, Edition: track.Edition, ReleaseIdentifier: track.ReleaseIdentifier,
		DiscNumber: track.DiscNumber, DiscTotal: track.DiscTotal, TrackNumber: track.TrackNumber,
		TrackTotal: track.TrackTotal, Compilation: track.Compilation, ExtractedSourceRevision: track.ExtractedSourceRevision,
		Revision: track.Revision, OriginalFilename: track.OriginalFilename, MimeType: track.MimeType,
		Duration: track.Duration, TakenAt: track.TakenAt, LifecycleState: track.LifecycleState, Liked: track.Liked, Rating: track.Rating,
	}
	if track.AlbumID != nil {
		value := track.AlbumID.String()
		result.AlbumID = &value
	}
	if len(track.Artists) > 0 {
		result.Artists = make([]dto.MusicCreditDTO, 0, len(track.Artists))
		for _, credit := range track.Artists {
			result.Artists = append(result.Artists, toCreditDTO(credit))
		}
	}
	if len(track.Overrides) > 0 {
		result.Overrides = make([]dto.MusicOverrideDTO, 0, len(track.Overrides))
		for _, override := range track.Overrides {
			result.Overrides = append(result.Overrides, dto.MusicOverrideDTO{Field: override.Field, Value: override.Value, Present: override.Present})
		}
	}
	return result
}

func toAlbumDTO(album music.Album) MusicAlbumDTO {
	result := MusicAlbumDTO{
		AlbumID: album.AlbumID.String(), OwnerID: album.OwnerID, Title: album.Title,
		ReleaseDate: album.ReleaseDate, ReleasePrecision: album.ReleasePrecision, Edition: album.Edition,
		Favorite: album.Favorite, ReleaseIdentifier: album.ReleaseIdentifier, Revision: album.Revision, TrackCount: album.TrackCount,
	}
	if album.CoverAssetID != nil {
		value := album.CoverAssetID.String()
		result.CoverAssetID = &value
	}
	for _, credit := range album.Artists {
		result.Artists = append(result.Artists, toCreditDTO(credit))
	}
	for _, track := range album.Tracks {
		result.Tracks = append(result.Tracks, toTrackDTO(track))
	}
	return result
}

func toArtistDTO(artist music.Artist) MusicArtistDTO {
	return MusicArtistDTO{
		Favorite: artist.Favorite, ArtistID: artist.ArtistID.String(), OwnerID: artist.OwnerID, DisplayName: artist.DisplayName,
		Revision: artist.Revision, TrackCount: artist.TrackCount, AlbumCount: artist.AlbumCount,
	}
}

func toPlaylistDTO(playlist music.Playlist) MusicPlaylistDTO {
	return MusicPlaylistDTO{
		PlaylistID: playlist.PlaylistID.String(), OwnerID: playlist.OwnerID, Title: playlist.Title, Description: playlist.Description,
		Revision: playlist.Revision, EntryCount: playlist.EntryCount, CoverAssetID: playlist.CoverAssetID,
	}
}

func toPlaylistEntryDTO(entry music.PlaylistEntry) MusicPlaylistEntryDTO {
	result := MusicPlaylistEntryDTO{
		EntryID: entry.EntryID, PlaylistID: entry.PlaylistID.String(), SavedTitle: entry.SavedTitle, Position: entry.Position,
		IdempotencyKey: entry.IdempotencyKey, Available: entry.Available,
	}
	if entry.TrackID != nil {
		value := entry.TrackID.String()
		result.TrackID = &value
	}
	if entry.Track != nil {
		track := toTrackDTO(*entry.Track)
		result.Track = &track
	}
	return result
}
