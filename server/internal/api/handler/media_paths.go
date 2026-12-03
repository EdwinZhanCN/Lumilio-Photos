package handler

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path"

	"server/internal/api"
	"server/internal/api/assetfiles"
	"server/internal/api/problem"
	"server/internal/catalog/repo"
	"server/internal/storage"
	"server/internal/storage/artifact"
	"server/internal/storage/locations"

	"github.com/gin-gonic/gin"
)

// assetDownloadFile is one asset AssetHandler's bulk download streams into
// its zip archive.
type assetDownloadFile struct {
	asset repo.Asset
}

// respondRepositoryResolveError maps a getRepositoryForAsset failure onto its
// HTTP response.
//
// An offline repository must not surface as a 500. "The drive is unplugged" is
// a recoverable condition the user can act on, while a 500 reads as a server
// fault and tells the UI nothing it can show. 409 is the same status the ingest
// path already returns for an offline repository, so a client has one code to
// recognize regardless of which endpoint it hit.
func respondRepositoryResolveError(c *gin.Context, err error, message string) {
	if errors.Is(err, storage.ErrRepositoryOffline) {
		api.WriteProblem(c, api.StatusProblem(http.StatusConflict, err))
		return
	}
	api.WriteProblem(c, api.Internal(err))
}

// openRepositoryArtifact opens a stored thumbnail or face crop path.
func openRepositoryArtifact(ctx context.Context, factory *storage.RepositoryFSFactory, repository repo.Repository, identity artifact.Identity) (*storage.RepositoryFS, *os.File, error) {
	repositoryPath, err := identity.Path()
	if err != nil {
		return nil, nil, err
	}
	repositoryFS, err := factory.OpenContext(ctx, repository)
	if err != nil {
		return nil, nil, err
	}
	file, err := repositoryFS.OpenPrivate(repositoryPath)
	if err != nil {
		_ = repositoryFS.Close()
		return nil, nil, err
	}
	return repositoryFS, file, nil
}

func serveRepositoryFile(c *gin.Context, repositoryFS *storage.RepositoryFS, file *os.File, filename string) {
	defer repositoryFS.Close()
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		api.WriteProblem(c, api.Internal(err))
		return
	}
	http.ServeContent(c.Writer, c.Request, filename, info.ModTime(), file)
}

// servePinnedWebMedia serves an asset's web representation through a
// representation-pinned URL (see [assetfiles.VariantQuery]). contentType picks
// the Content-Type for the variant being served.
func servePinnedWebMedia(c *gin.Context, resolver assetfiles.Resolver, asset *repo.Asset, suffix, cacheControl string, contentType func(assetfiles.Variant) string) {
	requested := assetfiles.Variant(c.Query(assetfiles.VariantQuery))
	switch requested {
	case "", assetfiles.Web, assetfiles.Original:
	default:
		api.WriteProblem(c, api.BadRequest(fmt.Errorf("unknown %s %q", assetfiles.VariantQuery, requested)))
		return
	}
	repositoryFS, file, opened, err := assetfiles.OpenVariant(c.Request.Context(), resolver, asset.AssetID, asset.ContentID, suffix, requested)
	if err != nil {
		if errors.Is(err, storage.ErrRepositoryOffline) {
			api.WriteProblem(c, problem.New(problem.AssetOffline, err))
		} else if errors.Is(err, locations.ErrAssetUnavailable) {
			api.WriteProblem(c, problem.New(problem.AssetMissing, err))
		} else if errors.Is(err, fs.ErrNotExist) {
			api.WriteProblem(c, api.NotFound(err))
		} else {
			api.WriteProblem(c, api.Internal(err))
		}
		return
	}
	if requested == "" {
		_ = file.Close()
		_ = repositoryFS.Close()
		// Path-relative (http.Redirect would root it) so an API mounted under
		// a proxy prefix still resolves; the rest of the query, such as the
		// media token, is preserved.
		query := c.Request.URL.Query()
		query.Set(assetfiles.VariantQuery, string(opened))
		c.Header("Cache-Control", "no-store")
		c.Header("Location", path.Base(c.Request.URL.Path)+"?"+query.Encode())
		c.AbortWithStatus(http.StatusTemporaryRedirect)
		return
	}
	c.Header("Cache-Control", cacheControl)
	c.Header("Content-Type", contentType(opened))
	c.Header("Accept-Ranges", "bytes")
	serveRepositoryFile(c, repositoryFS, file, asset.OriginalFilename)
}
