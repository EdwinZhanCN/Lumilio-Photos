package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"server/internal/api"
	"server/internal/api/dto"
	"server/internal/api/httpx"
	"server/internal/api/problem"
	"server/internal/auth"
	"server/internal/catalog/dbtypes"
	"server/internal/catalog/repo"
	"server/internal/ingest/cloud"
	"server/internal/storage"
)

// CloudHandler handles cloud credential and import endpoints.
type CloudHandler struct {
	cloudService cloud.CloudSyncService
}

// NewCloudHandler creates a CloudHandler.
func NewCloudHandler(cloudService cloud.CloudSyncService) *CloudHandler {
	return &CloudHandler{cloudService: cloudService}
}

// ListProviders returns available cloud providers.
// @Summary List cloud providers
// @Description List cloud provider descriptors for credential creation.
// @Tags cloud
// @Produce json
// @Security BearerAuth
// @Success 200 {object} dto.ListCloudProvidersResponse "Provider list"
// @Failure 401 {object} api.ProblemResponse "Unauthorized"
// @Failure 500 {object} api.ProblemResponse "Internal server error"
// @Router /api/v1/cloud/providers [get]
func (h *CloudHandler) ListProviders(c *gin.Context) {
	if _, ok := requireCurrentUser(c); !ok {
		return
	}

	providers, err := h.cloudService.ListProviders(c.Request.Context())
	if err != nil {
		api.WriteProblem(c, api.Internal(err))
		return
	}

	items := make([]dto.CloudProviderDTO, 0, len(providers))
	for _, provider := range providers {
		items = append(items, toCloudProviderDTO(provider))
	}
	api.JSONOK(c, dto.ListCloudProvidersResponse{Providers: items})
}

// ListCredentials returns all saved cloud credentials.
// @Summary List cloud credentials
// @Description List the current user's cloud credentials without exposing secrets. Administrators receive all credentials.
// @Tags cloud
// @Produce json
// @Security BearerAuth
// @Success 200 {object} dto.ListCloudCredentialsResponse "Credential list"
// @Failure 401 {object} api.ProblemResponse "Unauthorized"
// @Failure 500 {object} api.ProblemResponse "Internal server error"
// @Router /api/v1/cloud/credentials [get]
func (h *CloudHandler) ListCredentials(c *gin.Context) {
	user, ok := requireCurrentUser(c)
	if !ok {
		return
	}

	credentials, err := h.cloudService.ListCredentials(c.Request.Context(), cloudCredentialAccess(user))
	if err != nil {
		api.WriteProblem(c, api.Internal(err))
		return
	}

	items := make([]dto.CloudCredentialDTO, 0, len(credentials))
	for _, credential := range credentials {
		items = append(items, toCloudCredentialDTO(credential, h.cloudService.ProviderTitle(cloud.ProviderKind(credential.Provider))))
	}
	api.JSONOK(c, dto.ListCloudCredentialsResponse{Credentials: items})
}

// CreateCredential initiates cloud credential creation.
// @Summary Create cloud credential
// @Description Authenticate with a cloud provider and save a user-owned, repo-reusable credential. Provider-specific challenges return auth_status=challenge_required.
// @Tags cloud
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param request body dto.CreateCloudCredentialRequest true "Cloud credential"
// @Success 200 {object} dto.CreateCloudCredentialResponse "Credential creation result"
// @Failure 400 {object} api.ProblemResponse "Invalid request"
// @Failure 401 {object} api.ProblemResponse "Unauthorized"
// @Failure 403 {object} api.ProblemResponse "Credential belongs to another user"
// @Failure 500 {object} api.ProblemResponse "Internal server error"
// @Router /api/v1/cloud/credentials [post]
func (h *CloudHandler) CreateCredential(c *gin.Context) {
	user, ok := requireCurrentUser(c)
	if !ok {
		return
	}

	var req dto.CreateCloudCredentialRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()

	result, err := h.cloudService.CreateCredential(ctx, cloud.CreateCloudCredentialInput{
		Provider:    cloud.ProviderKind(req.Provider),
		DisplayName: req.DisplayName,
		Inputs:      req.Inputs,
		Access:      cloudCredentialAccess(user),
	})
	if err != nil {
		writeCloudAccessError(c, err, "Failed to create cloud credential")
		return
	}

	api.JSONOK(c, dto.CreateCloudCredentialResponse{
		Credential: toCloudCredentialDTO(result.Credential, h.cloudService.ProviderTitle(cloud.ProviderKind(result.Credential.Provider))),
		AuthStatus: result.AuthStatus,
		Challenge:  toCloudAuthChallengeDTO(result.Challenge),
	})
}

// VerifyCredentialAuthChallenge submits provider-specific challenge inputs.
// @Summary Verify cloud credential challenge
// @Description Submit challenge inputs to complete cloud credential creation.
// @Tags cloud
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param id path string true "Credential UUID"
// @Param request body dto.VerifyCloudAuthChallengeRequest true "Challenge inputs"
// @Success 200 {object} dto.VerifyCloudAuthChallengeResponse "Challenge verified successfully"
// @Failure 400 {object} api.ProblemResponse "Invalid request"
// @Failure 401 {object} api.ProblemResponse "Unauthorized"
// @Failure 403 {object} api.ProblemResponse "Credential belongs to another user"
// @Failure 500 {object} api.ProblemResponse "Internal server error"
// @Router /api/v1/cloud/credentials/{id}/auth-challenge [post]
func (h *CloudHandler) VerifyCredentialAuthChallenge(c *gin.Context) {
	user, ok := requireCurrentUser(c)
	if !ok {
		return
	}

	credentialID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}

	var req dto.VerifyCloudAuthChallengeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()

	result, err := h.cloudService.VerifyCredentialChallenge(ctx, cloud.VerifyCredentialChallengeInput{
		CredentialID: credentialID,
		Inputs:       req.Inputs,
		Access:       cloudCredentialAccess(user),
	})
	if err != nil {
		writeCloudAccessError(c, err, "Cloud credential challenge verification failed")
		return
	}

	api.JSONOK(c, dto.VerifyCloudAuthChallengeResponse{
		Credential: toCloudCredentialDTO(result.Credential, h.cloudService.ProviderTitle(cloud.ProviderKind(result.Credential.Provider))),
		AuthStatus: result.AuthStatus,
	})
}

// DisconnectCredential disconnects a cloud credential without deleting it.
// @Summary Disconnect cloud credential
// @Description Pause a cloud credential so it cannot start new imports. Can be reconnected later.
// @Tags cloud
// @Produce json
// @Security BearerAuth
// @Param id path string true "Credential UUID"
// @Success 200 {object} httpx.SuccessResponse "Credential disconnected"
// @Failure 400 {object} api.ProblemResponse "Invalid request"
// @Failure 401 {object} api.ProblemResponse "Unauthorized"
// @Failure 403 {object} api.ProblemResponse "Credential belongs to another user"
// @Failure 500 {object} api.ProblemResponse "Internal server error"
// @Router /api/v1/cloud/credentials/{id}/disconnect [post]
func (h *CloudHandler) DisconnectCredential(c *gin.Context) {
	user, ok := requireCurrentUser(c)
	if !ok {
		return
	}

	credentialID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}

	if err := h.cloudService.DisconnectCredential(c.Request.Context(), credentialID, cloudCredentialAccess(user)); err != nil {
		writeCloudAccessError(c, err, "Failed to disconnect credential")
		return
	}

	api.JSONOK(c, httpx.SuccessResponse{Message: "credential disconnected"})
}

// ReconnectCredential re-authenticates a disconnected or errored credential.
// @Summary Reconnect cloud credential
// @Description Re-authenticate a disconnected or errored credential. If no password is provided, attempts to reuse the existing session.
// @Tags cloud
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param id path string true "Credential UUID"
// @Param request body dto.ReconnectCloudCredentialRequest true "Reconnect inputs"
// @Success 200 {object} dto.CreateCloudCredentialResponse "Reconnect result"
// @Failure 400 {object} api.ProblemResponse "Invalid request"
// @Failure 401 {object} api.ProblemResponse "Unauthorized"
// @Failure 403 {object} api.ProblemResponse "Credential belongs to another user"
// @Failure 500 {object} api.ProblemResponse "Internal server error"
// @Router /api/v1/cloud/credentials/{id}/reconnect [post]
func (h *CloudHandler) ReconnectCredential(c *gin.Context) {
	user, ok := requireCurrentUser(c)
	if !ok {
		return
	}

	credentialID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}

	var req dto.ReconnectCloudCredentialRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()

	result, err := h.cloudService.ReconnectCredential(ctx, cloud.ReconnectCredentialInput{
		CredentialID: credentialID,
		Inputs:       req.Inputs,
		Access:       cloudCredentialAccess(user),
	})
	if err != nil {
		writeCloudAccessError(c, err, "Failed to reconnect credential")
		return
	}

	api.JSONOK(c, dto.CreateCloudCredentialResponse{
		Credential: toCloudCredentialDTO(result.Credential, h.cloudService.ProviderTitle(cloud.ProviderKind(result.Credential.Provider))),
		AuthStatus: result.AuthStatus,
		Challenge:  toCloudAuthChallengeDTO(result.Challenge),
	})
}

// RemoveCredential permanently deletes a cloud credential.
// @Summary Remove cloud credential
// @Description Permanently delete a cloud credential, its session data, and unbind associated repositories.
// @Tags cloud
// @Produce json
// @Security BearerAuth
// @Param id path string true "Credential UUID"
// @Success 200 {object} httpx.SuccessResponse "Credential removed"
// @Failure 400 {object} api.ProblemResponse "Invalid request"
// @Failure 401 {object} api.ProblemResponse "Unauthorized"
// @Failure 403 {object} api.ProblemResponse "Credential belongs to another user"
// @Failure 500 {object} api.ProblemResponse "Internal server error"
// @Router /api/v1/cloud/credentials/{id} [delete]
func (h *CloudHandler) RemoveCredential(c *gin.Context) {
	user, ok := requireCurrentUser(c)
	if !ok {
		return
	}

	credentialID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}

	if err := h.cloudService.RemoveCredential(c.Request.Context(), credentialID, cloudCredentialAccess(user)); err != nil {
		writeCloudAccessError(c, err, "Failed to remove credential")
		return
	}

	api.JSONOK(c, httpx.SuccessResponse{Message: "credential removed"})
}

// StartRepositoryImport starts a cloud import for a repository's binding.
// @Summary Start repository cloud import
// @Description Start an import run for the repository's configured cloud credential.
// @Tags cloud
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param id path string true "Repository UUID"
// @Param request body dto.StartRepositoryCloudImportRequest false "Cloud source selection"
// @Success 200 {object} dto.StartCloudImportResponse "Import started"
// @Failure 400 {object} api.ProblemResponse "Invalid request"
// @Failure 401 {object} api.ProblemResponse "Unauthorized"
// @Failure 500 {object} api.ProblemResponse "Internal server error"
// @Router /api/v1/repositories/{id}/cloud/import [post]
func (h *CloudHandler) StartRepositoryImport(c *gin.Context) {
	user, ok := requireAdminUser(c)
	if !ok {
		return
	}

	repositoryID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}

	var req dto.StartRepositoryCloudImportRequest
	if c.Request.ContentLength != 0 {
		if err := c.ShouldBindJSON(&req); err != nil {
			api.WriteProblem(c, api.BadRequest(err))
			return
		}
	}
	var credentialID uuid.UUID
	if req.CredentialID != "" {
		credentialID, err = uuid.Parse(req.CredentialID)
		if err != nil {
			api.WriteProblem(c, api.BadRequest(err))
			return
		}
	}
	runID, err := h.cloudService.StartRepositoryImport(c.Request.Context(), cloud.StartRepositoryImportInput{
		RepositoryID: repositoryID,
		CredentialID: credentialID,
		Access:       cloudCredentialAccess(user),
	})
	if err != nil {
		if writeUploadAdmissionError(c, err) {
			return
		}
		api.WriteProblem(c, api.Internal(err))
		return
	}

	run, err := h.cloudService.GetImportRun(c.Request.Context(), runID, cloudCredentialAccess(user))
	if err != nil {
		api.WriteProblem(c, api.Internal(err))
		return
	}
	api.JSONOK(c, dto.StartCloudImportResponse{Run: toCloudImportRunDTO(run)})
}

// BindRepositoryCloudSource binds a credential and starts its first import.
// @Summary Bind a cloud source to a repository
// @Description Bind one user-owned credential plus remote scope to an existing repository and start an independent import run.
// @Tags cloud
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param id path string true "Repository UUID"
// @Param request body dto.BindRepositoryCloudSourceRequest true "Cloud source"
// @Success 200 {object} dto.StartCloudImportResponse "Source bound and import started"
// @Router /api/v1/repositories/{id}/cloud/sources [post]
func (h *CloudHandler) BindRepositoryCloudSource(c *gin.Context) {
	user, ok := requireAdminUser(c)
	if !ok {
		return
	}
	repositoryID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}
	var req dto.BindRepositoryCloudSourceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}
	credentialID, err := uuid.Parse(req.CredentialID)
	if err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}
	runID, err := h.cloudService.BindRepositoryCredentialAndStartImport(c.Request.Context(), cloud.BindRepositoryCredentialInput{
		RepositoryID: repositoryID,
		CredentialID: credentialID,
		RemoteScope:  req.RemoteScope,
		Access:       cloudCredentialAccess(user),
	})
	if err != nil {
		writeCloudAccessError(c, err, "Failed to bind cloud source")
		return
	}
	run, err := h.cloudService.GetImportRun(c.Request.Context(), runID, cloudCredentialAccess(user))
	if err != nil {
		api.WriteProblem(c, api.Internal(err))
		return
	}
	api.JSONOK(c, dto.StartCloudImportResponse{Run: toCloudImportRunDTO(run)})
}

// GetRepositoryCloudStatus returns cloud binding and latest import status for a repository.
// @Summary Get repository cloud status
// @Description Return cloud credential binding and latest import run for a repository.
// @Tags cloud
// @Produce json
// @Security BearerAuth
// @Param id path string true "Repository UUID"
// @Success 200 {object} dto.RepositoryCloudStatusDTO "Repository cloud status"
// @Failure 400 {object} api.ProblemResponse "Invalid request"
// @Failure 401 {object} api.ProblemResponse "Unauthorized"
// @Failure 500 {object} api.ProblemResponse "Internal server error"
// @Router /api/v1/repositories/{id}/cloud [get]
func (h *CloudHandler) GetRepositoryCloudStatus(c *gin.Context) {
	user, ok := requireAdminUser(c)
	if !ok {
		return
	}

	repositoryID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}

	status, err := h.cloudService.GetRepositoryCloudStatus(c.Request.Context(), repositoryID, cloudCredentialAccess(user))
	if err != nil {
		api.WriteProblem(c, api.Internal(err))
		return
	}
	api.JSONOK(c, toRepositoryCloudStatusDTO(status, h.cloudService))
}

// GetImportRun returns a cloud import run.
// @Summary Get cloud import run
// @Description Return a cloud import run by ID.
// @Tags cloud
// @Produce json
// @Security BearerAuth
// @Param id path string true "Import run UUID"
// @Success 200 {object} dto.CloudImportRunDTO "Import run"
// @Failure 400 {object} api.ProblemResponse "Invalid request"
// @Failure 401 {object} api.ProblemResponse "Unauthorized"
// @Failure 403 {object} api.ProblemResponse "Import run belongs to another user"
// @Failure 500 {object} api.ProblemResponse "Internal server error"
// @Router /api/v1/cloud/import-runs/{id} [get]
func (h *CloudHandler) GetImportRun(c *gin.Context) {
	user, ok := requireCurrentUser(c)
	if !ok {
		return
	}

	runID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}

	run, err := h.cloudService.GetImportRun(c.Request.Context(), runID, cloudCredentialAccess(user))
	if err != nil {
		writeCloudAccessError(c, err, "Failed to load cloud import run")
		return
	}
	api.JSONOK(c, toCloudImportRunDTO(run))
}

// CancelImportRun durably cancels one exact cloud import receipt.
// @Summary Cancel cloud import run
// @Tags cloud
// @Produce json
// @Security BearerAuth
// @Param id path string true "Import run UUID"
// @Success 200 {object} dto.CloudImportRunDTO "Cancelled run"
// @Router /api/v1/cloud/import-runs/{id}/cancel [post]
func (h *CloudHandler) CancelImportRun(c *gin.Context) {
	user, ok := requireCurrentUser(c)
	if !ok {
		return
	}
	runID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}
	run, err := h.cloudService.CancelImportRun(c.Request.Context(), runID, cloudCredentialAccess(user))
	if err != nil {
		writeCloudAccessError(c, err, "Failed to cancel cloud import run")
		return
	}
	api.JSONOK(c, toCloudImportRunDTO(run))
}

// ResumeImportRun starts a new receipt from an interrupted, failed, or cancelled run.
// @Summary Resume cloud import run
// @Tags cloud
// @Produce json
// @Security BearerAuth
// @Param id path string true "Import run UUID"
// @Success 200 {object} dto.StartCloudImportResponse "Resumed import"
// @Router /api/v1/cloud/import-runs/{id}/resume [post]
func (h *CloudHandler) ResumeImportRun(c *gin.Context) {
	user, ok := requireCurrentUser(c)
	if !ok {
		return
	}
	runID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}
	resumedID, err := h.cloudService.ResumeImportRun(c.Request.Context(), runID, cloudCredentialAccess(user))
	if err != nil {
		writeCloudAccessError(c, err, "Failed to resume cloud import run")
		return
	}
	run, err := h.cloudService.GetImportRun(c.Request.Context(), resumedID, cloudCredentialAccess(user))
	if err != nil {
		api.WriteProblem(c, api.Internal(err))
		return
	}
	api.JSONOK(c, dto.StartCloudImportResponse{Run: toCloudImportRunDTO(run)})
}

// TriggerSync is kept temporarily as an explicit deprecation response.
// @Summary Deprecated cloud sync endpoint
// @Description Deprecated. Use repo-scoped cloud import endpoints instead.
// @Tags cloud
// @Produce json
// @Security BearerAuth
// @Failure 400 {object} api.ProblemResponse "Deprecated endpoint"
// @Router /api/v1/cloud/sync [post]
func (h *CloudHandler) TriggerSync(c *gin.Context) {
	api.WriteProblem(c, api.BadRequest(errors.New("deprecated endpoint")))
}

func toCloudProviderDTO(provider cloud.ProviderDescriptor) dto.CloudProviderDTO {
	return dto.CloudProviderDTO{
		ID:              string(provider.ID),
		Title:           provider.Title,
		Description:     provider.Description,
		Status:          provider.Status,
		FormFields:      toCloudProviderFieldDTOs(provider.FormFields),
		ChallengeFields: toCloudProviderFieldDTOs(provider.ChallengeFields),
		SecurityNote:    provider.SecurityNote,
	}
}

func toCloudProviderFieldDTOs(fields []cloud.ProviderField) []dto.CloudProviderFieldDTO {
	items := make([]dto.CloudProviderFieldDTO, 0, len(fields))
	for _, field := range fields {
		options := make([]dto.Option, 0, len(field.Options))
		for _, option := range field.Options {
			options = append(options, dto.Option{Value: option.Value, Label: option.Label})
		}
		items = append(items, dto.CloudProviderFieldDTO{
			Name:         field.Name,
			Label:        field.Label,
			Type:         field.Type,
			Required:     field.Required,
			Placeholder:  field.Placeholder,
			HelpText:     field.HelpText,
			Options:      options,
			Autocomplete: field.Autocomplete,
		})
	}
	return items
}

func toCloudAuthChallengeDTO(challenge *cloud.AuthChallenge) *dto.CloudAuthChallengeDTO {
	if challenge == nil {
		return nil
	}
	return &dto.CloudAuthChallengeDTO{
		Type:        challenge.Type,
		Title:       challenge.Title,
		Description: challenge.Description,
		Params:      challenge.Params,
		Fields:      toCloudProviderFieldDTOs(challenge.Fields),
	}
}

func toCloudCredentialDTO(credential repo.CloudCredential, providerTitle string) dto.CloudCredentialDTO {
	return dto.CloudCredentialDTO{
		ID:             credential.CredentialID.String(),
		Provider:       credential.Provider,
		ProviderTitle:  providerTitle,
		DisplayName:    credential.DisplayName,
		MaskedIdentity: credential.MaskedIdentity,
		Status:         credential.Status,
		OwnerID:        credential.OwnerID,
		PublicConfig:   publicConfigMap(credential.PublicConfig),
		CreatedAt:      dbTimeOrZero(credential.CreatedAt),
		UpdatedAt:      dbTimeOrZero(credential.UpdatedAt),
	}
}

func toCloudImportRunDTO(run repo.CloudImportRun) dto.CloudImportRunDTO {
	var operationProblem *problem.Reference
	if run.Status == "failed" || run.Status == "interrupted" {
		value := problem.ReferenceFor(problem.CloudImportFailed, run.RunID.String(), true)
		operationProblem = &value
	}
	return dto.CloudImportRunDTO{
		ID:              run.RunID.String(),
		RepositoryID:    run.RepositoryID.String(),
		CredentialID:    run.CredentialID.String(),
		Provider:        run.Provider,
		Status:          run.Status,
		OwnerID:         run.OwnerID,
		TotalSeen:       run.TotalSeen,
		DownloadedCount: run.DownloadedCount,
		ImportedCount:   run.ImportedCount,
		SkippedCount:    run.SkippedCount,
		FailedCount:     run.FailedCount,
		Problem:         operationProblem,
		StartedAt:       dbTimePtr(run.StartedAt),
		FinishedAt:      dbTimePtr(run.FinishedAt),
		CreatedAt:       dbTimeOrZero(run.CreatedAt),
		UpdatedAt:       dbTimeOrZero(run.UpdatedAt),
	}
}

func toRepositoryCloudStatusDTO(status cloud.RepositoryCloudStatus, cloudService cloud.CloudSyncService) dto.RepositoryCloudStatusDTO {
	result := dto.RepositoryCloudStatusDTO{Sources: make([]dto.RepositoryCloudSourceDTO, 0, len(status.Sources))}
	for _, source := range status.Sources {
		item := dto.RepositoryCloudSourceDTO{
			Provider:    source.Binding.Provider,
			OwnerID:     source.Binding.OwnerID,
			Enabled:     source.Binding.Enabled,
			RemoteScope: publicConfigMap(source.Binding.RemoteScope),
			Credential:  toCloudCredentialDTO(source.Credential, cloudService.ProviderTitle(cloud.ProviderKind(source.Credential.Provider))),
		}
		if source.Binding.LastImportRunID.Valid {
			item.LastImportRun = source.Binding.LastImportRunID.UUID.String()
		}
		if source.LatestRun != nil {
			run := toCloudImportRunDTO(*source.LatestRun)
			item.LatestRun = &run
		}
		result.Sources = append(result.Sources, item)
	}
	if status.Binding == nil {
		return result
	}
	result.Provider = status.Binding.Provider
	result.Enabled = status.Binding.Enabled
	result.OwnerID = status.Binding.OwnerID
	if status.Binding.LastImportRunID.Valid {
		result.LastImportRun = status.Binding.LastImportRunID.UUID.String()
	}
	if status.Credential != nil {
		credential := toCloudCredentialDTO(*status.Credential, cloudService.ProviderTitle(cloud.ProviderKind(status.Credential.Provider)))
		result.Credential = &credential
	}
	if status.LatestRun != nil {
		run := toCloudImportRunDTO(*status.LatestRun)
		result.LatestRun = &run
	}
	return result
}

func cloudCredentialAccess(user *auth.UserResponse) cloud.CredentialAccess {
	return cloud.CredentialAccess{
		UserID:  int32(user.UserID),
		IsAdmin: auth.IsAdminRole(user.Role),
	}
}

func writeCloudAccessError(c *gin.Context, err error, message string) {
	if errors.Is(err, cloud.ErrCredentialAccessDenied) {
		api.WriteProblem(c, api.Forbidden(err))
		return
	}
	if writeUploadAdmissionError(c, err) {
		return
	}
	api.WriteProblem(c, api.Internal(err))
}

func publicConfigMap(data dbtypes.JSON) map[string]string {
	if len(data) == 0 {
		return nil
	}
	var config map[string]string
	if err := json.Unmarshal(data, &config); err != nil || len(config) == 0 {
		return nil
	}
	return config
}

func dbTimeOrZero(value dbtypes.Timestamp) time.Time {
	if !value.Valid {
		return time.Time{}
	}
	return value.Time
}

func dbTimePtr(value dbtypes.Timestamp) *time.Time {
	if !value.Valid {
		return nil
	}
	t := value.Time
	return &t
}

// writeUploadAdmissionError maps shared upload admission failures to 409
// responses. It returns true when err was handled.
func writeUploadAdmissionError(c *gin.Context, err error) bool {
	switch {
	case errors.Is(err, storage.ErrRepositoryOffline),
		errors.Is(err, storage.ErrRepositoryBusy),
		errors.Is(err, storage.ErrRepositoryIdentityError),
		errors.Is(err, storage.ErrRepositoryRecoveryRequired),
		errors.Is(err, storage.ErrRepositoryUploadPaused),
		errors.Is(err, storage.ErrRepositoryUploadLowSpace),
		errors.Is(err, storage.ErrRepositoryReadOnly):
		api.WriteProblem(c, api.StatusProblem(http.StatusConflict, err))
		return true
	default:
		return false
	}
}
