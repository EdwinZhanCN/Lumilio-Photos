package dto

import (
	"time"

	"lumilio.dev/server/internal/httpapi"
)

// SuccessResponse is the body of an operation that reports only that it
// succeeded (legacy: server/internal/api/httpx/response.go:3-7).
type SuccessResponse struct {
	Message string `json:"message" example:"Operation completed successfully"`
}

// MusicCreditDTO is an ordered artist credit attached to a track or album
// (legacy: server/internal/api/music/types.go:225-231).
type MusicCreditDTO struct {
	ArtistID    string `json:"artist_id" format:"uuid"`
	DisplayName string `json:"display_name"`
	Position    int64  `json:"position"`
	Role        string `json:"role"`
}

// MusicOverrideDTO is one user override of a track's extracted field
// (legacy: server/internal/api/music/types.go:233-237).
type MusicOverrideDTO struct {
	Field   string  `json:"field"`
	Value   *string `json:"value,omitempty"`
	Present bool    `json:"present"`
}

// MusicTrackDTO is one music track (legacy:
// server/internal/api/music/types.go:239-268).
type MusicTrackDTO struct {
	Rating                  *int64                         `json:"rating,omitempty"`
	TrackID                 string                         `json:"track_id" format:"uuid"`
	OwnerID                 int32                          `json:"owner_id"`
	Designation             string                         `json:"designation" enum:"music,other"`
	AlbumID                 *string                        `json:"album_id,omitempty" format:"uuid"`
	Title                   string                         `json:"title"`
	AlbumTitle              string                         `json:"album_title"`
	ArtistName              string                         `json:"artist_name"`
	AlbumArtistName         string                         `json:"album_artist_name"`
	Genre                   string                         `json:"genre"`
	ReleaseDate             *string                        `json:"release_date,omitempty"`
	ReleasePrecision        string                         `json:"release_precision" enum:"unknown,year,month,day"`
	Edition                 string                         `json:"edition"`
	ReleaseIdentifier       string                         `json:"release_identifier"`
	DiscNumber              *int64                         `json:"disc_number,omitempty"`
	DiscTotal               *int64                         `json:"disc_total,omitempty"`
	TrackNumber             *int64                         `json:"track_number,omitempty"`
	TrackTotal              *int64                         `json:"track_total,omitempty"`
	Compilation             bool                           `json:"compilation"`
	ExtractedSourceRevision int64                          `json:"extracted_source_revision"`
	Revision                int64                          `json:"revision"`
	OriginalFilename        string                         `json:"original_filename"`
	MimeType                string                         `json:"mime_type"`
	Duration                *float64                       `json:"duration,omitempty"`
	TakenAt                 *time.Time                     `json:"taken_at,omitempty"`
	LifecycleState          string                         `json:"lifecycle_state" enum:"active,missing,trashed"`
	Liked                   bool                           `json:"liked"`
	Artists                 httpapi.List[MusicCreditDTO]   `json:"artists,omitempty"`
	Overrides               httpapi.List[MusicOverrideDTO] `json:"overrides,omitempty"`
}

// CreateShareLinkResponseDTO is a created share link with its token, shown
// once (legacy: server/internal/api/sharing/types.go:128-131). The old struct
// embedded ShareLinkDTO, a schema of the share unit alone, after which huma
// listed token first; its fields are written out here (legacy:
// server/internal/api/sharing/types.go:87-103), token first, so the schema
// and its required order are the old ones.
type CreateShareLinkResponseDTO struct {
	Token            string     `json:"token" example:"7yQhF3z9k2mN8pXeR5tVwL1sJ4bC6dA0"`
	ShareID          string     `json:"share_id" example:"550e8400-e29b-41d4-a716-446655440000"`
	Title            string     `json:"title"`
	Description      *string    `json:"description,omitempty"`
	SourceKind       string     `json:"source_kind" enum:"asset_snapshot,album,person,utility_query,pin"`
	SourceRef        *string    `json:"source_ref,omitempty"`
	AssetCount       int        `json:"asset_count"`
	AllowDownload    bool       `json:"allow_download"`
	IncludeOriginals bool       `json:"include_originals"`
	Status           string     `json:"status" enum:"active,revoked"`
	ExpiresAt        time.Time  `json:"expires_at"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
	RevokedAt        *time.Time `json:"revoked_at,omitempty"`
	LastViewedAt     *time.Time `json:"last_viewed_at,omitempty"`
	ViewCount        int64      `json:"view_count"`
	PasswordSet      bool       `json:"password_set" doc:"Whether the link asks for a password"`
}

// StorageAssessmentDTO is the Server's read-only review of one create target
// (legacy: server/internal/api/storage/types.go:241-264).
type StorageAssessmentDTO struct {
	Token               string `json:"token" example:"v1.0123456789abcdef"`
	Intent              string `json:"intent" enum:"create_repository,setup_primary,open_repository" example:"create_repository"`
	StorageLocationID   string `json:"storage_location_id" example:"550e8400-e29b-41d4-a716-446655440000"`
	StorageLocationKind string `json:"storage_location_kind" enum:"default,external" example:"external"`
	DirectoryName       string `json:"directory_name" example:"family-photos"`
	// Support is supported, unsupported, or unknown; Problem names the typed
	// refusal when Support is not supported or the target needs materialization.
	Support string `json:"support" enum:"supported,unsupported,unknown" example:"supported"`
	Problem string `json:"problem,omitempty" example:"storage/unsupported-filesystem"`
	// Risks are the acknowledgements the create command will require.
	Risks httpapi.List[string] `json:"risks" example:"removable_storage,non_default_location"`
	// CanCreate reports whether the target is reviewable for creation: an
	// absent or empty target with no Repository marker on supported storage.
	CanCreate bool `json:"can_create"`
	// ExistingRepositoryID is the identity of a valid .lumiliorepo already at the target, if any.
	ExistingRepositoryID string `json:"existing_repository_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	// MarkerState is the typed reading of the target's Repository marker.
	MarkerState string `json:"marker_state" enum:"valid,absent,permission_denied,unknown,corrupt,unsupported_version" example:"absent"`
}

// RepositoryDTO is one registered Repository (legacy:
// server/internal/api/storage/types.go:266-279).
type RepositoryDTO struct {
	ID                string                  `json:"id" example:"550e8400-e29b-41d4-a716-446655440000"`
	Name              string                  `json:"name" example:"Family Photos"`
	Path              string                  `json:"path" example:"/data/storage/Family Photos"`
	Role              string                  `json:"role" example:"regular"`
	IsPrimary         bool                    `json:"is_primary" example:"false"`
	StorageLocationID string                  `json:"storage_location_id" example:"550e8400-e29b-41d4-a716-446655440000"`
	Reachability      string                  `json:"reachability" example:"active"`
	Activity          string                  `json:"activity" example:"idle"`
	DefaultOwnerID    *int32                  `json:"default_owner_id,omitempty"`
	StorageStrategy   string                  `json:"storage_strategy" example:"date"`
	LocalSettings     RepositoryLocalSettings `json:"local_settings"`
}

// RepositoryLocalSettings are a Repository's local settings (legacy:
// server/internal/api/storage/types.go:281-284).
type RepositoryLocalSettings struct {
	HandleDuplicateFilenames string `json:"handle_duplicate_filenames" example:"uuid"`
}

// CreateRepositoryResponseDTO returns the created Repository and the risks
// the administrator acknowledged to place it there (legacy:
// server/internal/api/storage/types.go:343-350).
type CreateRepositoryResponseDTO struct {
	Repository RepositoryDTO `json:"repository"`
	// AcknowledgedRisks are the risk codes the administrator acknowledged for
	// this placement; empty when the target carried none.
	AcknowledgedRisks httpapi.List[string] `json:"acknowledged_risks,omitempty" example:"removable_storage"`
}
