package handler

import (
	"context"
	"fmt"
	"log"

	"server/internal/catalog/catalogtx"
	"server/internal/catalog/dbtypes"
	"server/internal/catalog/repo"
	"server/internal/service"
	"server/internal/work/pipeline"
)

func bioClipRuntimeAvailable(ctx context.Context, settingsService service.SettingsService, lumenService service.LumenService) (bool, error) {
	if settingsService == nil {
		return false, nil
	}
	mlConfig, err := settingsService.GetEffectiveMLConfig(ctx)
	if err != nil {
		return false, fmt.Errorf("load ML settings: %w", err)
	}
	if !mlConfig.BioCLIPEnabled || lumenService == nil {
		return false, nil
	}
	return service.IsIndexingTaskRuntimeAvailable(lumenService, service.AssetIndexingTaskBioCLIP), nil
}

func shouldQueueBioClipForAlbumAsset(album repo.Album, asset repo.Asset) bool {
	return album.AlbumType == repo.AlbumTypeBio && asset.Type == string(dbtypes.AssetTypePhoto)
}

func enqueueBioClipForAddedAlbumAsset(ctx context.Context, writer *catalogtx.Writer, settingsService service.SettingsService, runtimeChecker service.LumenService, album repo.Album, asset repo.Asset) {
	if !shouldQueueBioClipForAlbumAsset(album, asset) || writer == nil {
		return
	}
	available, err := bioClipRuntimeAvailable(ctx, settingsService, runtimeChecker)
	if err != nil {
		log.Printf("Failed to check BioCLIP availability for album %d asset %s: %v", album.AlbumID, asset.AssetID.String(), err)
		return
	}
	if !available {
		return
	}
	if _, err := pipeline.RequestEnrichForAssets(ctx, writer, []repo.Asset{asset}); err != nil {
		log.Printf("Failed to queue BioCLIP for album %d asset %s: %v", album.AlbumID, asset.AssetID.String(), err)
	}
}

func enqueueMissingBioClipForAlbum(ctx context.Context, queries *repo.Queries, writer *catalogtx.Writer, settingsService service.SettingsService, runtimeChecker service.LumenService, album repo.Album) {
	if album.AlbumType != repo.AlbumTypeBio || queries == nil || writer == nil {
		return
	}
	available, err := bioClipRuntimeAvailable(ctx, settingsService, runtimeChecker)
	if err != nil || !available {
		return
	}
	assets, err := queries.ListBioAlbumAssetsMissingSpeciesPredictions(ctx, album.AlbumID)
	if err != nil {
		log.Printf("Failed to list BioCLIP candidates for album %d: %v", album.AlbumID, err)
		return
	}
	if _, err := pipeline.RequestEnrichForAssets(ctx, writer, assets); err != nil {
		log.Printf("Failed to queue BioCLIP for album %d: %v", album.AlbumID, err)
	}
}
