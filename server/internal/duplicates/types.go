package duplicates

import (
	"time"

	"server/internal/catalog/dbtypes"
	"server/internal/catalog/repo"
	"server/internal/media/assetmeta"

	"github.com/google/uuid"
)

// Group is one duplicate group: a connected component of Assets that share
// an exact content hash or a near perceptual hash.
type Group struct {
	GroupID      uuid.UUID
	RepositoryID uuid.UUID
	// Method is one of the DuplicateMethod… values.
	Method string
	// Status is one of the DuplicateStatus… values.
	Status     string
	AssetCount int64
	// TotalSize is the members' combined file size in bytes.
	TotalSize int64
	// RecommendedKeeperAssetID is nil when detection recommended none.
	RecommendedKeeperAssetID *uuid.UUID
	// KeeperAssetID is nil until a merge chooses the keeper.
	KeeperAssetID    *uuid.UUID
	DetectionVersion string
	// DetectedAt is the zero time when the catalog has none.
	DetectedAt time.Time
	// ResolvedAt is nil while the group is pending.
	ResolvedAt *time.Time
}

// Member is one Asset's place in a [Group].
type Member struct {
	AssetID uuid.UUID
	// Role is one of the DuplicateRole… values.
	Role     string
	FileSize int64
}

// Edge is the evidence that joins two members of a [Group].
type Edge struct {
	AssetIDA uuid.UUID
	AssetIDB uuid.UUID
	// Method is [DuplicateMethodExact] or [DuplicateMethodPHash].
	Method string
	// Distance is the perceptual-hash Hamming distance; 0 for exact.
	Distance   float64
	Confidence float64
}

// Asset is a group member's Asset as [Service.MemberAssets] answers it. It
// has exactly the fields of the assets capability's Asset, which
// `duplicates` does not import, so transport converts it and renders the
// Asset wall's shape.
type Asset struct {
	AssetID          uuid.UUID
	OwnerID          *int32
	ContentID        uuid.UUID
	Type             string
	OriginalFilename string
	MimeType         string
	Width            *int64
	Height           *int64
	Duration         *float64
	// UploadTime is the zero time when the catalog has none.
	UploadTime time.Time
	// TakenTime is nil when the capture time is unknown.
	TakenTime            *time.Time
	CaptureOffsetMinutes *int64
	GPSLatitude          *float64
	GPSLongitude         *float64
	Rating               *int64
	Liked                bool
	LifecycleState       string
	SpecificMetadata     assetmeta.SpecificMetadata
	// Status is the stored processing status document.
	Status dbtypes.JSON
}

func toGroup(row repo.DuplicateGroup) Group {
	return Group{
		GroupID:                  row.GroupID,
		RepositoryID:             row.RepositoryID,
		Method:                   row.Method,
		Status:                   row.Status,
		AssetCount:               row.AssetCount,
		TotalSize:                row.TotalSize,
		RecommendedKeeperAssetID: nullUUIDPointer(row.RecommendedKeeperAssetID),
		KeeperAssetID:            nullUUIDPointer(row.KeeperAssetID),
		DetectionVersion:         row.DetectionVersion,
		DetectedAt:               timestamptzOrZero(row.DetectedAt),
		ResolvedAt:               timePointer(row.ResolvedAt),
	}
}

func toMember(row repo.DuplicateGroupAsset) Member {
	return Member{AssetID: row.AssetID, Role: row.Role, FileSize: row.FileSize}
}

// toMembers maps rows in order; nil stays nil.
func toMembers(rows []repo.DuplicateGroupAsset) []Member {
	if rows == nil {
		return nil
	}
	out := make([]Member, len(rows))
	for i, row := range rows {
		out[i] = toMember(row)
	}
	return out
}

// toEdges maps rows in order; nil stays nil.
func toEdges(rows []repo.DuplicateGroupEdge) []Edge {
	if rows == nil {
		return nil
	}
	out := make([]Edge, len(rows))
	for i, row := range rows {
		out[i] = Edge{
			AssetIDA:   row.AssetIDA,
			AssetIDB:   row.AssetIDB,
			Method:     row.Method,
			Distance:   row.Distance,
			Confidence: row.Confidence,
		}
	}
	return out
}

func toAsset(row repo.Asset) Asset {
	return Asset{
		AssetID:              row.AssetID,
		OwnerID:              row.OwnerID,
		ContentID:            row.ContentID,
		Type:                 row.Type,
		OriginalFilename:     row.OriginalFilename,
		MimeType:             row.MimeType,
		Width:                row.Width,
		Height:               row.Height,
		Duration:             row.Duration,
		UploadTime:           timestamptzOrZero(row.UploadTime),
		TakenTime:            timePointer(row.TakenTime),
		CaptureOffsetMinutes: row.CaptureOffsetMinutes,
		GPSLatitude:          row.GpsLatitude,
		GPSLongitude:         row.GpsLongitude,
		Rating:               row.Rating,
		Liked:                row.Liked,
		LifecycleState:       row.LifecycleState,
		SpecificMetadata:     row.SpecificMetadata,
		Status:               row.Status,
	}
}

func nullUUIDPointer(value uuid.NullUUID) *uuid.UUID {
	if !value.Valid {
		return nil
	}
	id := value.UUID
	return &id
}

func timePointer(value dbtypes.Timestamp) *time.Time {
	if !value.Valid {
		return nil
	}
	t := value.Time
	return &t
}
