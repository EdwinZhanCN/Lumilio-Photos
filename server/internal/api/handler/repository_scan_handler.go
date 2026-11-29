package handler

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"server/internal/api"
	"server/internal/api/dto"
	"server/internal/api/problem"
	"server/internal/catalog/dbtypes"
	"server/internal/catalog/repo"
	"server/internal/storage"
	"server/internal/storage/pathsemantics"
	"server/internal/storage/scan"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// ListLifecycleAudit returns the durable administrator lifecycle history.
// @Summary List repository lifecycle audit events
// @Tags repositories
// @Produce json
// @Security BearerAuth
// @Param limit query int false "Maximum events (1-200)"
// @Param offset query int false "Pagination offset"
// @Success 200 {object} dto.ListLifecycleAuditEventsResponseDTO
// @Router /api/v1/storage/audit [get]
func (h *RepositoryScanHandler) ListLifecycleAudit(c *gin.Context) {
	limit, _ := strconv.ParseInt(c.DefaultQuery("limit", "100"), 10, 64)
	offset, _ := strconv.ParseInt(c.DefaultQuery("offset", "0"), 10, 64)
	events, err := h.repoManager.ListLifecycleAudit(c.Request.Context(), storage.LifecycleAuditFilter{
		TargetType: c.Query("target_type"), TargetID: c.Query("target_id"), Limit: limit, Offset: offset,
	})
	if err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}
	api.JSONOK(c, dto.ListLifecycleAuditEventsResponseDTO{Events: lifecycleAuditDTOs(events, false)})
}

// GetStorageDiagnostics returns administrator-only filesystem and mount facts.
// @Summary Get Storage Location and repository diagnostics
// @Tags repositories
// @Produce json
// @Security BearerAuth
// @Success 200 {object} dto.StorageDiagnosticsResponseDTO
// @Router /api/v1/storage/diagnostics [get]
func (h *RepositoryScanHandler) GetStorageDiagnostics(c *gin.Context) {
	items, err := h.storageDiagnostics(c.Request.Context(), false)
	if err != nil {
		api.WriteProblem(c, api.Internal(err))
		return
	}
	api.JSONOK(c, dto.StorageDiagnosticsResponseDTO{GeneratedAt: time.Now().UTC(), Items: items})
}

// DownloadStorageSupportBundle exports diagnostics with absolute paths redacted.
// @Summary Download a path-redacted storage support bundle
// @Tags repositories
// @Produce json
// @Security BearerAuth
// @Success 200 {object} dto.StorageSupportBundleDTO
// @Router /api/v1/storage/support-bundle [get]
func (h *RepositoryScanHandler) DownloadStorageSupportBundle(c *gin.Context) {
	items, err := h.storageDiagnostics(c.Request.Context(), true)
	if err != nil {
		api.WriteProblem(c, api.Internal(err))
		return
	}
	events, err := h.repoManager.ListLifecycleAudit(c.Request.Context(), storage.LifecycleAuditFilter{Limit: 200})
	if err != nil {
		api.WriteProblem(c, api.Internal(err))
		return
	}
	c.Header("Content-Disposition", `attachment; filename="lumilio-storage-support.json"`)
	api.JSONOK(c, dto.StorageSupportBundleDTO{
		GeneratedAt: time.Now().UTC(), PathsRedacted: true, Diagnostics: items,
		AuditEvents: lifecycleAuditDTOs(events, true),
	})
}

func (h *RepositoryScanHandler) storageDiagnostics(ctx context.Context, redact bool) ([]dto.StorageDiagnosticDTO, error) {
	storageLocations, err := h.repoManager.ListStorageLocations(ctx)
	if err != nil {
		return nil, err
	}
	repositories, err := h.repoManager.ListRepositories()
	if err != nil {
		return nil, err
	}
	items := make([]dto.StorageDiagnosticDTO, 0, len(storageLocations)+len(repositories))
	for _, storageLocation := range storageLocations {
		info := storage.InspectStoragePath(storageLocation.Path)
		item := storageDiagnosticDTO("storage_location", storageLocation.StorageLocationID.String(), "", storageLocation.Name, storageLocation.Path, string(storageLocation.Status), storageLocation.StorageLocationID.String(), info, redact)
		item.Kind = string(storageLocation.Kind)
		item.RegisteredMountFingerprint = storageLocation.MountFingerprint
		item.MountFingerprintChanged = storageLocation.MountFingerprint != "" && info.MountFingerprint != "" && storageLocation.MountFingerprint != info.MountFingerprint
		items = append(items, item)
	}
	for _, repository := range repositories {
		info := storage.InspectStoragePath(repository.Path)
		item := storageDiagnosticDTO("repository", repository.RepoID.String(), repository.StorageLocationID.String(), repository.Name, repository.Path, string(repository.Reachability), repository.RepoID.String(), info, redact)
		item.Role = string(repository.Role)
		items = append(items, item)
	}
	return items, nil
}

func storageDiagnosticDTO(targetType, targetID, parentTargetID, name, path, reachability, markerUUID string, info storage.StoragePathInfo, redact bool) dto.StorageDiagnosticDTO {
	lockInfo, _ := storage.InspectRepositoryLock(path, targetType)
	var lastCoordination *time.Time
	if !lockInfo.AcquiredAt.IsZero() {
		value := lockInfo.AcquiredAt
		lastCoordination = &value
	}
	canonical := info.CanonicalPath
	if redact {
		path = redactSupportPath(path)
		canonical = redactSupportPath(canonical)
	}
	return dto.StorageDiagnosticDTO{
		TargetType: targetType, TargetID: targetID, ParentTargetID: parentTargetID, Name: name, Path: path, CanonicalPath: canonical,
		Reachability: reachability, Writable: info.Writable, CapacityKnown: info.CapacityKnown,
		TotalBytes: info.TotalBytes, AvailableBytes: info.AvailableBytes,
		SafetyMarginBytes: storage.CapacitySafetyMargin(info.TotalBytes),
		WritableBudgetBytes: func() uint64 {
			margin := storage.CapacitySafetyMargin(info.TotalBytes)
			if info.AvailableBytes <= margin {
				return 0
			}
			return info.AvailableBytes - margin
		}(),
		Filesystem: info.Filesystem,
		MountID:    info.MountID, MountSource: func() string {
			if redact {
				return redactSupportPath(info.MountSource)
			}
			return info.MountSource
		}(),
		Device: info.Device, Inode: info.Inode, EffectiveUID: info.EffectiveUID, EffectiveGID: info.EffectiveGID,
		CaseBehaviorKnown: info.CaseBehaviorKnown, CaseSensitive: info.CaseSensitive,
		LockHolder: lockInfo.Holder, LastCoordination: lastCoordination,
		MarkerUUID: markerUUID, MountFingerprint: info.MountFingerprint,
		NetworkFilesystem: info.NetworkFilesystem, RemovableLikely: info.RemovableLikely,
		CloudSyncProvider: info.CloudSyncProvider,
	}
}

func lifecycleAuditDTOs(events []storage.LifecycleAuditEvent, redact bool) []dto.LifecycleAuditEventDTO {
	items := make([]dto.LifecycleAuditEventDTO, 0, len(events))
	for _, event := range events {
		oldPath, newPath := event.OldPath, event.NewPath
		if redact {
			oldPath, newPath = redactSupportPath(oldPath), redactSupportPath(newPath)
		}
		items = append(items, dto.LifecycleAuditEventDTO{
			EventID: event.EventID, OccurredAt: event.OccurredAt, Actor: event.Actor, ActorUserID: event.ActorUserID,
			HostInstanceID: event.HostInstanceID, RequestID: event.RequestID, OperationID: event.OperationID,
			Action: event.Action, TargetType: event.TargetType, TargetID: event.TargetID, Source: event.Source,
			ConfirmationType: event.ConfirmationType, OldPath: oldPath, NewPath: newPath,
			Result: event.Result, FailureStage: event.FailureStage, Details: redactSupportDetails(event.Details, redact),
		})
	}
	return items
}

func redactSupportDetails(details []byte, redact bool) json.RawMessage {
	if !redact || len(details) == 0 {
		return details
	}
	var value any
	if err := json.Unmarshal(details, &value); err != nil {
		return json.RawMessage(`{"redacted":true}`)
	}
	value = redactSupportValue(value)
	encoded, err := json.Marshal(value)
	if err != nil {
		return json.RawMessage(`{"redacted":true}`)
	}
	return encoded
}

func redactSupportValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		for key, child := range typed {
			typed[key] = redactSupportValue(child)
		}
		return typed
	case []any:
		for index, child := range typed {
			typed[index] = redactSupportValue(child)
		}
		return typed
	case string:
		if containsSupportPath(typed) {
			return redactSupportPath(typed)
		}
		return typed
	default:
		return value
	}
}

func containsSupportPath(value string) bool {
	trimmed := strings.TrimSpace(value)
	if strings.HasPrefix(trimmed, "/") || strings.HasPrefix(trimmed, `\\`) {
		return true
	}
	if len(trimmed) >= 3 && trimmed[1] == ':' && (trimmed[2] == '\\' || trimmed[2] == '/') {
		return true
	}
	return supportPathPattern.MatchString(value)
}

// Support data is deliberately conservative: if a free-form string appears to
// contain an absolute path, redact the complete string. This prevents path
// fragments from surviving punctuation, URI, UNC, or Windows-drive forms where
// extracting only the path would be ambiguous and easy to get wrong.
var supportPathPattern = regexp.MustCompile(`(?i)(?:[a-z][a-z0-9+.-]*:/+|\\\\|(?:^|[[:space:]\(\[\{"'=,:;])[a-z]:[\\/]|(?:^|[[:space:]\(\[\{"'=,:;])/[^/])`)

func redactSupportPath(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	digest := sha256.Sum256([]byte(path))
	return "<redacted:" + hex.EncodeToString(digest[:6]) + ">"
}

type RepositoryScanService interface {
	RequestScan(ctx context.Context, repositoryID, trigger, requestedBy string) (scan.Receipt, error)
	GetScan(ctx context.Context, repositoryID, scanID string) (repo.RepositoryScan, error)
	GetLatestScan(ctx context.Context, repositoryID string) (repo.RepositoryScan, error)
	ListScans(ctx context.Context, repositoryID string, limit, offset int32) ([]repo.RepositoryScan, error)
	CancelScan(ctx context.Context, repositoryID, scanID string) (repo.RepositoryScan, error)
}

type RepositoryScanHandler struct {
	scanService      RepositoryScanService
	repoManager      storage.RepositoryManager
	bootstrapService bootstrapPhaseReader
}

type bootstrapPhaseReader interface {
	IsReady(ctx context.Context) (bool, error)
}

func NewRepositoryScanHandler(scanService RepositoryScanService, repoManager storage.RepositoryManager) *RepositoryScanHandler {
	return &RepositoryScanHandler{
		scanService: scanService,
		repoManager: repoManager,
	}
}

func (h *RepositoryScanHandler) SetBootstrapService(bootstrap bootstrapPhaseReader) {
	if h != nil {
		h.bootstrapService = bootstrap
	}
}

// CreateRepository creates a repository below an authorized Storage Location.
// @Summary Create repository
// @Description Create a repository in an explicit direct-child storage folder below a registered Storage Location. Empty storage_location_id selects the configured default. Existing .lumiliorepo targets are returned as structured recovery facts and are never opened implicitly.
// @Tags repositories
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param request body dto.CreateRepositoryRequestDTO true "Repository name"
// @Success 200 {object} dto.CreateRepositoryResponseDTO "Repository created successfully"
// @Failure 400 {object} api.ProblemResponse "Invalid request"
// @Failure 401 {object} api.ProblemResponse "Unauthorized"
// @Failure 403 {object} api.ProblemResponse "Forbidden"
// @Failure 409 {object} api.RepositoryCreateProblemResponse "Repository conflict or typed storage refusal (confirmation required, stale assessment, unsupported filesystem, not a mounted volume, observation unknown, permission denied, materialization required)"
// @Failure 500 {object} api.ProblemResponse "Internal server error"
// @Router /api/v1/storage/repositories [post]
func (h *RepositoryScanHandler) CreateRepository(c *gin.Context) {
	if h == nil || h.repoManager == nil {
		api.WriteProblem(c, api.Internal(errors.New("repository manager unavailable")))
		return
	}

	var req dto.CreateRepositoryRequestDTO
	if err := c.ShouldBindJSON(&req); err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}

	name := req.Name
	if err := storage.ValidateRepositoryName(name); err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}

	role := repositoryRoleFromRequest(req.Role)
	if role == dbtypes.RepoRolePrimary {
		api.WriteProblem(c, api.StatusProblem(http.StatusBadRequest, errors.New("primary repository must be created through setup")))
		return
	}
	directoryName := req.DirectoryName
	if role != dbtypes.RepoRolePrimary {
		if err := storage.ValidateRepositoryDirectoryName(directoryName); err != nil {
			api.WriteProblem(c, api.BadRequest(err))
			return
		}
	}
	actorOwnerID := adminIDFromContext(c)
	hostOwnerID, err := h.repoManager.HostOwnerID(c.Request.Context())
	if err != nil {
		api.WriteProblem(c, api.Internal(err))
		return
	}
	// Authenticated first-run setup always has an admin, but retain this
	// bootstrap fallback for a repository created before the primary pins the
	// Host Owner identity.
	if hostOwnerID == nil {
		hostOwnerID = actorOwnerID
	}
	requestID := strings.TrimSpace(c.GetHeader("Idempotency-Key"))
	if requestID == "" {
		requestID = uuid.NewString()
	}
	c.Header("Idempotency-Key", requestID)
	actor := "web:admin"
	if actorOwnerID != nil {
		actor = fmt.Sprintf("web:user:%d", *actorOwnerID)
	}
	result, err := h.repoManager.CreateRepository(c.Request.Context(), storage.CreateRepositorySpec{
		RequestID:         requestID,
		Actor:             actor,
		ActorUserID:       actorOwnerID,
		HostInstanceID:    lifecycleHostInstanceID(),
		Name:              name,
		DirectoryName:     directoryName,
		Role:              role,
		StorageLocationID: strings.TrimSpace(req.StorageLocationID),
		OwnerID:           hostOwnerID,
		StorageStrategy:   req.StorageStrategy,
		AssessmentToken:   req.AssessmentToken,
		AcknowledgedRisks: req.AcknowledgedRisks,
	})
	if err != nil {
		writeRepositoryCreateFailure(c, err)
		return
	}
	dbRepo := result.Repository

	api.JSONOK(c, dto.CreateRepositoryResponseDTO{
		Repository:        toRepositoryDTO(dbRepo),
		AcknowledgedRisks: storage.RiskCodes(result.AcknowledgedRisks),
	})
}

// CreatePrimaryRepository registers the initial primary repository during authenticated setup.
// @Summary Create primary repository during setup
// @Description Create the single primary repository when first-run setup has not completed. Returns 409 once setup is complete.
// @Tags setup
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param request body dto.SetupPrimaryRepositoryRequestDTO true "Primary repository"
// @Success 200 {object} dto.CreateRepositoryResponseDTO
// @Failure 409 {object} api.RepositoryCreateProblemResponse "Setup already completed, Repository conflict, or typed storage refusal"
// @Router /api/v1/setup/primary-repository [post]
func (h *RepositoryScanHandler) CreatePrimaryRepository(c *gin.Context) {
	if h == nil || h.repoManager == nil {
		api.WriteProblem(c, api.Internal(errors.New("repository manager unavailable")))
		return
	}
	if h.bootstrapService != nil {
		ready, err := h.bootstrapService.IsReady(c.Request.Context())
		if err != nil {
			api.WriteProblem(c, api.Internal(err))
			return
		}
		if ready {
			api.WriteProblem(c, api.StatusProblem(http.StatusConflict, storage.ErrPrimaryRepositoryExists))
			return
		}
	}
	var req dto.SetupPrimaryRepositoryRequestDTO
	if err := c.ShouldBindJSON(&req); err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}
	if err := storage.ValidateRepositoryName(req.Name); err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}
	actorOwnerID := adminIDFromContext(c)
	hostOwnerID, err := h.repoManager.HostOwnerID(c.Request.Context())
	if err != nil {
		api.WriteProblem(c, api.Internal(err))
		return
	}
	if hostOwnerID == nil {
		hostOwnerID = actorOwnerID
	}
	requestID := strings.TrimSpace(c.GetHeader("Idempotency-Key"))
	if requestID == "" {
		requestID = uuid.NewString()
	}
	c.Header("Idempotency-Key", requestID)
	actor := "web:setup"
	if actorOwnerID != nil {
		actor = fmt.Sprintf("web:user:%d", *actorOwnerID)
	}
	result, err := h.repoManager.CreateRepository(c.Request.Context(), storage.CreateRepositorySpec{
		RequestID:         requestID,
		Actor:             actor,
		ActorUserID:       actorOwnerID,
		HostInstanceID:    lifecycleHostInstanceID(),
		Name:              req.Name,
		Role:              dbtypes.RepoRolePrimary,
		OwnerID:           hostOwnerID,
		StorageStrategy:   req.StorageStrategy,
		AssessmentToken:   req.AssessmentToken,
		AcknowledgedRisks: req.AcknowledgedRisks,
	})
	if err != nil {
		if errors.Is(err, storage.ErrPrimaryRepositoryExists) {
			api.WriteProblem(c, api.StatusProblem(http.StatusConflict, err))
			return
		}
		writeRepositoryCreateFailure(c, err)
		return
	}
	api.JSONOK(c, dto.CreateRepositoryResponseDTO{
		Repository:        toRepositoryDTO(result.Repository),
		AcknowledgedRisks: storage.RiskCodes(result.AcknowledgedRisks),
	})
}

// AdoptPrimaryRepository registers the Repository already at the primary target as the Primary Repository.
// @Summary Adopt the existing Primary Repository during setup
// @Description Explicitly register the compatible, unregistered Repository found at the Default Storage Location's primary/ folder as this catalog's Primary Repository, keeping its identity and originals. The command binds to the setup primary target review: the expected Repository identity, the assessment token, and every reported risk acknowledged. Private state (Trash, Studio records, asset sidecars, unfinished uploads, interrupted writes, unknown files) is preserved by class under a recovery receipt; the initial scan restores each Asset's rating, liked flag, and user tags from its asset sidecar on proven content, while Albums, People, Events, and share links return only from a catalog backup. A missing layout is completed with empty directories only. Returns 409 once setup is complete, when the target is not adoptable, or with a typed storage refusal.
// @Tags setup
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param request body dto.AdoptPrimaryRepositoryRequestDTO true "Adoption bound to the setup review"
// @Success 200 {object} dto.AdoptPrimaryRepositoryResponseDTO
// @Failure 400 {object} api.ProblemResponse "Invalid request"
// @Failure 401 {object} api.ProblemResponse "Unauthorized"
// @Failure 403 {object} api.ProblemResponse "Forbidden"
// @Failure 409 {object} api.RepositoryCreateProblemResponse "Setup already completed, target not adoptable, layout obstructed, Repository conflict, or typed storage refusal"
// @Router /api/v1/setup/primary-repository/adopt [post]
func (h *RepositoryScanHandler) AdoptPrimaryRepository(c *gin.Context) {
	if h == nil || h.repoManager == nil {
		api.WriteProblem(c, api.Internal(errors.New("repository manager unavailable")))
		return
	}
	// No readiness short-circuit here: the journaled command answers a retry
	// of a completed adoption with its result (Idempotency-Key), and refuses
	// any new adoption once the primary exists.
	var req dto.AdoptPrimaryRepositoryRequestDTO
	if err := c.ShouldBindJSON(&req); err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}
	actorOwnerID := adminIDFromContext(c)
	if actorOwnerID == nil {
		api.WriteProblem(c, api.KnownProblem(problem.PermissionDenied, errors.New("setup adoption requires an administrator")))
		return
	}
	hostOwnerID, err := h.repoManager.HostOwnerID(c.Request.Context())
	if err != nil {
		api.WriteProblem(c, api.Internal(err))
		return
	}
	if hostOwnerID == nil {
		hostOwnerID = actorOwnerID
	}
	requestID := strings.TrimSpace(c.GetHeader("Idempotency-Key"))
	if requestID == "" {
		requestID = uuid.NewString()
	}
	c.Header("Idempotency-Key", requestID)
	result, err := h.repoManager.AdoptPrimaryRepository(c.Request.Context(), storage.AdoptPrimarySpec{
		RequestID:            requestID,
		Actor:                fmt.Sprintf("web:user:%d", *actorOwnerID),
		ActorUserID:          actorOwnerID,
		HostInstanceID:       lifecycleHostInstanceID(),
		OwnerID:              hostOwnerID,
		ExpectedRepositoryID: req.ExpectedRepositoryID,
		AssessmentToken:      req.AssessmentToken,
		AcknowledgedRisks:    req.AcknowledgedRisks,
	})
	if err != nil {
		switch {
		case errors.Is(err, storage.ErrSetupPrimaryNotAdoptable):
			api.WriteProblem(c, api.KnownProblem(problem.StorageAssessmentStale, err))
		case errors.Is(err, storage.ErrRepositoryLayoutObstructed):
			api.WriteProblem(c, api.KnownProblem(problem.StorageLayoutObstructed, err))
		case errors.Is(err, storage.ErrRepositoryOwnershipUnavailable):
			api.WriteProblem(c, api.KnownProblem(problem.StorageOwnershipUnavailable, err))
		case errors.Is(err, storage.ErrLifecycleRecoveryRequired):
			api.WriteProblem(c, api.KnownProblem(problem.StorageRecoveryRequired, err))
		case errors.Is(err, storage.ErrPrimaryRepositoryExists):
			api.WriteProblem(c, api.StatusProblem(http.StatusConflict, err))
		default:
			writeRepositoryCreateFailure(c, err)
		}
		return
	}
	api.JSONOK(c, dto.ToAdoptPrimaryRepositoryResponseDTO(result, toRepositoryDTO(result.Repository)))
}

// writeStorageAssessmentRefusal maps the one classifier's refusals and the
// consent gate's answers, shared by every command that is admitted by a
// create-target assessment (create, setup, candidate open and resolve).
func writeStorageAssessmentRefusal(c *gin.Context, err error) bool {
	var consent *storage.StorageRiskConfirmationError
	switch {
	case errors.As(err, &consent):
		api.WriteProblem(c, problem.NewStorageConfirmationRequired(err, storage.RiskCodes(consent.Risks), consent.Token))
	case errors.Is(err, storage.ErrRepositoryRiskConfirmationRequired):
		api.WriteProblem(c, problem.NewStorageConfirmationRequired(err, []string{}, ""))
	case errors.Is(err, storage.ErrStorageAssessmentStale):
		api.WriteProblem(c, api.KnownProblem(problem.StorageAssessmentStale, err))
	case errors.Is(err, storage.ErrStorageUnsupportedFilesystem):
		api.WriteProblem(c, api.KnownProblem(problem.StorageUnsupportedFilesystem, err))
	case errors.Is(err, storage.ErrRepositoryExistingTargetNotMountPoint):
		api.WriteProblem(c, api.KnownProblem(problem.StorageNotMountedVolume, err))
	case errors.Is(err, storage.ErrStoragePermissionDenied):
		api.WriteProblem(c, api.KnownProblem(problem.StoragePermissionDenied, err))
	case errors.Is(err, storage.ErrStorageMaterializationRequired), errors.Is(err, storage.ErrUnavailableCloudPlaceholder):
		// The bounded review and the command's deep preflight name the same
		// refusal: files that must be downloaded before Lumilio uses the tree.
		api.WriteProblem(c, api.KnownProblem(problem.StorageMaterializationRequired, err))
	case errors.Is(err, storage.ErrStorageObservationUnknown):
		api.WriteProblem(c, api.KnownProblem(problem.StorageObservationUnknown, err))
	default:
		return false
	}
	return true
}

// writeRepositoryCreateFailure maps every provisioning and assessment error of
// the create commands to its registered Problem. Typed storage refusals and
// the consent gate come first; Repository conflicts keep their stable
// conflict_type vocabulary.
func writeRepositoryCreateFailure(c *gin.Context, err error) {
	var conflict *storage.RepositoryConflictError
	var existing *storage.ExistingRepositoryFoundError
	var invalidMarker *storage.RepositoryMarkerInvalidError
	switch {
	case writeStorageAssessmentRefusal(c, err):
	case errors.Is(err, storage.ErrPrimaryRepositoryExists):
		writeRepositoryConflict(c, err, "primary_exists")
	case errors.Is(err, storage.ErrPrimaryRepositoryRequired):
		writeRepositoryConflict(c, err, "primary_required")
	case errors.Is(err, storage.ErrStorageLocationOffline):
		writeRepositoryConflict(c, err, "storage_location_offline")
	case errors.Is(err, storage.ErrStorageLocationInvalid):
		writeRepositoryConflict(c, err, "storage_location_invalid")
	case errors.Is(err, storage.ErrRepositoryExistsAtPath):
		api.WriteProblem(c, api.BadRequest(err))
	case errors.Is(err, storage.ErrInvalidRepositoryName):
		api.WriteProblem(c, api.BadRequest(err))
	case errors.Is(err, storage.ErrInvalidRepositoryDirectory):
		api.WriteProblem(c, api.BadRequest(err))
	case errors.Is(err, storage.ErrRepositoryDirectoryConflict):
		writeRepositoryConflict(c, err, "repository_directory_conflict")
	case errors.Is(err, storage.ErrRepositoryTargetNotEmpty):
		writeRepositoryConflict(c, err, "repository_target_not_empty")
	case errors.Is(err, storage.ErrRepositoryStorageNotWritable):
		api.WriteProblem(c, api.BadRequest(err))
	case errors.Is(err, storage.ErrPathNotAllowed):
		api.WriteProblem(c, api.BadRequest(err))
	case errors.As(err, &conflict):
		api.WriteProblem(c, problem.NewRepositoryConflict(err, "repository_identity", conflict.RepositoryID, conflict.Actions))
	case errors.As(err, &existing):
		api.WriteProblem(c, problem.NewRepositoryConflict(err, "existing_repository_found", existing.RepositoryID, existing.Actions()))
	case errors.As(err, &invalidMarker):
		api.WriteProblem(c, problem.NewRepositoryConflict(err, "repository_marker_invalid", "", invalidMarker.Actions()))
	default:
		api.WriteProblem(c, api.BadRequest(err))
	}
}

// AssessStorageTarget reviews a Repository create target without changing it.
// @Summary Assess a Repository create target
// @Description Read-only review of the direct-child folder a create command would use below a registered Storage Location: support, typed refusal, the risks the administrator must acknowledge, and the token those acknowledgements are bound to. Capacity changes keep the token valid; a changed mount, marker, or risk set invalidates it. No path is accepted or returned.
// @Tags repositories
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param request body dto.StorageAssessmentRequestDTO true "Create target"
// @Success 200 {object} dto.StorageAssessmentDTO
// @Failure 400 {object} api.ProblemResponse "Invalid request"
// @Failure 401 {object} api.ProblemResponse "Unauthorized"
// @Failure 403 {object} api.ProblemResponse "Forbidden"
// @Failure 409 {object} api.RepositoryConflictProblemResponse "Storage Location or storage folder conflict"
// @Failure 500 {object} api.ProblemResponse "Internal server error"
// @Router /api/v1/storage/assessments [post]
func (h *RepositoryScanHandler) AssessStorageTarget(c *gin.Context) {
	if h == nil || h.repoManager == nil {
		api.WriteProblem(c, api.Internal(errors.New("repository manager unavailable")))
		return
	}
	var req dto.StorageAssessmentRequestDTO
	if err := c.ShouldBindJSON(&req); err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}
	assessment, err := h.repoManager.AssessCreateTarget(c.Request.Context(), storage.AssessCreateTargetRequest{
		Intent:            storage.StorageIntent(req.Intent),
		StorageLocationID: strings.TrimSpace(req.StorageLocationID),
		DirectoryName:     req.DirectoryName,
	})
	if err != nil {
		writeRepositoryCreateFailure(c, err)
		return
	}
	api.JSONOK(c, dto.ToStorageAssessmentDTO(assessment))
}

// ListRepositoryCandidates classifies direct children of the configured default Storage Location.
// @Summary List repository candidates
// @Description Returns bounded direct-child facts for standalone and Docker workflows without accepting arbitrary filesystem paths.
// @Tags repositories
// @Produce json
// @Security BearerAuth
// @Success 200 {object} dto.ListRepositoryCandidatesResponseDTO
// @Router /api/v1/storage/candidates [get]
func (h *RepositoryScanHandler) ListRepositoryCandidates(c *gin.Context) {
	candidates, err := h.repoManager.ListDefaultRepositoryCandidates(c.Request.Context())
	if err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}
	items := make([]dto.RepositoryCandidateDTO, 0, len(candidates))
	for _, candidate := range candidates {
		items = append(items, dto.RepositoryCandidateDTO{
			DirectoryName: candidate.DirectoryName, Classification: candidate.Classification,
			RepositoryID: candidate.RepositoryID, Name: candidate.Name,
			Writable: candidate.Writable, MountPoint: candidate.MountPoint,
			CanCreate: candidate.CanCreate, CanOpen: candidate.CanOpen,
			AllowedResolutions: storage.HostActionResolutions(candidate.Actions),
			CapacityKnown:      candidate.CapacityKnown, TotalBytes: candidate.TotalBytes,
			AvailableBytes: candidate.AvailableBytes, Filesystem: candidate.Filesystem,
		})
	}
	api.JSONOK(c, dto.ListRepositoryCandidatesResponseDTO{Candidates: items})
}

// ResolveRepositoryCandidate applies an explicit moved-original or independent-copy decision to one bounded candidate.
// @Summary Resolve repository candidate identity
// @Description Resolves a same-identity direct child using user-facing decisions; no arbitrary filesystem path is accepted.
// @Tags repositories
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param Idempotency-Key header string false "Stable request identifier"
// @Param request body dto.ResolveRepositoryCandidateRequestDTO true "Repository candidate decision"
// @Success 200 {object} dto.RepositoryDTO
// @Failure 400 {object} api.ProblemResponse
// @Failure 409 {object} api.RepositoryCandidateProblemResponse "Confirmation required, stale assessment, typed storage refusal, Repository conflict, or a Repository command refusal"
// @Router /api/v1/storage/candidates/resolve [post]
func (h *RepositoryScanHandler) ResolveRepositoryCandidate(c *gin.Context) {
	var req dto.ResolveRepositoryCandidateRequestDTO
	if err := c.ShouldBindJSON(&req); err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}
	ownerID, err := h.repoManager.HostOwnerID(c.Request.Context())
	if err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}
	if ownerID == nil {
		api.WriteProblem(c, api.BadRequest(errors.New("Host Owner is unavailable")))
		return
	}
	requestID := strings.TrimSpace(c.GetHeader("Idempotency-Key"))
	if requestID == "" {
		requestID = uuid.NewString()
	}
	c.Header("Idempotency-Key", requestID)
	actor := "web:admin"
	if actorID := adminIDFromContext(c); actorID != nil {
		actor = fmt.Sprintf("web:user:%d", *actorID)
	}
	repository, err := h.repoManager.ResolveDefaultRepositoryCandidate(
		c.Request.Context(), req.DirectoryName, req.Resolution, ownerID,
		storage.LifecycleRequest{
			RequestID: requestID, Actor: actor, ActorUserID: adminIDFromContext(c), HostInstanceID: lifecycleHostInstanceID(),
			AssessmentToken: req.AssessmentToken, AcknowledgedRisks: req.AcknowledgedRisks,
		},
	)
	if err != nil {
		if writeStorageAssessmentRefusal(c, err) || writeRepositoryCommandFailure(c, err) {
			return
		}
		api.WriteProblem(c, api.BadRequest(err))
		return
	}
	api.JSONOK(c, toRepositoryDTO(repository))
}

// OpenRepositoryCandidate opens one validated direct child of the configured default Storage Location.
// @Summary Open repository candidate
// @Description Opens a valid .lumiliorepo by portable directory name. Prior repository-private state is preserved by class under a recovery receipt (Trash held, Studio records reassociated on proven content, staging and interrupted writes kept for export) before an authoritative initial scan, which restores each Asset's rating, liked flag, and user tags from its asset sidecar on proven content. Albums, People, Events, and share links return only from a catalog backup.
// @Tags repositories
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param Idempotency-Key header string false "Stable request identifier"
// @Param request body dto.OpenRepositoryCandidateRequestDTO true "Repository candidate"
// @Success 200 {object} dto.RepositoryDTO
// @Failure 400 {object} api.ProblemResponse
// @Failure 409 {object} api.RepositoryCandidateProblemResponse "Confirmation required, stale assessment, typed storage refusal, Repository conflict, or a Repository command refusal"
// @Router /api/v1/storage/candidates/open [post]
func (h *RepositoryScanHandler) OpenRepositoryCandidate(c *gin.Context) {
	var req dto.OpenRepositoryCandidateRequestDTO
	if err := c.ShouldBindJSON(&req); err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}
	if err := storage.ValidateRepositoryDirectoryName(req.DirectoryName); err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}
	ownerID, err := h.repoManager.HostOwnerID(c.Request.Context())
	if err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}
	if ownerID == nil {
		api.WriteProblem(c, api.BadRequest(errors.New("Host Owner is unavailable")))
		return
	}
	requestID := strings.TrimSpace(c.GetHeader("Idempotency-Key"))
	if requestID == "" {
		requestID = uuid.NewString()
	}
	c.Header("Idempotency-Key", requestID)
	actor := "web:admin"
	if actorID := adminIDFromContext(c); actorID != nil {
		actor = fmt.Sprintf("web:user:%d", *actorID)
	}
	repository, err := h.repoManager.OpenDefaultRepositoryCandidate(
		c.Request.Context(), req.DirectoryName, ownerID,
		storage.LifecycleRequest{
			RequestID: requestID, Actor: actor, ActorUserID: adminIDFromContext(c), HostInstanceID: lifecycleHostInstanceID(),
			AssessmentToken: req.AssessmentToken, AcknowledgedRisks: req.AcknowledgedRisks,
		},
	)
	if err != nil {
		var conflict *storage.RepositoryConflictError
		if errors.As(err, &conflict) {
			api.WriteProblem(c, problem.NewRepositoryConflict(err, "repository_identity", conflict.RepositoryID, conflict.Actions))
			return
		}
		if writeStorageAssessmentRefusal(c, err) || writeRepositoryCommandFailure(c, err) {
			return
		}
		api.WriteProblem(c, api.BadRequest(err))
		return
	}
	api.JSONOK(c, toRepositoryDTO(repository))
}

// writeRepositoryCommandFailure maps the typed refusals of the Repository
// commands (rename, detach, reconnect) to their Problems. Policy refusals
// carry the withheld action with its blockers and alternatives; barrier,
// ownership, identity, and original-online refusals are their own types.
// Anything else falls through to the caller.
func writeRepositoryCommandFailure(c *gin.Context, err error) bool {
	var unavailable *storage.RepositoryActionUnavailableError
	var locationUnavailable *storage.StorageLocationActionUnavailableError
	var collision *storage.PathKeyCollisionError
	switch {
	case errors.As(err, &collision):
		pairs := make([]problem.StorageNameCollisionPair, 0, len(collision.Examples))
		for _, pair := range collision.Examples {
			pairs = append(pairs, problem.StorageNameCollisionPair{First: pair.First, Second: pair.Second})
		}
		api.WriteProblem(c, problem.NewStorageNameCollision(err, collision.Count, pairs))
	case errors.Is(err, pathsemantics.ErrUnqualified):
		api.WriteProblem(c, api.KnownProblem(problem.StorageVolumeUnqualified, err))
	case errors.As(err, &unavailable):
		api.WriteProblem(c, problem.NewStorageActionUnavailable(err, string(unavailable.Action),
			storage.BlockerCodes(unavailable.Blockers), storage.AlternativeCodes(unavailable.Alternatives)))
	case errors.As(err, &locationUnavailable):
		api.WriteProblem(c, problem.NewStorageActionUnavailable(err, string(locationUnavailable.Action),
			storage.BlockerCodes(locationUnavailable.Blockers), storage.AlternativeCodes(locationUnavailable.Alternatives)))
	case errors.Is(err, storage.ErrLifecycleRequestConflict):
		api.WriteProblem(c, api.StatusProblem(http.StatusConflict, err))
	case errors.Is(err, storage.ErrLifecycleOperationRunning), errors.Is(err, storage.ErrRepositoryBusy):
		api.WriteProblem(c, api.KnownProblem(problem.StorageBusy, err))
	case errors.Is(err, storage.ErrRepositoryOwnershipUnavailable):
		api.WriteProblem(c, api.KnownProblem(problem.StorageOwnershipUnavailable, err))
	case errors.Is(err, storage.ErrRepositoryIDMismatch):
		api.WriteProblem(c, api.KnownProblem(problem.StorageIdentityMismatch, err))
	case errors.Is(err, storage.ErrLifecycleRecoveryRequired):
		api.WriteProblem(c, api.KnownProblem(problem.StorageRecoveryRequired, err))
	case errors.Is(err, storage.ErrRepositoryOriginalOnline), errors.Is(err, storage.ErrStorageLocationOriginalOnline):
		api.WriteProblem(c, api.KnownProblem(problem.StorageOriginalOnline, err))
	case errors.Is(err, storage.ErrRepositoryOffline):
		api.WriteProblem(c, api.KnownProblem(problem.RepositoryUnavailable, err))
	default:
		return false
	}
	return true
}

func toLifecycleReceiptDTO(receipt storage.LifecycleReceipt) dto.LifecycleReceiptDTO {
	return dto.LifecycleReceiptDTO{
		OperationID: receipt.OperationID, RequestID: receipt.RequestID,
		Kind: receipt.Kind, Status: receipt.Status, Replayed: receipt.Replayed,
	}
}

func writeRepositoryConflict(c *gin.Context, cause error, conflictType string) {
	api.WriteProblem(c, problem.NewRepositoryConflict(cause, conflictType, "", nil))
}

// QueueRepositoryScan queues a manual repository scan.
// @Summary Queue repository scan
// @Description Queue a full scan of a repository. A request joins a scan that is already queued.
// @Tags repositories
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param id path string true "Repository UUID"
// @Success 200 {object} dto.RepositoryScanQueuedDTO "Repository scan queued successfully"
// @Failure 400 {object} api.ProblemResponse "Invalid request"
// @Failure 401 {object} api.ProblemResponse "Unauthorized"
// @Failure 403 {object} api.ProblemResponse "Forbidden"
// @Router /api/v1/storage/repositories/{id}/verifications [post]
func (h *RepositoryScanHandler) QueueRepositoryScan(c *gin.Context) {
	if h == nil || h.scanService == nil {
		api.WriteProblem(c, api.Internal(errors.New("repository scan service unavailable")))
		return
	}

	user, ok := requireCurrentUser(c)
	if !ok {
		return
	}
	requestedBy := strings.TrimSpace(user.Username)
	if requestedBy == "" {
		requestedBy = strconv.Itoa(user.UserID)
	}

	result, err := h.scanService.RequestScan(c.Request.Context(), strings.TrimSpace(c.Param("id")), scan.TriggerManual, requestedBy)
	if err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}

	api.JSONOK(c, dto.RepositoryScanQueuedDTO{
		OperationID:  result.ScanID.String(),
		RepositoryID: result.RepositoryID.String(),
		Mode:         result.Trigger,
		Status:       result.Status,
		Inserted:     result.Inserted,
		Coalesced:    result.Coalesced,
	})
}

// GetRepositoryScan returns one durable scan operation by immutable ID.
// @Summary Get repository scan operation
// @Description Return one durable Repository scan operation by immutable operation ID.
// @Tags repositories
// @Produce json
// @Security BearerAuth
// @Param id path string true "Repository UUID"
// @Param operation_id path string true "Scan operation UUID"
// @Success 200 {object} dto.RepositoryScanRunDTO "Repository scan operation retrieved successfully"
// @Failure 404 {object} api.ProblemResponse "Scan operation not found"
// @Router /api/v1/storage/repositories/{id}/verifications/{operation_id} [get]
func (h *RepositoryScanHandler) GetRepositoryScan(c *gin.Context) {
	scanRun, err := h.scanService.GetScan(
		c.Request.Context(),
		strings.TrimSpace(c.Param("id")),
		strings.TrimSpace(c.Param("operation_id")),
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			api.WriteProblem(c, api.NotFound(err))
			return
		}
		api.WriteProblem(c, api.BadRequest(err))
		return
	}
	api.JSONOK(c, toRepositoryScanRunDTO(scanRun))
}

// CancelRepositoryScan durably requests cancellation of one exact operation.
// @Summary Cancel repository scan operation
// @Description Request cancellation of one exact Repository scan. A queued scan ends at once; a running scan stops at its next turn and marks nothing further missing.
// @Tags repositories
// @Produce json
// @Security BearerAuth
// @Param id path string true "Repository UUID"
// @Param operation_id path string true "Scan operation UUID"
// @Success 200 {object} dto.RepositoryScanRunDTO "Repository scan cancellation requested"
// @Failure 404 {object} api.ProblemResponse "Scan operation not found"
// @Router /api/v1/storage/repositories/{id}/verifications/{operation_id}/cancel [post]
func (h *RepositoryScanHandler) CancelRepositoryScan(c *gin.Context) {
	scanRun, err := h.scanService.CancelScan(
		c.Request.Context(),
		strings.TrimSpace(c.Param("id")),
		strings.TrimSpace(c.Param("operation_id")),
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			api.WriteProblem(c, api.NotFound(err))
			return
		}
		api.WriteProblem(c, api.BadRequest(err))
		return
	}
	api.JSONOK(c, toRepositoryScanRunDTO(scanRun))
}

// GetLatestRepositoryScan returns the latest scan run for a repository.
// @Summary Get latest repository scan
// @Description Return the latest scan run for a repository.
// @Tags repositories
// @Produce json
// @Security BearerAuth
// @Param id path string true "Repository UUID"
// @Success 200 {object} dto.RepositoryScanRunDTO "Latest repository scan retrieved successfully"
// @Failure 404 {object} api.ProblemResponse "No scan run found"
// @Router /api/v1/storage/repositories/{id}/verifications/latest [get]
func (h *RepositoryScanHandler) GetLatestRepositoryScan(c *gin.Context) {
	scanRun, err := h.scanService.GetLatestScan(c.Request.Context(), strings.TrimSpace(c.Param("id")))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			api.WriteProblem(c, api.NotFound(err))
			return
		}
		api.WriteProblem(c, api.BadRequest(err))
		return
	}
	api.JSONOK(c, toRepositoryScanRunDTO(scanRun))
}

// ListRepositoryScans lists recent scan runs for a repository.
// @Summary List repository scans
// @Description List recent scan runs for a repository.
// @Tags repositories
// @Produce json
// @Security BearerAuth
// @Param id path string true "Repository UUID"
// @Param limit query int false "Limit" default(20)
// @Param offset query int false "Offset" default(0)
// @Success 200 {object} dto.RepositoryScanRunListDTO "Repository scan runs retrieved successfully"
// @Router /api/v1/storage/repositories/{id}/verifications [get]
func (h *RepositoryScanHandler) ListRepositoryScans(c *gin.Context) {
	limit := parseInt32Query(c, "limit", 20)
	offset := parseInt32Query(c, "offset", 0)
	scans, err := h.scanService.ListScans(c.Request.Context(), strings.TrimSpace(c.Param("id")), limit, offset)
	if err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}
	items := make([]dto.RepositoryScanRunDTO, 0, len(scans))
	for _, scanRun := range scans {
		items = append(items, toRepositoryScanRunDTO(scanRun))
	}
	api.JSONOK(c, dto.RepositoryScanRunListDTO{Scans: items})
}

// PostLocationDetachImpact previews catalog impact of detaching a Storage Location registration.
// @Summary Preview Storage Location detach impact
// @Tags storage
// @Produce json
// @Security BearerAuth
// @Param id path string true "Storage Location UUID"
// @Success 200 {object} dto.StorageLocationRemovalImpactDTO
// @Router /api/v1/storage/locations/{id}/detach-impact [post]
func (h *RepositoryScanHandler) PostLocationDetachImpact(c *gin.Context) {
	id := strings.TrimSpace(c.Param("id"))
	impact, err := h.repoManager.PreviewStorageLocationRemoval(c.Request.Context(), id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			api.WriteProblem(c, api.NotFound(err))
			return
		}
		api.WriteProblem(c, api.Internal(err))
		return
	}
	api.JSONOK(c, dto.StorageLocationRemovalImpactDTO{
		StorageLocationID:    impact.StorageLocationID,
		StorageLocationName:  impact.StorageLocationName,
		Kind:                 string(impact.Kind),
		RepositoryCount:      impact.RepositoryCount,
		ActiveOperationCount: impact.ActiveOperationCount,
		CanRemove:            impact.CanRemove,
		BlockingReason:       impact.BlockingReason,
		FilesPreserved:       impact.FilesPreserved,
	})
}

// DetachLocation removes an eligible Storage Location registration.
// @Summary Detach Storage Location registration
// @Description Remove an empty, idle external Storage Location from Lumilio. Original files are preserved.
// @Tags storage
// @Produce json
// @Security BearerAuth
// @Param id path string true "Storage Location UUID"
// @Success 200 {object} api.SuccessResponse
// @Router /api/v1/storage/locations/{id}/detach [post]
func (h *RepositoryScanHandler) DetachLocation(c *gin.Context) {
	h.deleteStorageLocation(c)
}

func (h *RepositoryScanHandler) deleteStorageLocation(c *gin.Context) {
	id := strings.TrimSpace(c.Param("id"))
	if _, err := h.repoManager.GetStorageLocation(c.Request.Context(), id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			api.WriteProblem(c, api.NotFound(err))
		} else {
			api.WriteProblem(c, api.BadRequest(err))
		}
		return
	}
	requestID, actor := lifecycleRequestFromWeb(c)
	if err := h.repoManager.DeleteStorageLocation(c.Request.Context(), id, storage.LifecycleRequest{RequestID: requestID, Actor: actor, ActorUserID: adminIDFromContext(c), HostInstanceID: lifecycleHostInstanceID()}); err != nil {
		if errors.Is(err, storage.ErrStorageLocationNotRemovable) ||
			errors.Is(err, storage.ErrStorageLocationInUse) || errors.Is(err, storage.ErrRepositoryBusy) {
			api.WriteProblem(c, api.StatusProblem(http.StatusConflict, err))
			return
		}
		api.WriteProblem(c, api.Internal(err))
		return
	}
	api.JSONOK(c, api.SuccessResponse{Message: "Storage Location registration removed; files were preserved"})
}

// PostRepositoryDetachImpact previews catalog data removed by repository detach.
// @Summary Preview repository detach impact
// @Tags storage
// @Produce json
// @Security BearerAuth
// @Param id path string true "Repository UUID"
// @Success 200 {object} dto.RepositoryRemovalImpactDTO
// @Router /api/v1/storage/repositories/{id}/detach-impact [post]
func (h *RepositoryScanHandler) PostRepositoryDetachImpact(c *gin.Context) {
	h.getRepositoryRemovalImpact(c)
}

func (h *RepositoryScanHandler) getRepositoryRemovalImpact(c *gin.Context) {
	impact, err := h.repoManager.PreviewRepositoryRemoval(c.Request.Context(), strings.TrimSpace(c.Param("id")))
	if err != nil {
		api.WriteProblem(c, api.NotFound(err))
		return
	}
	api.JSONOK(c, dto.RepositoryRemovalImpactDTO{
		RepositoryID: impact.RepositoryID, RepositoryName: impact.RepositoryName,
		AssetCount: impact.AssetCount, CatalogMediaBytes: impact.CatalogMediaBytes,
		AlbumCount: impact.AlbumCount, ActiveTaskCount: impact.ActiveTaskCount,
		CloudImportCount:  impact.CloudImportCount,
		PrivateStateBytes: impact.PrivateStateBytes, PrivateStateFound: impact.PrivateStateFound,
		FilesPreserved: true,
	})
}

// RenameRepository changes only a repository's mutable display name.
// @Summary Rename repository
// @Description Change the display name without changing identity, path, storage strategy, duplicate handling, owner, role, or root.
// @Tags repositories
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param id path string true "Repository UUID"
// @Param request body dto.RenameRepositoryRequestDTO true "New display name"
// @Success 200 {object} dto.RenameRepositoryResponseDTO
// @Failure 400 {object} api.ProblemResponse
// @Failure 404 {object} api.ProblemResponse
// @Failure 409 {object} api.RepositoryCommandProblemResponse "Action withheld by the role-aware policy, Repository busy, ownership held elsewhere, identity mismatch, or a reused Idempotency-Key with another payload"
// @Router /api/v1/storage/repositories/{id}/rename [post]
func (h *RepositoryScanHandler) RenameRepository(c *gin.Context) {
	id := strings.TrimSpace(c.Param("id"))
	var request dto.RenameRepositoryRequestDTO
	if err := c.ShouldBindJSON(&request); err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}
	requestID, actor := lifecycleRequestFromWeb(c)
	renamed, err := h.repoManager.RenameRepository(c.Request.Context(), id, request.Name, storage.LifecycleRequest{
		RequestID: requestID, Actor: actor, ActorUserID: adminIDFromContext(c), HostInstanceID: lifecycleHostInstanceID(),
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			api.WriteProblem(c, api.NotFound(err))
			return
		}
		if writeRepositoryCommandFailure(c, err) {
			return
		}
		api.WriteProblem(c, api.BadRequest(err))
		return
	}
	api.JSONOK(c, dto.RenameRepositoryResponseDTO{
		Repository: toRepositoryDTO(&renamed.Repository), Operation: toLifecycleReceiptDTO(renamed.Receipt),
	})
}

// DetachRepository removes a non-primary repository registration.
// @Summary Detach repository registration
// @Description Remove a non-primary repository registration after an exact repository-name confirmation. Original media remains on disk.
// @Tags storage
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param id path string true "Repository UUID"
// @Param request body dto.RemoveRepositoryRequestDTO true "Exact repository-name confirmation"
// @Success 200 {object} dto.DetachRepositoryResponseDTO
// @Failure 400 {object} api.ProblemResponse
// @Failure 404 {object} api.ProblemResponse
// @Failure 409 {object} api.RepositoryCommandProblemResponse "Action withheld by the role-aware policy (the Primary is protected), Repository busy, or a reused Idempotency-Key with another payload"
// @Router /api/v1/storage/repositories/{id}/detach [post]
func (h *RepositoryScanHandler) DetachRepository(c *gin.Context) {
	h.detachRepository(c)
}

func (h *RepositoryScanHandler) detachRepository(c *gin.Context) {
	id := strings.TrimSpace(c.Param("id"))
	var req dto.RemoveRepositoryRequestDTO
	if err := c.ShouldBindJSON(&req); err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}
	requestID, actor := lifecycleRequestFromWeb(c)
	request := storage.LifecycleRequest{RequestID: requestID, Actor: actor, ActorUserID: adminIDFromContext(c), HostInstanceID: lifecycleHostInstanceID()}

	existing, err := h.repoManager.GetRepository(id)
	if err != nil {
		// A retry after a completed detach finds no row; the journal answers it.
		if receipt, replayErr := h.repoManager.RemoveRepository(c.Request.Context(), id, request); replayErr == nil && receipt.Replayed {
			api.JSONOK(c, dto.DetachRepositoryResponseDTO{Operation: toLifecycleReceiptDTO(receipt), FilesPreserved: true})
			return
		}
		api.WriteProblem(c, api.NotFound(err))
		return
	}
	if req.ConfirmationName != existing.Name {
		api.WriteProblem(c, api.BadRequest(errors.New("repository name confirmation does not match")))
		return
	}
	receipt, err := h.repoManager.RemoveRepository(c.Request.Context(), id, request)
	if err != nil {
		if writeRepositoryCommandFailure(c, err) {
			return
		}
		api.WriteProblem(c, api.Internal(err))
		return
	}
	api.JSONOK(c, dto.DetachRepositoryResponseDTO{Operation: toLifecycleReceiptDTO(receipt), FilesPreserved: true})
}

func lifecycleRequestFromWeb(c *gin.Context) (string, string) {
	requestID := strings.TrimSpace(c.GetHeader("Idempotency-Key"))
	if requestID == "" {
		requestID = uuid.NewString()
	}
	c.Header("Idempotency-Key", requestID)
	actor := "web:admin"
	if id := adminIDFromContext(c); id != nil {
		actor = fmt.Sprintf("web:user:%d", *id)
	}
	return requestID, actor
}

func lifecycleHostInstanceID() string {
	host, err := os.Hostname()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(host)
}

func repositoryRoleFromRequest(raw string) dbtypes.RepoRole {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case string(dbtypes.RepoRolePrimary):
		return dbtypes.RepoRolePrimary
	default:
		return dbtypes.RepoRoleRegular
	}
}

func firstNonEmptyString(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func toRepositoryDTO(repository *repo.Repository) dto.RepositoryDTO {
	if repository == nil {
		return dto.RepositoryDTO{}
	}

	return dto.RepositoryDTO{
		ID:                repository.RepoID.String(),
		Name:              repository.Name,
		Path:              repository.Path,
		Role:              string(repository.Role),
		IsPrimary:         repository.Role == dbtypes.RepoRolePrimary,
		StorageLocationID: repository.StorageLocationID.String(),
		Reachability:      string(repository.Reachability),
		Activity:          string(repository.Activity),
		DefaultOwnerID:    repository.DefaultOwnerID,
		StorageStrategy:   repository.Config.StorageStrategy,
		LocalSettings: dto.RepositoryLocalSettings{
			HandleDuplicateFilenames: repository.Config.LocalSettings.HandleDuplicateFilenames,
		},
	}
}

func parseInt32Query(c *gin.Context, key string, fallback int32) int32 {
	raw := strings.TrimSpace(c.Query(key))
	if raw == "" {
		return fallback
	}
	value, err := strconv.Atoi(raw)
	if err != nil {
		return fallback
	}
	return int32(value)
}

func toRepositoryScanRunDTO(scanRun repo.RepositoryScan) dto.RepositoryScanRunDTO {
	var startedAt *time.Time
	if scanRun.StartedAt.Valid {
		t := scanRun.StartedAt.Time
		startedAt = &t
	}
	var finishedAt *time.Time
	if scanRun.FinishedAt.Valid {
		t := scanRun.FinishedAt.Time
		finishedAt = &t
	}
	var operationProblem *problem.Reference
	switch scanRun.Status {
	case scan.StatusFailed:
		value := problem.ReferenceFor(problem.RepositoryScanFailed, scanRun.ScanID.String(), true)
		operationProblem = &value
	case scan.StatusOffline:
		value := problem.ReferenceFor(problem.RepositoryScanIncomplete, scanRun.ScanID.String(), true)
		operationProblem = &value
	}
	return dto.RepositoryScanRunDTO{
		OperationID: scanRun.ScanID.String(), RepositoryID: scanRun.RepositoryID.String(),
		Mode: scanRun.Trigger, RequestedBy: scanRun.RequestedBy, ScopePath: scanRun.ScopePath,
		Status: scanRun.Status, CreatedAt: scanRun.CreatedAt.Time, StartedAt: startedAt, FinishedAt: finishedAt,
		Seen: scanRun.Seen, NewEntries: scanRun.NewEntries, Changed: scanRun.Changed,
		Hashed: scanRun.Hashed, BytesHashed: scanRun.BytesHashed, Missing: scanRun.Missing,
		Restored: scanRun.Restored, Moved: scanRun.Moved, Deferred: scanRun.Deferred, Errors: scanRun.Errors,
		CancellationRequested: scanRun.CancellationRequested != 0,
		Problem:               operationProblem,
	}
}
