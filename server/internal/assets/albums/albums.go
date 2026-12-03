package albums

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"time"

	"server/internal/assets"
	"server/internal/catalog/catalogtx"
	"server/internal/catalog/dbtypes"
	"server/internal/catalog/repo"
	"server/internal/foundation/settings"
	"server/internal/lumen"
	"server/internal/media/assetmeta"
	"server/internal/search/indexing"
	"server/internal/species"
	"server/internal/work/pipeline"

	"github.com/google/uuid"
)

var (
	// ErrNotBioAlbum refuses a BioCLIP rebuild of an album that is not a bio
	// album.
	ErrNotBioAlbum = errors.New("album is not a bio album")
	// ErrBioCLIPUnavailable refuses a BioCLIP rebuild while BioCLIP is
	// disabled, no Lumen node offers it, or no catalog writer is configured.
	ErrBioCLIPUnavailable = errors.New("bioclip is unavailable")
)

// MLSettings reads the effective ML configuration; [system.SettingsService]
// implements it.
type MLSettings interface {
	GetEffectiveMLConfig(ctx context.Context) (settings.ML, error)
}

// Album is an album as its owner sees it.
type Album struct {
	ID           int32
	UserID       int32
	Name         string
	Description  *string
	CoverAssetID uuid.NullUUID
	// Type is [repo.AlbumTypeDefault] or [repo.AlbumTypeBio].
	Type      string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Summary is an album with its asset count and the Asset its cover
// shows: the chosen cover, or one of its Assets.
type Summary struct {
	Album
	AssetCount          int64
	DisplayCoverAssetID *string
}

// Membership is an album an Asset belongs to, with the Asset's place
// in it.
type Membership struct {
	Album
	Position  int32
	AddedTime *time.Time
}

// Member is an Asset of an album, with its place in it.
type Member struct {
	Asset     assets.Asset
	Position  int32
	AddedTime *time.Time
}

// NewAlbum describes the album to create. A nil Type is the default type.
type NewAlbum struct {
	UserID       int32
	Name         string
	Description  *string
	Type         *string
	CoverAssetID uuid.NullUUID
}

// Changes are the fields an update sets; a nil field keeps its value.
type Changes struct {
	Name         *string
	Description  *string
	Type         *string
	CoverAssetID *uuid.UUID
}

// Service manages albums and their membership. A bio album keeps the
// species predictions of its photos: a photo that joins one is queued for
// BioCLIP when BioCLIP is available, and a photo that leaves every bio album
// loses its predictions in the same transaction.
type Service interface {
	GetAlbum(ctx context.Context, id int32) (Album, error)
	CreateAlbum(ctx context.Context, album NewAlbum) (Summary, error)
	// GetAlbumSummary reads an album, counting only the Assets of one
	// repository when repositoryID is valid.
	GetAlbumSummary(ctx context.Context, id int32, repositoryID uuid.NullUUID) (Summary, error)
	// ListAlbums returns a page of a user's albums and their total.
	ListAlbums(ctx context.Context, userID int32, repositoryID uuid.NullUUID, limit, offset int64) ([]Summary, int64, error)
	// UpdateAlbum applies changes to album. Leaving the bio type clears the
	// predictions of photos in no other bio album; becoming a bio album
	// queues its photos that have none.
	UpdateAlbum(ctx context.Context, album Album, changes Changes) (Summary, error)
	DeleteAlbum(ctx context.Context, album Album) error
	GetAlbumAssets(ctx context.Context, albumID int32, repositoryID uuid.NullUUID) ([]Member, error)
	// AddAssetToAlbum adds an Asset at position; a photo joining a bio album
	// is queued for BioCLIP.
	AddAssetToAlbum(ctx context.Context, album Album, assetID uuid.UUID, position int64) error
	RemoveAssetFromAlbum(ctx context.Context, album Album, assetID uuid.UUID) error
	MoveAssetInAlbum(ctx context.Context, albumID int32, assetID uuid.UUID, position int64) error
	// RebuildBioClip queues BioCLIP for the photos of a bio album that have no
	// species prediction and returns how many it queued.
	RebuildBioClip(ctx context.Context, album Album) (int, error)
	GetAssetAlbums(ctx context.Context, assetID uuid.UUID) ([]Membership, error)
}

type service struct {
	queries  *repo.Queries
	writer   *catalogtx.Writer
	settings MLSettings
	lumen    lumen.Service
}

// New builds the album service. Without ml or runtime, BioCLIP
// is unavailable.
func New(queries *repo.Queries, writer *catalogtx.Writer, ml MLSettings, runtime lumen.Service) Service {
	return &service{queries: queries, writer: writer, settings: ml, lumen: runtime}
}

func (s *service) GetAlbum(ctx context.Context, id int32) (Album, error) {
	album, err := s.queries.GetAlbumByID(ctx, id)
	if err != nil {
		return Album{}, err
	}
	return toAlbum(album), nil
}

func (s *service) CreateAlbum(ctx context.Context, album NewAlbum) (Summary, error) {
	params := repo.CreateAlbumParams{
		UserID:       album.UserID,
		AlbumName:    album.Name,
		Description:  album.Description,
		AlbumType:    repo.AlbumTypeDefault,
		CoverAssetID: album.CoverAssetID,
	}
	if album.Type != nil {
		params.AlbumType = *album.Type
	}
	created, err := s.queries.CreateAlbum(ctx, params)
	if err != nil {
		return Summary{}, fmt.Errorf("create album: %w", err)
	}
	// A new album has no Assets; a failed count reports zero.
	count, _ := s.queries.GetAlbumAssetCount(ctx, created.AlbumID)
	return coveredSummary(toAlbum(created), count), nil
}

func (s *service) GetAlbumSummary(ctx context.Context, id int32, repositoryID uuid.NullUUID) (Summary, error) {
	row, err := s.queries.GetAlbumByIDScoped(ctx, repo.GetAlbumByIDScopedParams{AlbumID: id, RepositoryID: repositoryID})
	if err != nil {
		return Summary{}, err
	}
	return Summary{
		Album: toAlbum(repo.Album{
			AlbumID: row.AlbumID, UserID: row.UserID, AlbumName: row.AlbumName, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
			Description: row.Description, CoverAssetID: row.CoverAssetID, AlbumType: row.AlbumType,
		}),
		AssetCount:          row.AssetCount,
		DisplayCoverAssetID: optionalUUIDString(row.DisplayCoverAssetID),
	}, nil
}

func (s *service) ListAlbums(ctx context.Context, userID int32, repositoryID uuid.NullUUID, limit, offset int64) ([]Summary, int64, error) {
	total, err := s.queries.CountAlbumsByUserScoped(ctx, repo.CountAlbumsByUserScopedParams{UserID: userID, RepositoryID: repositoryID})
	if err != nil {
		return nil, 0, fmt.Errorf("count albums of user %d: %w", userID, err)
	}
	rows, err := s.queries.GetAlbumsByUserScoped(ctx, repo.GetAlbumsByUserScopedParams{
		UserID:       userID,
		RepositoryID: repositoryID,
		Limit:        limit,
		Offset:       offset,
	})
	if err != nil {
		return nil, 0, fmt.Errorf("list albums of user %d: %w", userID, err)
	}
	albums := make([]Summary, len(rows))
	for i, row := range rows {
		albums[i] = Summary{
			Album: toAlbum(repo.Album{
				AlbumID: row.AlbumID, UserID: row.UserID, AlbumName: row.AlbumName, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
				Description: row.Description, CoverAssetID: row.CoverAssetID, AlbumType: row.AlbumType,
			}),
			AssetCount:          row.AssetCount,
			DisplayCoverAssetID: optionalUUIDString(row.DisplayCoverAssetID),
		}
	}
	return albums, total, nil
}

func (s *service) UpdateAlbum(ctx context.Context, album Album, changes Changes) (Summary, error) {
	params := repo.UpdateAlbumParams{
		AlbumID:      album.ID,
		AlbumName:    album.Name,
		Description:  album.Description,
		CoverAssetID: album.CoverAssetID,
		AlbumType:    album.Type,
	}
	if changes.Name != nil {
		params.AlbumName = *changes.Name
	}
	if changes.Description != nil {
		params.Description = changes.Description
	}
	if changes.Type != nil {
		params.AlbumType = *changes.Type
	}
	if changes.CoverAssetID != nil {
		params.CoverAssetID = uuid.NullUUID{UUID: *changes.CoverAssetID, Valid: true}
	}
	demotedFromBio := album.Type == repo.AlbumTypeBio && params.AlbumType != repo.AlbumTypeBio
	promotedToBio := album.Type != repo.AlbumTypeBio && params.AlbumType == repo.AlbumTypeBio
	var updated repo.Album
	err := s.writer.Transact(ctx, catalogtx.OperationAlbumMutation, nil, func(tx *sql.Tx) (txErr error) {
		if updated, txErr = repo.New(tx).UpdateAlbum(ctx, params); txErr != nil || !demotedFromBio {
			return txErr
		}
		return species.DeletePredictionsLeavingBioAlbumTx(ctx, tx, params.AlbumID)
	})
	if err != nil {
		return Summary{}, fmt.Errorf("update album %d: %w", params.AlbumID, err)
	}
	if promotedToBio {
		s.enqueueMissingBioClip(ctx, updated)
	}
	count, err := s.queries.GetAlbumAssetCount(ctx, updated.AlbumID)
	if err != nil {
		log.Printf("Failed to get asset count for album %d: %v", updated.AlbumID, err)
		count = 0
	}
	return coveredSummary(toAlbum(updated), count), nil
}

func (s *service) DeleteAlbum(ctx context.Context, album Album) error {
	err := s.writer.Transact(ctx, catalogtx.OperationAlbumMutation, nil, func(tx *sql.Tx) error {
		if album.Type == repo.AlbumTypeBio {
			if err := species.DeletePredictionsLeavingBioAlbumTx(ctx, tx, album.ID); err != nil {
				return err
			}
		}
		return repo.New(tx).DeleteAlbum(ctx, album.ID)
	})
	if err != nil {
		return fmt.Errorf("delete album %d: %w", album.ID, err)
	}
	return nil
}

func (s *service) GetAlbumAssets(ctx context.Context, albumID int32, repositoryID uuid.NullUUID) ([]Member, error) {
	rows, err := s.queries.GetAlbumAssetsScoped(ctx, repo.GetAlbumAssetsScopedParams{AlbumID: albumID, RepositoryID: repositoryID})
	if err != nil {
		return nil, fmt.Errorf("list assets of album %d: %w", albumID, err)
	}
	items := make([]Member, 0, len(rows))
	for _, row := range rows {
		items = append(items, Member{
			Asset:     memberAsset(row),
			Position:  int32(row.Position),
			AddedTime: optionalTime(row.AddedTime),
		})
	}
	return items, nil
}

func (s *service) AddAssetToAlbum(ctx context.Context, album Album, assetID uuid.UUID, position int64) error {
	if err := s.queries.AddAssetToAlbum(ctx, repo.AddAssetToAlbumParams{
		AssetID:  assetID,
		AlbumID:  album.ID,
		Position: position,
	}); err != nil {
		return fmt.Errorf("add asset %s to album %d: %w", assetID, album.ID, err)
	}
	s.enqueueAddedAsset(ctx, album, assetID)
	return nil
}

func (s *service) RemoveAssetFromAlbum(ctx context.Context, album Album, assetID uuid.UUID) error {
	err := s.writer.Transact(ctx, catalogtx.OperationAlbumMutation, nil, func(tx *sql.Tx) error {
		if err := repo.New(tx).RemoveAssetFromAlbum(ctx, repo.RemoveAssetFromAlbumParams{AssetID: assetID, AlbumID: album.ID}); err != nil || album.Type != repo.AlbumTypeBio {
			return err
		}
		return species.DeletePredictionsOutsideBioAlbumsTx(ctx, tx, assetID)
	})
	if err != nil {
		return fmt.Errorf("remove asset %s from album %d: %w", assetID, album.ID, err)
	}
	return nil
}

func (s *service) MoveAssetInAlbum(ctx context.Context, albumID int32, assetID uuid.UUID, position int64) error {
	return s.queries.UpdateAssetPositionInAlbum(ctx, repo.UpdateAssetPositionInAlbumParams{AlbumID: albumID, AssetID: assetID, Position: position})
}

func (s *service) RebuildBioClip(ctx context.Context, album Album) (int, error) {
	if album.Type != repo.AlbumTypeBio {
		return 0, ErrNotBioAlbum
	}
	if s.writer == nil {
		return 0, fmt.Errorf("%w: catalog writer is not configured", ErrBioCLIPUnavailable)
	}
	available, err := s.bioClipAvailable(ctx)
	if err != nil {
		return 0, err
	}
	if !available {
		return 0, ErrBioCLIPUnavailable
	}
	candidates, err := s.queries.ListBioAlbumAssetsMissingSpeciesPredictions(ctx, album.ID)
	if err != nil {
		return 0, fmt.Errorf("list BioCLIP candidates of album %d: %w", album.ID, err)
	}
	return pipeline.RequestEnrichForAssets(ctx, s.writer, candidates)
}

func (s *service) GetAssetAlbums(ctx context.Context, assetID uuid.UUID) ([]Membership, error) {
	rows, err := s.queries.GetAssetAlbums(ctx, assetID)
	if err != nil {
		return nil, fmt.Errorf("list albums of asset %s: %w", assetID, err)
	}
	memberships := make([]Membership, 0, len(rows))
	for _, row := range rows {
		memberships = append(memberships, Membership{
			Album: toAlbum(repo.Album{
				AlbumID: row.AlbumID, UserID: row.UserID, AlbumName: row.AlbumName, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
				Description: row.Description, CoverAssetID: row.CoverAssetID, AlbumType: row.AlbumType,
			}),
			Position:  int32(row.Position),
			AddedTime: optionalTime(row.AddedTime),
		})
	}
	return memberships, nil
}

// bioClipAvailable reports whether BioCLIP is enabled and a Lumen node
// offers it.
func (s *service) bioClipAvailable(ctx context.Context) (bool, error) {
	if s.settings == nil || s.lumen == nil {
		return false, nil
	}
	mlConfig, err := s.settings.GetEffectiveMLConfig(ctx)
	if err != nil {
		return false, fmt.Errorf("load ML settings: %w", err)
	}
	return mlConfig.BioCLIPEnabled && indexing.IsTaskRuntimeAvailable(s.lumen, indexing.TaskBioCLIP), nil
}

// enqueueAddedAsset queues BioCLIP for a photo that joined a bio album. A
// failure is logged: the membership change has already succeeded.
func (s *service) enqueueAddedAsset(ctx context.Context, album Album, assetID uuid.UUID) {
	if album.Type != repo.AlbumTypeBio || s.writer == nil {
		return
	}
	asset, err := s.queries.GetAssetByIDAny(ctx, assetID)
	if err != nil {
		log.Printf("Failed to read asset %s added to album %d: %v", assetID, album.ID, err)
		return
	}
	if asset.Type != string(assetmeta.AssetTypePhoto) {
		return
	}
	available, err := s.bioClipAvailable(ctx)
	if err != nil {
		log.Printf("Failed to check BioCLIP availability for album %d asset %s: %v", album.ID, asset.AssetID.String(), err)
		return
	}
	if !available {
		return
	}
	if _, err := pipeline.RequestEnrichForAssets(ctx, s.writer, []repo.Asset{asset}); err != nil {
		log.Printf("Failed to queue BioCLIP for album %d asset %s: %v", album.ID, asset.AssetID.String(), err)
	}
}

// enqueueMissingBioClip queues BioCLIP for the photos of a new bio album that
// have no species prediction. A failure is logged: the album has already
// changed.
func (s *service) enqueueMissingBioClip(ctx context.Context, album repo.Album) {
	if album.AlbumType != repo.AlbumTypeBio || s.writer == nil {
		return
	}
	available, err := s.bioClipAvailable(ctx)
	if err != nil || !available {
		return
	}
	candidates, err := s.queries.ListBioAlbumAssetsMissingSpeciesPredictions(ctx, album.AlbumID)
	if err != nil {
		log.Printf("Failed to list BioCLIP candidates for album %d: %v", album.AlbumID, err)
		return
	}
	if _, err := pipeline.RequestEnrichForAssets(ctx, s.writer, candidates); err != nil {
		log.Printf("Failed to queue BioCLIP for album %d: %v", album.AlbumID, err)
	}
}

func toAlbum(album repo.Album) Album {
	converted := Album{
		ID:           album.AlbumID,
		UserID:       album.UserID,
		Name:         album.AlbumName,
		Description:  album.Description,
		CoverAssetID: album.CoverAssetID,
		Type:         album.AlbumType,
	}
	if album.CreatedAt.Valid {
		converted.CreatedAt = album.CreatedAt.Time
	}
	if album.UpdatedAt.Valid {
		converted.UpdatedAt = album.UpdatedAt.Time
	}
	return converted
}

// coveredSummary is album with count Assets, showing its chosen cover.
func coveredSummary(album Album, count int64) Summary {
	return Summary{Album: album, AssetCount: count, DisplayCoverAssetID: optionalUUIDString(album.CoverAssetID)}
}

// memberAsset maps an album row's Asset columns; a NULL upload time is the
// zero time and a NULL capture time nil.
func memberAsset(row repo.GetAlbumAssetsScopedRow) assets.Asset {
	var uploadTime time.Time
	if row.UploadTime.Valid {
		uploadTime = row.UploadTime.Time
	}
	return assets.Asset{
		AssetID:              row.AssetID,
		OwnerID:              row.OwnerID,
		ContentID:            row.ContentID,
		Type:                 row.Type,
		OriginalFilename:     row.OriginalFilename,
		MimeType:             row.MimeType,
		Width:                row.Width,
		Height:               row.Height,
		Duration:             row.Duration,
		UploadTime:           uploadTime,
		TakenTime:            optionalTime(row.TakenTime),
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

func optionalTime(value dbtypes.Timestamp) *time.Time {
	if !value.Valid {
		return nil
	}
	return &value.Time
}

// optionalUUIDString reads a UUID the catalog computed, in any of the forms
// SQLite returns it, as its text; nil or the nil UUID is no UUID.
func optionalUUIDString(value any) *string {
	var id uuid.UUID
	switch typed := value.(type) {
	case uuid.NullUUID:
		if !typed.Valid {
			return nil
		}
		id = typed.UUID
	case uuid.UUID:
		id = typed
	case string:
		parsed, err := uuid.Parse(typed)
		if err != nil {
			return nil
		}
		id = parsed
	case []byte:
		parsed, err := uuid.ParseBytes(typed)
		if err != nil {
			return nil
		}
		id = parsed
	default:
		return nil
	}
	if id == uuid.Nil {
		return nil
	}
	text := id.String()
	return &text
}
