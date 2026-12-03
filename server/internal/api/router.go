package api

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"runtime/debug"
	"strings"
	"time"

	"server/config"
	"server/internal/api/httporigin"
	"server/internal/api/problem"
	"server/internal/foundation/version"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

// AssetControllerInterface defines the interface for asset controllers
type AssetControllerInterface interface {
	// Legacy asset operations
	UploadAsset(c *gin.Context)
	GetAsset(c *gin.Context)
	GetAssetExif(c *gin.Context)
	GetAssetSidecar(c *gin.Context)
	UpdateAssetSidecar(c *gin.Context)
	GetOriginalFile(c *gin.Context)
	ExportAsset(c *gin.Context) // GET /assets/:id/export - Re-encode original to jpeg/png/webp/avif
	DownloadAssets(c *gin.Context)
	GetWebVideo(c *gin.Context)
	GetWebAudio(c *gin.Context)
	UpdateAsset(c *gin.Context)
	PreviewAssetDelete(c *gin.Context)
	GetAssetAvailability(c *gin.Context)
	TrashAssets(c *gin.Context)
	RestoreAssets(c *gin.Context)
	DeleteAssetsPermanently(c *gin.Context)
	RemoveMissingAssets(c *gin.Context)
	EmptyAssetTrash(c *gin.Context)
	GetTrashHolds(c *gin.Context)        // GET /assets/trash-holds - Held inherited Trash in the caller's scope
	AcceptTrashRetention(c *gin.Context) // POST /assets/accept-retention - Release holds so ordinary retention applies
	DeleteAsset(c *gin.Context)
	RestoreAsset(c *gin.Context)
	PrecheckUpload(c *gin.Context)
	BatchUploadAssets(c *gin.Context)
	CreateUploadSession(c *gin.Context)
	GetUploadConfig(c *gin.Context)
	GetUploadProgress(c *gin.Context)
	GetUploadOperationStatus(c *gin.Context)
	StreamUploadOperationStatus(c *gin.Context)
	AddAssetToAlbum(c *gin.Context)
	GetAssetTypes(c *gin.Context)
	GetAssetThumbnail(c *gin.Context)

	// New filtering and search operations
	QueryAssets(c *gin.Context)          // POST /assets/list - Unified asset listing, filtering, and search
	QueryAssetTimeline(c *gin.Context)   // POST /assets/timeline - Monthly timeline buckets and offsets
	SearchAssets(c *gin.Context)         // POST /assets/search - Sectioned search with top results and fallback results
	SearchAssetsByImage(c *gin.Context)  // POST /assets/search/by-image - Visual search from an uploaded image
	GetIndexingStats(c *gin.Context)     // GET /assets/indexing/stats - Index coverage and queue status
	RebuildAssetIndexes(c *gin.Context)  // POST /assets/indexing/rebuild - Queue reindex backfill for existing assets
	GetAssetIndexRebuild(c *gin.Context) // GET /assets/indexing/rebuild/:receipt_id - Rebuild receipt state
	GetFilterOptions(c *gin.Context)     // GET /assets/filter-options - Get available filter options
	GetFeaturedAssets(c *gin.Context)    // GET /assets/featured - Curated featured photos for home/gallery
	GetPhotoMapPoints(c *gin.Context)    // GET /assets/map-points - Lightweight photo map points with GPS

	// Rating management operations
	UpdateAssetRating(c *gin.Context)        // PUT /assets/:id/rating - Update asset rating
	UpdateAssetLike(c *gin.Context)          // PUT /assets/:id/like - Update asset like status
	UpdateAssetRatingAndLike(c *gin.Context) // PUT /assets/:id/rating-and-like - Update both rating and like
	UpdateAssetDescription(c *gin.Context)   // PUT /assets/:id/description - Update asset description
	GetAssetsByRating(c *gin.Context)        // GET /assets/rating/:rating - Get assets by rating
	GetLikedAssets(c *gin.Context)           // GET /assets/liked - Get liked assets

	// Tag management operations
	GetAssetTags(c *gin.Context)    // GET    /assets/:id/tags - List tags on an asset
	AddAssetTag(c *gin.Context)     // POST   /assets/:id/tags - Add a manual tag to an asset
	RemoveAssetTag(c *gin.Context)  // DELETE /assets/:id/tags/:tagId - Remove a tag from an asset
	ListTags(c *gin.Context)        // GET    /assets/tags - List/search tag definitions
	GetTagSummaries(c *gin.Context) // GET   /assets/tag-summaries - Browsable tag vocabulary with counts/covers

	// Folder collection view (derived from storage_path, no folders table)
	GetFolders(c *gin.Context)       // GET /assets/folders - List immediate child folders under a parent path
	GetFolderSummary(c *gin.Context) // GET /assets/folders/summary - Aggregate stats for one folder path

	// Reprocessing operations
	ReprocessAsset(c *gin.Context) // POST /assets/:id/reprocess - Reprocess failed or warning assets

	// Stack operations
	GetAssetStack(c *gin.Context)     // GET /assets/:id/stack - Get stack containing this asset
	GetAssetMediaItem(c *gin.Context) // GET /assets/:id/media-item - Get logical media item and components
	CreateManualStack(c *gin.Context) // POST /assets/stacks - Manually create a stack from assets
	UnstackAsset(c *gin.Context)      // DELETE /assets/:id/stack - Remove asset from its stack
	AutoDetectStacks(c *gin.Context)  // POST /repositories/:id/stacks/detect - Merge structural media and detect bursts
}

// AuthControllerInterface defines the interface for authentication controllers
type AuthControllerInterface interface {
	StartRegistration(c *gin.Context)
	GetBrowserCapabilities(c *gin.Context)
	GetLoginOptions(c *gin.Context)
	Login(c *gin.Context)
	CompleteRequiredPasswordChange(c *gin.Context)
	BeginPasskeyLogin(c *gin.Context)
	VerifyPasskeyLogin(c *gin.Context)
	GetCSRFToken(c *gin.Context)
	RefreshToken(c *gin.Context)
	Logout(c *gin.Context)
	Me(c *gin.Context)
	GetMediaToken(c *gin.Context)
	VerifyMFA(c *gin.Context)
	VerifySecurity(c *gin.Context)
	GetMFAStatus(c *gin.Context)
	ListPasskeys(c *gin.Context)
	BeginPasskeyEnrollment(c *gin.Context)
	VerifyPasskeyEnrollment(c *gin.Context)
	DeletePasskey(c *gin.Context)
	BeginTOTPSetup(c *gin.Context)
	EnableTOTP(c *gin.Context)
	DisableTOTP(c *gin.Context)
	RegenerateRecoveryCodes(c *gin.Context)
	AuthMiddleware() gin.HandlerFunc
	OptionalAuthMiddleware() gin.HandlerFunc
	RequireAdmin() gin.HandlerFunc
}

// AlbumControllerInterface defines the interface for album controllers
type AlbumControllerInterface interface {
	NewAlbum(c *gin.Context)
	GetAlbum(c *gin.Context)
	ListAlbums(c *gin.Context)
	UpdateAlbum(c *gin.Context)
	DeleteAlbum(c *gin.Context)
	GetAlbumAssets(c *gin.Context)
	AddAssetToAlbum(c *gin.Context)
	RemoveAssetFromAlbum(c *gin.Context)
	UpdateAssetPositionInAlbum(c *gin.Context)
	RebuildAlbumBioClip(c *gin.Context)
	GetAssetAlbums(c *gin.Context)
}

type PeopleControllerInterface interface {
	ListPeople(c *gin.Context)
	RebuildPeople(c *gin.Context)
	GetPerson(c *gin.Context)
	GetPersonCover(c *gin.Context)
	UpdatePerson(c *gin.Context)
	ListPersonAssets(c *gin.Context)
	ListPersonFaces(c *gin.Context)
	GetPersonFaceCrop(c *gin.Context)
	MergePeople(c *gin.Context)
	MoveFace(c *gin.Context)
	RemoveFace(c *gin.Context)
	SetPersonCover(c *gin.Context)
	SetPersonHidden(c *gin.Context)
}

type LocationControllerInterface interface {
	ListLocationClusters(c *gin.Context)
	ListPlaces(c *gin.Context)
	RebuildLocationClusters(c *gin.Context)
}

type SpeciesControllerInterface interface {
	GetSpeciesReference(c *gin.Context)
}

// QueueControllerInterface defines the interface for queue monitoring controllers
type QueueControllerInterface interface {
	GetProcessing(c *gin.Context)            // GET /admin/processing - Stage cards and overview
	GetProcessingStageItems(c *gin.Context)  // GET /admin/processing/stages/:stage/items - Failed or queued subjects
	RetryProcessingStage(c *gin.Context)     // POST /admin/processing/stages/:stage/retry - Re-request failures
	GetProcessingDiagnostics(c *gin.Context) // GET /admin/processing/diagnostics - River delivery diagnostics
}

// StatsControllerInterface defines the interface for statistics controllers
type StatsControllerInterface interface {
	GetFocalLengthDistribution(c *gin.Context) // GET /stats/focal-length - Get focal length distribution
	GetCameraLensStats(c *gin.Context)         // GET /stats/camera-lens - Get camera+lens combination stats
	GetTimeDistribution(c *gin.Context)        // GET /stats/time-distribution - Get time distribution
	GetDailyActivityHeatmap(c *gin.Context)    // GET /stats/daily-activity - Get daily activity heatmap
	GetAvailableYears(c *gin.Context)          // GET /stats/available-years - Get available years
}

// AgentControllerInterface defines the interface for agent controllers
type AgentControllerInterface interface {
	Chat(c *gin.Context)            // POST /agent/chat - Chat with agent via SSE
	ResumeChat(c *gin.Context)      // POST /agent/chat/resume - Resume an interrupted agent execution
	CancelChat(c *gin.Context)      // POST /agent/chat/cancel - Cancel one exact run
	GetEffectStatus(c *gin.Context) // GET /agent/effects/:id - Reconcile one durable effect receipt
	GetTools(c *gin.Context)        // GET /agent/tools - Get available tools
	GetRef(c *gin.Context)          // GET /agent/refs/:id - Get ref metadata with facets
	GetRefMusic(c *gin.Context)
	GetRefAssets(c *gin.Context)    // GET /agent/refs/:id/assets - Hydrate a ref page in snapshot order
	CreatePin(c *gin.Context)       // POST /agent/pins - Pin a ref as a durable board widget
	ListPins(c *gin.Context)        // GET /agent/pins - List board widgets
	GetPin(c *gin.Context)          // GET /agent/pins/:id - Get pinned widget metadata with facets
	GetPinAssets(c *gin.Context)    // GET /agent/pins/:id/assets - Hydrate a pinned widget
	QueryPinAssets(c *gin.Context)  // POST /agent/pins/:id/assets/list - Query a pinned widget
	SearchPinAssets(c *gin.Context) // POST /agent/pins/:id/assets/search - Search a pinned widget
	UpdatePinLayout(c *gin.Context) // PATCH /agent/pins/layout - Persist board layout
	UpdatePin(c *gin.Context)       // PATCH /agent/pins/:id - Rename a board widget or switch its view
	DeletePin(c *gin.Context)       // DELETE /agent/pins/:id - Remove a board widget
}

// CapabilitiesControllerInterface defines the interface for public system capability controllers.
type CapabilitiesControllerInterface interface {
	GetCapabilities(c *gin.Context) // GET /capabilities - Get de-sensitized runtime capabilities
	GetLumenRuntime(c *gin.Context) // GET /admin/lumen/runtime - Get administrator Lumen diagnostics
}

type SettingsControllerInterface interface {
	GetSystemSettings(c *gin.Context)
	UpdateSystemSettings(c *gin.Context)
	ValidateLLMSettings(c *gin.Context)
	GetRuntimeInfo(c *gin.Context)
	ListBackups(c *gin.Context)
	CreateBackup(c *gin.Context)
	DownloadBackup(c *gin.Context)
	DeleteBackup(c *gin.Context)
	RestoreBackup(c *gin.Context)
	GetRestoreOperation(c *gin.Context)
	GetLatestRestoreOperation(c *gin.Context)
}

type ClassifierControllerInterface interface {
	PreviewClassifier(c *gin.Context)
}

type UserControllerInterface interface {
	UpdateMyProfile(c *gin.Context)
	ChangeMyPassword(c *gin.Context)
	ListUsers(c *gin.Context)
	UpdateUser(c *gin.Context)
	ResetUserAccess(c *gin.Context)
}

type StorageControllerInterface interface {
	GetStorageTargets(c *gin.Context)     // GET /storage/targets - Authenticated storage selectors
	GetStorageView(c *gin.Context)        // GET /storage/view - Admin storage read model
	GetRepositoryRecovery(c *gin.Context) // GET /storage/repositories/:id/recovery - Private-recovery inventory
	ExportRecoveryItem(c *gin.Context)    // GET /storage/repositories/:id/recovery/items/:item/content - Export preserved bytes
	DeleteRecoveryItem(c *gin.Context)    // DELETE /storage/repositories/:id/recovery/items/:item - Explicit removal
}

type RepositoryScanControllerInterface interface {
	CreatePrimaryRepository(c *gin.Context) // POST /setup/primary-repository - Initial primary during setup
	AdoptPrimaryRepository(c *gin.Context)  // POST /setup/primary-repository/adopt - Adopt the leftover primary during setup
	CreateRepository(c *gin.Context)
	AssessStorageTarget(c *gin.Context) // POST /storage/assessments - Read-only create target review
	ListRepositoryCandidates(c *gin.Context)
	OpenRepositoryCandidate(c *gin.Context)
	ResolveRepositoryCandidate(c *gin.Context)
	ListLifecycleAudit(c *gin.Context)
	GetStorageDiagnostics(c *gin.Context)
	DownloadStorageSupportBundle(c *gin.Context)
	PostLocationDetachImpact(c *gin.Context)
	DetachLocation(c *gin.Context)
	PostRepositoryDetachImpact(c *gin.Context)
	RenameRepository(c *gin.Context)
	DetachRepository(c *gin.Context)
	QueueRepositoryScan(c *gin.Context)
	GetRepositoryScan(c *gin.Context)
	GetLatestRepositoryScan(c *gin.Context)
	ListRepositoryScans(c *gin.Context)
	CancelRepositoryScan(c *gin.Context)
}

type HostActionControllerInterface interface {
	GetNativeHostCapability(c *gin.Context)
	ListHostActions(c *gin.Context)
	CreateHostAction(c *gin.Context)
	GetHostAction(c *gin.Context)
	ResolveHostAction(c *gin.Context)
	CancelHostAction(c *gin.Context)
}

// DuplicateControllerInterface defines the Utilities Rail "Duplicates" endpoints.
type DuplicateControllerInterface interface {
	GetDuplicateSummary(c *gin.Context)   // GET    /duplicates/summary
	ListDuplicateGroups(c *gin.Context)   // GET    /duplicates/groups
	GetDuplicateGroup(c *gin.Context)     // GET    /duplicates/groups/:id
	DetectDuplicates(c *gin.Context)      // POST   /duplicates/detect
	MergeDuplicateGroup(c *gin.Context)   // POST   /duplicates/groups/:id/merge
	DismissDuplicateGroup(c *gin.Context) // POST   /duplicates/groups/:id/dismiss
}

type EventControllerInterface interface {
	ListEvents(c *gin.Context)
	GetEvent(c *gin.Context)
	GetEventAssets(c *gin.Context)
	PatchEvent(c *gin.Context)
	RebuildEvents(c *gin.Context)
	GetRebuildStatus(c *gin.Context)
	SetRebuildState(c *gin.Context)
	ShareEvent(c *gin.Context)
	GetEventRelations(c *gin.Context)
	GetPersonEvents(c *gin.Context)
	GetPersonRelations(c *gin.Context)
	MergeEvents(c *gin.Context)
	SplitEvent(c *gin.Context)
	RemoveEventMember(c *gin.Context)
	AddEventMembers(c *gin.Context)
}

// CloudControllerInterface defines the cloud sync endpoints.
type CloudControllerInterface interface {
	ListProviders(c *gin.Context)                 // GET    /cloud/providers
	ListCredentials(c *gin.Context)               // GET    /cloud/credentials
	CreateCredential(c *gin.Context)              // POST   /cloud/credentials
	VerifyCredentialAuthChallenge(c *gin.Context) // POST   /cloud/credentials/:id/auth-challenge
	DisconnectCredential(c *gin.Context)          // POST   /cloud/credentials/:id/disconnect
	ReconnectCredential(c *gin.Context)           // POST   /cloud/credentials/:id/reconnect
	RemoveCredential(c *gin.Context)              // DELETE /cloud/credentials/:id
	StartRepositoryImport(c *gin.Context)         // POST   /repositories/:id/cloud/import
	BindRepositoryCloudSource(c *gin.Context)     // POST   /repositories/:id/cloud/sources
	GetRepositoryCloudStatus(c *gin.Context)      // GET   /repositories/:id/cloud
	GetImportRun(c *gin.Context)                  // GET    /cloud/import-runs/:id
	CancelImportRun(c *gin.Context)               // POST   /cloud/import-runs/:id/cancel
	ResumeImportRun(c *gin.Context)               // POST   /cloud/import-runs/:id/resume
	TriggerSync(c *gin.Context)                   // POST   /cloud/sync (deprecated)
}

// SetupControllerInterface defines the zero-config first-run status endpoint.
type SetupControllerInterface interface {
	GetSetupStatus(c *gin.Context)        // GET  /setup/status (public, phase-only)
	GetSetupPrimaryTarget(c *gin.Context) // GET  /setup/primary-target (administrator)
}

// ShareLinkControllerInterface defines the share link endpoints: owner-scoped
// management (authenticated) plus public, token-authorized viewing.
type ShareLinkControllerInterface interface {
	NewShareLink(c *gin.Context)    // POST   /share-links
	ListShareLinks(c *gin.Context)  // GET    /share-links
	GetShareLink(c *gin.Context)    // GET    /share-links/:id
	UpdateShareLink(c *gin.Context) // PATCH  /share-links/:id
	RevokeShareLink(c *gin.Context) // POST   /share-links/:id/revoke
	DeleteShareLink(c *gin.Context) // DELETE /share-links/:id

	GetPublicShare(c *gin.Context)          // GET  /public/shares/:token
	ListPublicShareAssets(c *gin.Context)   // POST /public/shares/:token/assets/list
	GetPublicShareThumbnail(c *gin.Context) // GET  /public/shares/:token/assets/:assetId/thumbnail
	GetPublicShareWebVideo(c *gin.Context)  // GET  /public/shares/:token/assets/:assetId/web-video
	GetPublicShareWebAudio(c *gin.Context)  // GET  /public/shares/:token/assets/:assetId/web-audio
	GetPublicShareOriginal(c *gin.Context)  // GET  /public/shares/:token/assets/:assetId/original
	DownloadPublicShare(c *gin.Context)     // POST /public/shares/:token/download
}

// MusicControllerInterface defines owner-scoped music library and playback
// endpoints. The variadic router argument keeps lightweight router tests and
// integrations that do not construct the optional feature source-compatible.
type MusicControllerInterface interface {
	GetLyrics(c *gin.Context)
	UpdateLyrics(c *gin.Context)
	ListTracks(c *gin.Context)
	GetTrack(c *gin.Context)
	UpdateTrack(c *gin.Context)
	ResetTrackOverrides(c *gin.Context)
	SetTrackDesignation(c *gin.Context)
	ListAlbums(c *gin.Context)
	GetAlbum(c *gin.Context)
	CreateAlbum(c *gin.Context)
	UpdateAlbum(c *gin.Context)
	AssignTrackAlbum(c *gin.Context)
	ListArtists(c *gin.Context)
	GetArtist(c *gin.Context)
	UpdateArtist(c *gin.Context)
	ListPlaylists(c *gin.Context)
	GetPlaylist(c *gin.Context)
	CreatePlaylist(c *gin.Context)
	UpdatePlaylist(c *gin.Context)
	DeletePlaylist(c *gin.Context)
	ListPlaylistEntries(c *gin.Context)
	AddPlaylistEntry(c *gin.Context)
	RemovePlaylistEntry(c *gin.Context)
	ReorderPlaylist(c *gin.Context)
	CreatePlaybackSession(c *gin.Context)
	ListPlaybackEntries(c *gin.Context)
	ExpirePlaybackSession(c *gin.Context)
}

func NewRouter(
	assetController AssetControllerInterface,
	authController AuthControllerInterface,
	setupController SetupControllerInterface,
	albumController AlbumControllerInterface,
	peopleController PeopleControllerInterface,
	locationController LocationControllerInterface,
	speciesController SpeciesControllerInterface,
	queueController QueueControllerInterface,
	statsController StatsControllerInterface,
	agentController AgentControllerInterface,
	capabilitiesController CapabilitiesControllerInterface,
	settingsController SettingsControllerInterface,
	classifierController ClassifierControllerInterface,
	userController UserControllerInterface,
	storageController StorageControllerInterface,
	repositoryScanController RepositoryScanControllerInterface,
	hostActionController HostActionControllerInterface,
	duplicateController DuplicateControllerInterface,
	eventController EventControllerInterface,
	cloudController CloudControllerInterface,
	shareLinkController ShareLinkControllerInterface,
	agentAvailabilityMiddleware gin.HandlerFunc,
	appInitializedMiddleware gin.HandlerFunc,
	originPolicy *httporigin.Policy,
	logger *zap.Logger,
	musicControllers ...MusicControllerInterface,
) *gin.Engine {
	r := gin.New()
	r.Use(requestErrorLogger(logger))
	r.Use(gin.CustomRecovery(func(c *gin.Context, recovered any) {
		WriteProblem(c, Internal(fmt.Errorf("panic: %v\n%s", recovered, debug.Stack())))
		c.Abort()
	}))
	r.Use(originPolicyMiddleware(originPolicy))
	trustedSessionOrigin := trustedSessionOriginMiddleware(originPolicy)

	// Add CORS middleware
	r.Use(corsMiddleware(originPolicy))

	// API routes
	api := r.Group("/api")

	// V1 API routes
	v1 := api.Group("/v1")
	{
		// Health check
		v1.GET("/health", func(c *gin.Context) {
			JSONOK(c, struct {
				Status  string `json:"status"`
				Version string `json:"version"`
			}{Status: "ok", Version: version.Version})
		})
		v1.GET("/health/live", func(c *gin.Context) {
			JSONOK(c, struct {
				Status string `json:"status"`
			}{Status: "ok"})
		})
		v1.GET("/health/ready", func(c *gin.Context) {
			JSONOK(c, struct {
				Status string `json:"status"`
			}{Status: "ok"})
		})
		v1.GET("/capabilities", authController.OptionalAuthMiddleware(), capabilitiesController.GetCapabilities)

		// Zero-config first-run setup. The status is public and phase-only:
		// the system has no users/secrets yet. The target review and both
		// primary commands are reachable to the authenticated administrator
		// before readiness, which is exactly when they are needed.
		setup := v1.Group("/setup")
		{
			setup.GET("/status", setupController.GetSetupStatus)
			setup.GET("/primary-target", authController.AuthMiddleware(), authController.RequireAdmin(), setupController.GetSetupPrimaryTarget)
			setup.POST("/primary-repository", authController.AuthMiddleware(), repositoryScanController.CreatePrimaryRepository)
			setup.POST("/primary-repository/adopt", authController.AuthMiddleware(), authController.RequireAdmin(), repositoryScanController.AdoptPrimaryRepository)
		}

		settings := v1.Group("/settings")
		settings.Use(authController.AuthMiddleware(), authController.RequireAdmin(), appInitializedMiddleware)
		{
			settings.GET("/system", settingsController.GetSystemSettings)
			settings.PATCH("/system", settingsController.UpdateSystemSettings)
			settings.POST("/system/validate-llm", settingsController.ValidateLLMSettings)
			settings.GET("/runtime-info", settingsController.GetRuntimeInfo)
			settings.GET("/backups", settingsController.ListBackups)
			settings.POST("/backups", settingsController.CreateBackup)
			settings.GET("/backups/:name/download", settingsController.DownloadBackup)
			settings.DELETE("/backups/:name", settingsController.DeleteBackup)
			settings.POST("/backups/:name/restore", settingsController.RestoreBackup)
			settings.GET("/backup-restores/latest", settingsController.GetLatestRestoreOperation)
			settings.GET("/backup-restores/:id", settingsController.GetRestoreOperation)
		}

		classifiers := v1.Group("/classifiers")
		classifiers.Use(authController.AuthMiddleware(), authController.RequireAdmin(), appInitializedMiddleware)
		{
			classifiers.POST("/preview", classifierController.PreviewClassifier)
		}

		// Authentication routes
		auth := v1.Group("/auth")
		{
			auth.GET("/browser-capabilities", authController.GetBrowserCapabilities)
			auth.POST("/register/start", trustedSessionOrigin, authController.StartRegistration)
			auth.POST("/login/options", authController.GetLoginOptions)
			auth.POST("/login", trustedSessionOrigin, authController.Login)
			auth.POST("/password-change/complete", trustedSessionOrigin, authController.CompleteRequiredPasswordChange)
			auth.POST("/passkeys/login/options", authController.BeginPasskeyLogin)
			auth.POST("/passkeys/login/verify", trustedSessionOrigin, authController.VerifyPasskeyLogin)
			auth.POST("/mfa/verify", trustedSessionOrigin, authController.VerifyMFA)
			auth.POST("/security/verify", authController.AuthMiddleware(), trustedSessionOrigin, authController.VerifySecurity)
			auth.GET("/csrf", authController.GetCSRFToken)
			auth.POST("/refresh", trustedSessionOrigin, authController.RefreshToken)
			auth.POST("/logout", trustedSessionOrigin, authController.Logout)
			auth.GET("/me", authController.AuthMiddleware(), authController.Me)
			auth.GET("/media-token", authController.AuthMiddleware(), authController.GetMediaToken)
			auth.GET("/mfa", authController.AuthMiddleware(), authController.GetMFAStatus)
			auth.GET("/mfa/passkeys", authController.AuthMiddleware(), authController.ListPasskeys)
			auth.POST("/mfa/passkeys/options", authController.AuthMiddleware(), authController.BeginPasskeyEnrollment)
			auth.POST("/mfa/passkeys/verify", authController.AuthMiddleware(), authController.VerifyPasskeyEnrollment)
			auth.DELETE("/mfa/passkeys/:id", authController.AuthMiddleware(), authController.DeletePasskey)
			auth.POST("/mfa/totp/setup", authController.AuthMiddleware(), authController.BeginTOTPSetup)
			auth.POST("/mfa/totp/enable", authController.AuthMiddleware(), authController.EnableTOTP)
			auth.POST("/mfa/totp/disable", authController.AuthMiddleware(), authController.DisableTOTP)
			auth.POST("/mfa/recovery-codes/regenerate", authController.AuthMiddleware(), authController.RegenerateRecoveryCodes)
		}

		users := v1.Group("/users")
		users.Use(authController.AuthMiddleware(), appInitializedMiddleware)
		{
			users.PATCH("/me/profile", userController.UpdateMyProfile)
			users.PATCH("/me/password", userController.ChangeMyPassword)
			users.GET("", authController.RequireAdmin(), userController.ListUsers)
			users.PATCH("/:id", authController.RequireAdmin(), userController.UpdateUser)
			users.POST("/:id/reset-access", authController.RequireAdmin(), userController.ResetUserAccess)
		}

		storageRoutes := v1.Group("/storage")
		storageRoutes.Use(authController.AuthMiddleware())
		{
			storageRoutes.GET("/targets", appInitializedMiddleware, storageController.GetStorageTargets)

			storageAdmin := storageRoutes.Group("")
			storageAdmin.Use(authController.RequireAdmin())
			{
				storageAdmin.GET("/view", appInitializedMiddleware, storageController.GetStorageView)
				storageAdmin.POST("/repositories", repositoryScanController.CreateRepository)
				storageAdmin.POST("/assessments", repositoryScanController.AssessStorageTarget)
				storageAdmin.POST("/repositories/:id/rename", appInitializedMiddleware, repositoryScanController.RenameRepository)
				storageAdmin.POST("/repositories/:id/detach-impact", appInitializedMiddleware, repositoryScanController.PostRepositoryDetachImpact)
				storageAdmin.POST("/repositories/:id/detach", appInitializedMiddleware, repositoryScanController.DetachRepository)
				storageAdmin.POST("/repositories/:id/verifications", appInitializedMiddleware, repositoryScanController.QueueRepositoryScan)
				storageAdmin.GET("/repositories/:id/verifications/latest", appInitializedMiddleware, repositoryScanController.GetLatestRepositoryScan)
				storageAdmin.GET("/repositories/:id/verifications/:operation_id", appInitializedMiddleware, repositoryScanController.GetRepositoryScan)
				storageAdmin.POST("/repositories/:id/verifications/:operation_id/cancel", appInitializedMiddleware, repositoryScanController.CancelRepositoryScan)
				storageAdmin.GET("/repositories/:id/verifications", appInitializedMiddleware, repositoryScanController.ListRepositoryScans)
				storageAdmin.GET("/repositories/:id/recovery", appInitializedMiddleware, storageController.GetRepositoryRecovery)
				storageAdmin.GET("/repositories/:id/recovery/items/:item/content", appInitializedMiddleware, storageController.ExportRecoveryItem)
				storageAdmin.DELETE("/repositories/:id/recovery/items/:item", appInitializedMiddleware, storageController.DeleteRecoveryItem)
				storageAdmin.POST("/locations/:id/detach-impact", appInitializedMiddleware, repositoryScanController.PostLocationDetachImpact)
				storageAdmin.POST("/locations/:id/detach", appInitializedMiddleware, repositoryScanController.DetachLocation)
				storageAdmin.GET("/candidates", appInitializedMiddleware, repositoryScanController.ListRepositoryCandidates)
				storageAdmin.POST("/candidates/open", appInitializedMiddleware, repositoryScanController.OpenRepositoryCandidate)
				storageAdmin.POST("/candidates/resolve", appInitializedMiddleware, repositoryScanController.ResolveRepositoryCandidate)
				storageAdmin.GET("/native-capability", appInitializedMiddleware, hostActionController.GetNativeHostCapability)
				storageAdmin.GET("/native-tasks", appInitializedMiddleware, hostActionController.ListHostActions)
				storageAdmin.POST("/native-tasks", appInitializedMiddleware, hostActionController.CreateHostAction)
				storageAdmin.GET("/native-tasks/:id", appInitializedMiddleware, hostActionController.GetHostAction)
				storageAdmin.POST("/native-tasks/:id/resolve", appInitializedMiddleware, hostActionController.ResolveHostAction)
				storageAdmin.POST("/native-tasks/:id/cancel", appInitializedMiddleware, hostActionController.CancelHostAction)
				storageAdmin.GET("/diagnostics", appInitializedMiddleware, repositoryScanController.GetStorageDiagnostics)
				storageAdmin.GET("/support-bundle", appInitializedMiddleware, repositoryScanController.DownloadStorageSupportBundle)
				storageAdmin.GET("/audit", appInitializedMiddleware, repositoryScanController.ListLifecycleAudit)
			}
		}

		repositories := v1.Group("/repositories")
		repositories.Use(authController.AuthMiddleware(), authController.RequireAdmin(), appInitializedMiddleware)
		{
			repositories.GET("/:id/cloud", cloudController.GetRepositoryCloudStatus)
			repositories.POST("/:id/cloud/sources", cloudController.BindRepositoryCloudSource)
			repositories.POST("/:id/cloud/import", cloudController.StartRepositoryImport)
			repositories.POST("/:id/stacks/detect", assetController.AutoDetectStacks)
		}

		locations := v1.Group("/locations")
		locations.Use(appInitializedMiddleware, authController.OptionalAuthMiddleware())
		{
			locations.GET("/clusters", locationController.ListLocationClusters)
			locations.GET("/places", locationController.ListPlaces)
			locations.POST("/rebuild", authController.AuthMiddleware(), authController.RequireAdmin(), locationController.RebuildLocationClusters)
		}

		species := v1.Group("/species")
		species.Use(appInitializedMiddleware, authController.OptionalAuthMiddleware())
		{
			species.GET("/reference", speciesController.GetSpeciesReference)
		}

		// Asset routes (new unified API) - with optional authentication
		assets := v1.Group("/assets")
		assets.Use(appInitializedMiddleware, authController.OptionalAuthMiddleware())
		{
			assets.POST("", assetController.UploadAsset)
			assets.GET("/types", assetController.GetAssetTypes)
			assets.GET("/filter-options", assetController.GetFilterOptions)
			assets.GET("/featured", assetController.GetFeaturedAssets)
			assets.GET("/map-points", assetController.GetPhotoMapPoints)
			assets.GET("/indexing/stats", authController.AuthMiddleware(), authController.RequireAdmin(), assetController.GetIndexingStats)
			assets.POST("/indexing/rebuild", authController.AuthMiddleware(), authController.RequireAdmin(), assetController.RebuildAssetIndexes)
			assets.GET("/indexing/rebuild/:receipt_id", authController.AuthMiddleware(), authController.RequireAdmin(), assetController.GetAssetIndexRebuild)
			assets.POST("/list", assetController.QueryAssets)
			assets.POST("/timeline", assetController.QueryAssetTimeline)
			assets.POST("/search", assetController.SearchAssets)
			assets.POST("/search/by-image", assetController.SearchAssetsByImage)
			assets.POST("/precheck", assetController.PrecheckUpload)
			assets.POST("/batch", assetController.BatchUploadAssets)
			assets.POST("/batch/sessions", assetController.CreateUploadSession)
			assets.GET("/batch/config", assetController.GetUploadConfig)
			assets.GET("/batch/progress", assetController.GetUploadProgress)
			assets.GET("/batch/operations", assetController.GetUploadOperationStatus)
			assets.GET("/batch/operations/stream", assetController.StreamUploadOperationStatus)
			assets.POST("/download", assetController.DownloadAssets)
			assets.POST("/delete-impact", assetController.PreviewAssetDelete)
			assets.POST("/trash", assetController.TrashAssets)
			assets.POST("/restore", assetController.RestoreAssets)
			assets.POST("/delete-permanently", assetController.DeleteAssetsPermanently)
			assets.POST("/remove-missing", assetController.RemoveMissingAssets)
			assets.POST("/empty-trash", assetController.EmptyAssetTrash)
			assets.GET("/trash-holds", assetController.GetTrashHolds)
			assets.POST("/accept-retention", assetController.AcceptTrashRetention)
			assets.GET("/:id/availability", assetController.GetAssetAvailability)
			assets.GET("/:id", assetController.GetAsset)
			assets.GET("/:id/exif", assetController.GetAssetExif)
			assets.GET("/:id/sidecar", assetController.GetAssetSidecar)
			assets.PUT("/:id/sidecar", assetController.UpdateAssetSidecar)
			assets.GET("/:id/original", assetController.GetOriginalFile)
			assets.HEAD("/:id/original", assetController.GetOriginalFile)
			assets.GET("/:id/export", assetController.ExportAsset)
			assets.GET("/:id/video/web", assetController.GetWebVideo)
			assets.HEAD("/:id/video/web", assetController.GetWebVideo)
			assets.GET("/:id/audio/web", assetController.GetWebAudio)
			assets.HEAD("/:id/audio/web", assetController.GetWebAudio)
			assets.GET("/:id/thumbnail", assetController.GetAssetThumbnail)
			assets.HEAD("/:id/thumbnail", assetController.GetAssetThumbnail)
			assets.PUT("/:id", assetController.UpdateAsset)
			assets.DELETE("/:id", assetController.DeleteAsset)
			assets.POST("/:id/restore", assetController.RestoreAsset)
			assets.POST("/:id/albums/:albumId", assetController.AddAssetToAlbum)
			assets.GET("/:id/albums", albumController.GetAssetAlbums)

			// Rating management routes
			assets.PUT("/:id/rating", assetController.UpdateAssetRating)
			assets.PUT("/:id/like", assetController.UpdateAssetLike)
			assets.PUT("/:id/rating-and-like", assetController.UpdateAssetRatingAndLike)
			assets.PUT("/:id/description", assetController.UpdateAssetDescription)
			assets.GET("/rating/:rating", assetController.GetAssetsByRating)
			assets.GET("/liked", assetController.GetLikedAssets)
			assets.POST("/:id/reprocess", assetController.ReprocessAsset)

			// Tag management routes
			assets.GET("/tags", assetController.ListTags)
			assets.GET("/tag-summaries", assetController.GetTagSummaries)
			assets.GET("/:id/tags", assetController.GetAssetTags)
			assets.POST("/:id/tags", assetController.AddAssetTag)
			assets.DELETE("/:id/tags/:tagId", assetController.RemoveAssetTag)

			// Folder collection view routes (derived from storage_path)
			assets.GET("/folders", assetController.GetFolders)
			assets.GET("/folders/summary", assetController.GetFolderSummary)

			// Stack routes. Reads use optional auth (handler enforces
			// per-asset ownership); mutations require authentication.
			assets.GET("/:id/stack", assetController.GetAssetStack)
			assets.GET("/:id/media-item", assetController.GetAssetMediaItem)
			assets.DELETE("/:id/stack", authController.AuthMiddleware(), assetController.UnstackAsset)
			assets.POST("/stacks", authController.AuthMiddleware(), assetController.CreateManualStack)
		}

		// Album routes - with authentication required
		albums := v1.Group("/albums")
		albums.Use(authController.AuthMiddleware(), appInitializedMiddleware)
		{
			albums.POST("", albumController.NewAlbum)
			albums.GET("", albumController.ListAlbums)
			albums.GET("/:id", albumController.GetAlbum)
			albums.PUT("/:id", albumController.UpdateAlbum)
			albums.DELETE("/:id", albumController.DeleteAlbum)
			albums.GET("/:id/assets", albumController.GetAlbumAssets)
			albums.POST("/:id/bioclip/rebuild", albumController.RebuildAlbumBioClip)
			albums.POST("/:id/assets/:assetId", albumController.AddAssetToAlbum)
			albums.DELETE("/:id/assets/:assetId", albumController.RemoveAssetFromAlbum)
			albums.PUT("/:id/assets/:assetId/position", albumController.UpdateAssetPositionInAlbum)
		}

		if len(musicControllers) > 0 && musicControllers[0] != nil {
			music := v1.Group("/music")
			music.Use(authController.AuthMiddleware(), appInitializedMiddleware)
			{
				tracks := music.Group("/tracks")
				tracks.GET("", musicControllers[0].ListTracks)
				tracks.GET("/:id", musicControllers[0].GetTrack)
				tracks.GET("/:id/lyrics", musicControllers[0].GetLyrics)
				tracks.PUT("/:id/lyrics", musicControllers[0].UpdateLyrics)
				tracks.PATCH("/:id", musicControllers[0].UpdateTrack)
				tracks.POST("/:id/reset-overrides", musicControllers[0].ResetTrackOverrides)
				tracks.PUT("/:id/designation", musicControllers[0].SetTrackDesignation)
				tracks.PUT("/:id/album", musicControllers[0].AssignTrackAlbum)

				albums := music.Group("/albums")
				albums.GET("", musicControllers[0].ListAlbums)
				albums.POST("", musicControllers[0].CreateAlbum)
				albums.GET("/:id", musicControllers[0].GetAlbum)
				albums.PATCH("/:id", musicControllers[0].UpdateAlbum)

				artists := music.Group("/artists")
				artists.GET("", musicControllers[0].ListArtists)
				artists.GET("/:id", musicControllers[0].GetArtist)
				artists.PATCH("/:id", musicControllers[0].UpdateArtist)

				playlists := music.Group("/playlists")
				playlists.GET("", musicControllers[0].ListPlaylists)
				playlists.POST("", musicControllers[0].CreatePlaylist)
				playlists.GET("/:id", musicControllers[0].GetPlaylist)
				playlists.PATCH("/:id", musicControllers[0].UpdatePlaylist)
				playlists.DELETE("/:id", musicControllers[0].DeletePlaylist)
				playlists.GET("/:id/entries", musicControllers[0].ListPlaylistEntries)
				playlists.POST("/:id/entries", musicControllers[0].AddPlaylistEntry)
				playlists.PUT("/:id/entries/reorder", musicControllers[0].ReorderPlaylist)
				playlists.DELETE("/:id/entries/:entryId", musicControllers[0].RemovePlaylistEntry)

				sessions := music.Group("/playback-sessions")
				sessions.POST("", musicControllers[0].CreatePlaybackSession)
				sessions.GET("/:id/entries", musicControllers[0].ListPlaybackEntries)
				sessions.DELETE("/:id", musicControllers[0].ExpirePlaybackSession)
			}
		}

		people := v1.Group("/people")
		people.Use(appInitializedMiddleware, authController.OptionalAuthMiddleware())
		{
			people.GET("", peopleController.ListPeople)
			people.POST("/rebuild", authController.AuthMiddleware(), peopleController.RebuildPeople)
			people.GET("/:id", peopleController.GetPerson)
			people.GET("/:id/cover", peopleController.GetPersonCover)
			people.PATCH("/:id", authController.AuthMiddleware(), peopleController.UpdatePerson)
			people.POST("/:id/assets/list", peopleController.ListPersonAssets)
			people.GET("/:id/faces", peopleController.ListPersonFaces)
			people.GET("/:id/faces/:faceId/crop", peopleController.GetPersonFaceCrop)
			people.POST("/:id/merge", authController.AuthMiddleware(), peopleController.MergePeople)
			people.POST("/:id/faces/:faceId/move", authController.AuthMiddleware(), peopleController.MoveFace)
			people.POST("/:id/faces/:faceId/remove", authController.AuthMiddleware(), peopleController.RemoveFace)
			people.PUT("/:id/cover", authController.AuthMiddleware(), peopleController.SetPersonCover)
			people.PUT("/:id/hidden", authController.AuthMiddleware(), peopleController.SetPersonHidden)
			people.GET("/:id/events", authController.AuthMiddleware(), eventController.GetPersonEvents)
			people.GET("/:id/relations", authController.AuthMiddleware(), eventController.GetPersonRelations)
		}

		// Duplicate detection routes (Utilities Rail). Reads and per-group
		// merge/dismiss are owner-scoped inside the handlers; detection is a
		// repository-wide maintenance job and stays admin-only (Manage page).
		duplicates := v1.Group("/duplicates")
		duplicates.Use(authController.AuthMiddleware(), appInitializedMiddleware)
		{
			duplicates.GET("/summary", duplicateController.GetDuplicateSummary)
			duplicates.GET("/groups", duplicateController.ListDuplicateGroups)
			duplicates.GET("/groups/:id", duplicateController.GetDuplicateGroup)
			duplicates.POST("/detect", authController.RequireAdmin(), duplicateController.DetectDuplicates)
			duplicates.POST("/groups/:id/merge", duplicateController.MergeDuplicateGroup)
			duplicates.POST("/groups/:id/dismiss", duplicateController.DismissDuplicateGroup)
		}

		events := v1.Group("/events")
		events.Use(authController.AuthMiddleware(), appInitializedMiddleware)
		{
			events.GET("", eventController.ListEvents)
			events.GET("/rebuild/status", eventController.GetRebuildStatus)
			events.POST("/rebuild", eventController.RebuildEvents)
			events.PATCH("/rebuild/state", eventController.SetRebuildState)
			events.POST("/merge", eventController.MergeEvents)
			events.GET("/:id", eventController.GetEvent)
			events.GET("/:id/assets", eventController.GetEventAssets)
			events.GET("/:id/relations", eventController.GetEventRelations)
			events.PATCH("/:id", eventController.PatchEvent)
			events.POST("/:id/share", eventController.ShareEvent)
			events.POST("/:id/split", eventController.SplitEvent)
			events.POST("/:id/members", eventController.AddEventMembers)
			events.DELETE("/:id/members/:mediaItemId", eventController.RemoveEventMember)
		}

		// Cloud account routes are owner-scoped in the handler/service; admins
		// receive global access. Repository cloud operations remain on the
		// administrator-only repositories group above.
		cloud := v1.Group("/cloud")
		cloud.Use(authController.AuthMiddleware(), appInitializedMiddleware)
		{
			cloud.GET("/providers", cloudController.ListProviders)
			cloud.GET("/credentials", cloudController.ListCredentials)
			cloud.POST("/credentials", cloudController.CreateCredential)
			cloud.POST("/credentials/:id/auth-challenge", cloudController.VerifyCredentialAuthChallenge)
			cloud.POST("/credentials/:id/disconnect", cloudController.DisconnectCredential)
			cloud.POST("/credentials/:id/reconnect", cloudController.ReconnectCredential)
			cloud.DELETE("/credentials/:id", cloudController.RemoveCredential)
			cloud.GET("/import-runs/:id", cloudController.GetImportRun)
			cloud.POST("/import-runs/:id/cancel", cloudController.CancelImportRun)
			cloud.POST("/import-runs/:id/resume", cloudController.ResumeImportRun)
			cloud.POST("/sync", cloudController.TriggerSync)
		}

		// Admin routes for queue monitoring (read-only)
		admin := v1.Group("/admin")
		admin.Use(authController.AuthMiddleware(), authController.RequireAdmin(), appInitializedMiddleware)
		{
			lumen := admin.Group("/lumen")
			{
				lumen.GET("/runtime", capabilitiesController.GetLumenRuntime)
			}
			admin.GET("/processing", queueController.GetProcessing)
			admin.GET("/processing/diagnostics", queueController.GetProcessingDiagnostics)
			admin.GET("/processing/stages/:stage/items", queueController.GetProcessingStageItems)
			admin.POST("/processing/stages/:stage/retry", queueController.RetryProcessingStage)
		}

		// Stats routes - with optional authentication
		stats := v1.Group("/stats")
		stats.Use(appInitializedMiddleware, authController.OptionalAuthMiddleware())
		{
			stats.GET("/focal-length", statsController.GetFocalLengthDistribution)
			stats.GET("/camera-lens", statsController.GetCameraLensStats)
			stats.GET("/time-distribution", statsController.GetTimeDistribution)
			stats.GET("/daily-activity", statsController.GetDailyActivityHeatmap)
			stats.GET("/available-years", statsController.GetAvailableYears)
		}

		// Lumilio Agent execution requires a configured provider, but its durable
		// control plane must remain usable when inference is disabled or degraded.
		// Users can still cancel a run, reconcile an effect receipt, and open pins
		// or refs without the availability middleware blocking recovery.
		agent := v1.Group("/agent")
		agent.Use(appInitializedMiddleware, authController.AuthMiddleware())
		{
			agent.POST("/chat/cancel", agentController.CancelChat)
			agent.GET("/effects/:id", agentController.GetEffectStatus)
			agent.GET("/tools", agentController.GetTools)
			agent.GET("/refs/:id", agentController.GetRef)
			agent.GET("/refs/:id/assets", agentController.GetRefAssets)
			agent.GET("/refs/:id/music", agentController.GetRefMusic)
			agent.POST("/pins", agentController.CreatePin)
			agent.GET("/pins", agentController.ListPins)
			agent.GET("/pins/:id", agentController.GetPin)
			agent.GET("/pins/:id/assets", agentController.GetPinAssets)
			agent.POST("/pins/:id/assets/list", agentController.QueryPinAssets)
			agent.POST("/pins/:id/assets/search", agentController.SearchPinAssets)
			agent.PATCH("/pins/layout", agentController.UpdatePinLayout)
			agent.PATCH("/pins/:id", agentController.UpdatePin)
			agent.DELETE("/pins/:id", agentController.DeletePin)
		}

		agentRuntime := v1.Group("/agent")
		agentRuntime.Use(appInitializedMiddleware, authController.AuthMiddleware(), agentAvailabilityMiddleware)
		{
			agentRuntime.POST("/chat", agentController.Chat)
			agentRuntime.POST("/chat/resume", agentController.ResumeChat)
		}

		// Share link routes: owner-scoped management, authenticated.
		shareLinks := v1.Group("/share-links")
		shareLinks.Use(authController.AuthMiddleware(), appInitializedMiddleware)
		{
			shareLinks.POST("", shareLinkController.NewShareLink)
			shareLinks.GET("", shareLinkController.ListShareLinks)
			shareLinks.GET("/:id", shareLinkController.GetShareLink)
			shareLinks.PATCH("/:id", shareLinkController.UpdateShareLink)
			shareLinks.POST("/:id/revoke", shareLinkController.RevokeShareLink)
			shareLinks.DELETE("/:id", shareLinkController.DeleteShareLink)
		}

		// Public share routes: no auth middleware at all — the share token
		// itself is the capability, validated per-request inside the
		// handler/service (mirrors the /setup group precedent for "public
		// because the system has no secrets to gate on for this caller").
		publicShares := v1.Group("/public/shares")
		publicShares.Use(appInitializedMiddleware)
		{
			publicShares.GET("/:token", shareLinkController.GetPublicShare)
			publicShares.POST("/:token/assets/list", shareLinkController.ListPublicShareAssets)
			publicShares.GET("/:token/assets/:assetId/thumbnail", shareLinkController.GetPublicShareThumbnail)
			publicShares.GET("/:token/assets/:assetId/web-video", shareLinkController.GetPublicShareWebVideo)
			publicShares.GET("/:token/assets/:assetId/web-audio", shareLinkController.GetPublicShareWebAudio)
			publicShares.GET("/:token/assets/:assetId/original", shareLinkController.GetPublicShareOriginal)
			publicShares.POST("/:token/download", shareLinkController.DownloadPublicShare)
		}
	}

	return r
}

func requestErrorLogger(logger *zap.Logger) gin.HandlerFunc {
	if logger == nil {
		logger = zap.NewNop()
	}
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()

		status := c.Writer.Status()
		if status < http.StatusBadRequest {
			return
		}

		clientIP := c.ClientIP()
		if resolved, ok := RequestOriginContext(c); ok && resolved.ClientIP.IsValid() {
			clientIP = resolved.ClientIP.String()
		}
		fields := []zap.Field{
			zap.String("operation", "http.request"),
			zap.Int("status", status),
			zap.String("method", c.Request.Method),
			zap.String("path", c.FullPath()),
			zap.String("raw_path", c.Request.URL.Path),
			zap.Duration("latency", time.Since(start)),
			zap.String("client_ip", clientIP),
		}
		if len(c.Errors) > 0 {
			fields = append(fields, zap.String("gin_errors", c.Errors.String()))
		}
		if instance, ok := c.Get(problemInstanceContextKey); ok {
			fields = append(fields, zap.String("problem_instance", instance.(string)))
		}
		if problemType, ok := c.Get(problemTypeContextKey); ok {
			fields = append(fields, zap.String("problem_type", problemType.(string)))
		}
		if cause, ok := c.Get(problemCauseContextKey); ok {
			if problemCause, valid := cause.(error); valid {
				fields = append(fields, zap.Error(problemCause))
			}
		}

		if status >= http.StatusInternalServerError {
			logger.Error("http request failed", fields...)
			return
		}
		logger.Warn("http request rejected", fields...)
	}
}

// corsMiddleware keeps bearer/public API requests open to browser origins while
// reserving credentialed cross-origin cookie sessions for explicitly trusted
// origins. A wildcard is never combined with cookies or credentials.
func corsMiddleware(policy *httporigin.Policy) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS, HEAD")
		c.Header("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Content-Hash, X-CSRF-Token, X-Upload-Fingerprint")
		c.Writer.Header().Add("Vary", "Origin")
		c.Writer.Header().Add("Vary", "Access-Control-Request-Method")
		c.Writer.Header().Add("Vary", "Access-Control-Request-Headers")

		origin := strings.TrimSpace(c.GetHeader("Origin"))
		if origin != "" {
			normalized, _, err := config.NormalizeOrigin(origin)
			valid := err == nil
			trusted := valid && policy.IsCORSAllowed(normalized)
			switch {
			case valid && trusted:
				c.Header("Access-Control-Allow-Origin", normalized)
				c.Header("Access-Control-Allow-Credentials", "true")
			case c.Request.Method == http.MethodOptions || c.GetHeader("Cookie") == "":
				c.Header("Access-Control-Allow-Origin", "*")
			}
		}

		if c.Request.Method == http.MethodOptions {
			c.Status(http.StatusNoContent)
			c.Abort()
			return
		}

		c.Next()
	}
}

// trustedSessionOriginMiddleware protects endpoints that create, rotate, or
// destroy browser cookie sessions. Non-browser clients commonly omit Origin
// and Referer; browser requests that provide either must match the dynamic
// target origin or the explicit credentialed-CORS allowlist.
func trustedSessionOriginMiddleware(policy *httporigin.Policy) gin.HandlerFunc {
	return func(c *gin.Context) {
		origin := strings.TrimSpace(c.GetHeader("Origin"))
		if origin == "" {
			referer := strings.TrimSpace(c.GetHeader("Referer"))
			if referer != "" {
				parsed, err := url.Parse(referer)
				if err != nil || parsed.Scheme == "" || parsed.Host == "" {
					WriteProblem(c, KnownProblem(problem.UntrustedOrigin, errors.New("invalid request referer")))
					c.Abort()
					return
				}
				origin = (&url.URL{Scheme: parsed.Scheme, Host: parsed.Host}).String()
			}
		}

		if origin == "" {
			if strings.EqualFold(strings.TrimSpace(c.GetHeader("Sec-Fetch-Site")), "cross-site") {
				WriteProblem(c, KnownProblem(problem.UntrustedOrigin, errors.New("cross-site request has no verifiable origin")))
				c.Abort()
				return
			}
			c.Next()
			return
		}

		normalized, _, err := config.NormalizeOrigin(origin)
		resolved, resolvedOK := RequestOriginContext(c)
		configured := err == nil && policy.IsCORSAllowed(normalized)
		if err != nil || !resolvedOK || (normalized != resolved.TargetOrigin && !configured) {
			WriteProblem(c, KnownProblem(problem.UntrustedOrigin, errors.New("request origin is not trusted")))
			c.Abort()
			return
		}

		c.Next()
	}
}
