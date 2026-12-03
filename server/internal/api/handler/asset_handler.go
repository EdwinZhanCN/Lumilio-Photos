package handler

import (
	"errors"
	"time"

	"server/internal/api"
	"server/internal/assets"
	"server/internal/auth"
	"server/internal/catalog/catalogtx"
	"server/internal/catalog/repo"
	"server/internal/foundation/memory"
	"server/internal/ingest/upload"
	"server/internal/storage"
	roelocations "server/internal/storage/locations"

	"github.com/gin-gonic/gin"
)

// AssetHandler handles HTTP requests for asset management
type AssetHandler struct {
	assetService     assets.Service
	authService      *auth.Service
	queries          *repo.Queries
	reader           *catalogtx.Reader
	writer           *catalogtx.Writer
	repoManager      storage.RepositoryManager
	stagingManager   storage.StagingManager
	files            *storage.RepositoryFSFactory
	locationResolver *roelocations.Resolver
	memoryMonitor    *memory.MemoryMonitor
	sessionManager   *upload.SessionManager
	chunkMerger      *upload.ChunkMerger
	uploadLimiter    chan struct{}
}

// NewAssetHandler creates a new AssetHandler instance
func NewAssetHandler(
	assetService assets.Service,
	authService *auth.Service,
	queries *repo.Queries,
	writer *catalogtx.Writer,
	reader *catalogtx.Reader,
	repoManager storage.RepositoryManager,
	stagingManager storage.StagingManager,
	files *storage.RepositoryFSFactory,
) *AssetHandler {
	memoryMonitor := memory.NewMemoryMonitor()
	sessionManager := upload.NewSessionManager(30*time.Minute, queries, files)
	chunkMerger := upload.NewChunkMerger(stagingManager)
	// Increased limit to 32 to support HTTP/2 multiplexing for chunked uploads
	uploadLimiter := make(chan struct{}, 32)

	handler := &AssetHandler{
		assetService:   assetService,
		authService:    authService,
		queries:        queries,
		writer:         writer,
		reader:         reader,
		repoManager:    repoManager,
		stagingManager: stagingManager,
		files:          files,
		memoryMonitor:  memoryMonitor,
		sessionManager: sessionManager,
		chunkMerger:    chunkMerger,
		uploadLimiter:  uploadLimiter,
	}

	return handler
}

// SetLocationResolver installs the single execution-time Asset-to-Location
// resolver shared by media serving, exports, and background processing.
func (h *AssetHandler) SetLocationResolver(resolver *roelocations.Resolver) {
	if h != nil {
		h.locationResolver = resolver
	}
}

// respondRepositoryError maps a resolveUploadRepository failure onto its HTTP response.
func (h *AssetHandler) respondRepositoryError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, errInvalidRepositoryID):
		api.WriteProblem(c, api.BadRequest(err))
	case errors.Is(err, errRepositoryNotFound):
		api.WriteProblem(c, api.NotFound(err))
	case writeUploadAdmissionError(c, err):
	default:
		api.WriteProblem(c, api.BadRequest(err))
	}
}

// stringPtr returns a pointer to a string
func stringPtr(s string) *string {
	return &s
}
