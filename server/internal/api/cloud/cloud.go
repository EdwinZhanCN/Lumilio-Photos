package cloud

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"server/internal/api/httpx"
	"server/internal/api/problem"
	"server/internal/auth"
	"server/internal/catalog/dbtypes"
	"server/internal/catalog/repo"
	"server/internal/ingest/cloud"
	"server/internal/storage"
	"server/internal/storage/admission"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
)

// providerTimeout bounds a call that authenticates with the provider.
const providerTimeout = 30 * time.Second

// guards are the guards of the cloud group, in order. Credentials and runs
// are owner-scoped in the service; an administrator reaches every one.
var guards = []httpx.Guard{httpx.Auth, httpx.Initialized}

// repositoryGuards are those of the administrator-only repositories group.
var repositoryGuards = []httpx.Guard{httpx.Auth, httpx.Admin, httpx.Initialized}

var (
	invalid      = httpx.Problem{Status: http.StatusBadRequest, Description: "Invalid request"}
	unauthorized = httpx.Problem{Status: http.StatusUnauthorized, Description: "Unauthorized"}
	internal     = httpx.Problem{Status: http.StatusInternalServerError, Description: "Internal server error"}
	notOwner     = httpx.Problem{Status: http.StatusForbidden, Description: "Credential belongs to another user"}
)

type providersOutput struct{ Body ListCloudProvidersResponse }

type credentialsOutput struct{ Body ListCloudCredentialsResponse }

type createInput struct{ Body CreateCloudCredentialRequest }

type credentialResultOutput struct{ Body CreateCloudCredentialResponse }

type credentialInput struct {
	ID string `path:"id" doc:"Credential UUID"`
}

type challengeInput struct {
	ID   string `path:"id" doc:"Credential UUID"`
	Body VerifyCloudAuthChallengeRequest
}

type challengeOutput struct {
	Body VerifyCloudAuthChallengeResponse
}

type reconnectInput struct {
	ID   string `path:"id" doc:"Credential UUID"`
	Body ReconnectCloudCredentialRequest
}

type successOutput struct{ Body httpx.SuccessResponse }

type repositoryInput struct {
	ID string `path:"id" doc:"Repository UUID"`
}

type importInput struct {
	ID string `path:"id" doc:"Repository UUID"`
	// Body selects one source when the Repository has several; it may be
	// omitted only for a single source.
	Body *StartRepositoryCloudImportRequest `required:"false"`
}

type bindInput struct {
	ID   string `path:"id" doc:"Repository UUID"`
	Body BindRepositoryCloudSourceRequest
}

type importStartedOutput struct{ Body StartCloudImportResponse }

type repositoryStatusOutput struct{ Body RepositoryCloudStatusDTO }

type runInput struct {
	ID string `path:"id" doc:"Import run UUID"`
}

type runOutput struct{ Body CloudImportRunDTO }

// Register adds the cloud credential, import run, and Repository cloud
// source operations to api.
func Register(api huma.API, service cloud.CloudSyncService) {
	registerCredentials(api, service)
	registerRuns(api, service)
	registerRepositories(api, service)
}

func registerCredentials(api huma.API, service cloud.CloudSyncService) {
	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/cloud/providers",
		Summary:     "List cloud providers",
		Description: "List cloud provider descriptors for credential creation.",
		Tags:        []string{"cloud"},
		Guards:      guards,
		Success:     "Provider list",
		Problems:    []httpx.Problem{unauthorized, internal},
	}, func(ctx context.Context, _ *struct{}) (*providersOutput, error) {
		if _, err := httpx.RequirePrincipal(ctx); err != nil {
			return nil, err
		}
		providers, err := service.ListProviders(ctx)
		if err != nil {
			return nil, err
		}
		items := make([]CloudProviderDTO, 0, len(providers))
		for _, provider := range providers {
			items = append(items, toCloudProviderDTO(provider))
		}
		return &providersOutput{Body: ListCloudProvidersResponse{Providers: items}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/cloud/credentials",
		Summary:     "List cloud credentials",
		Description: "List the current user's cloud credentials without exposing secrets. Administrators receive all credentials.",
		Tags:        []string{"cloud"},
		Guards:      guards,
		Success:     "Credential list",
		Problems:    []httpx.Problem{unauthorized, internal},
	}, func(ctx context.Context, _ *struct{}) (*credentialsOutput, error) {
		access, err := credentialAccess(ctx)
		if err != nil {
			return nil, err
		}
		credentials, err := service.ListCredentials(ctx, access)
		if err != nil {
			return nil, err
		}
		items := make([]CloudCredentialDTO, 0, len(credentials))
		for _, credential := range credentials {
			items = append(items, toCloudCredentialDTO(credential, service))
		}
		return &credentialsOutput{Body: ListCloudCredentialsResponse{Credentials: items}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/cloud/credentials",
		Summary:     "Create cloud credential",
		Description: "Authenticate with a cloud provider and save a user-owned, repo-reusable credential. Provider-specific challenges return auth_status=challenge_required.",
		Tags:        []string{"cloud"},
		Guards:      guards,
		Success:     "Credential creation result",
		Problems:    []httpx.Problem{invalid, unauthorized, notOwner, internal},
	}, func(ctx context.Context, input *createInput) (*credentialResultOutput, error) {
		access, err := credentialAccess(ctx)
		if err != nil {
			return nil, err
		}
		ctx, cancel := context.WithTimeout(ctx, providerTimeout)
		defer cancel()
		result, err := service.CreateCredential(ctx, cloud.CreateCloudCredentialInput{
			Provider:    cloud.ProviderKind(input.Body.Provider),
			DisplayName: input.Body.DisplayName,
			Inputs:      input.Body.Inputs,
			Access:      access,
		})
		if err != nil {
			return nil, accessFailure(ctx, err)
		}
		return &credentialResultOutput{Body: CreateCloudCredentialResponse{
			Credential: toCloudCredentialDTO(result.Credential, service),
			AuthStatus: result.AuthStatus,
			Challenge:  toCloudAuthChallengeDTO(result.Challenge),
		}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/cloud/credentials/{id}/auth-challenge",
		Summary:     "Verify cloud credential challenge",
		Description: "Submit challenge inputs to complete cloud credential creation.",
		Tags:        []string{"cloud"},
		Guards:      guards,
		Success:     "Challenge verified successfully",
		Problems:    []httpx.Problem{invalid, unauthorized, notOwner, internal},
	}, func(ctx context.Context, input *challengeInput) (*challengeOutput, error) {
		access, err := credentialAccess(ctx)
		if err != nil {
			return nil, err
		}
		credentialID, err := parseID(ctx, input.ID)
		if err != nil {
			return nil, err
		}
		ctx, cancel := context.WithTimeout(ctx, providerTimeout)
		defer cancel()
		result, err := service.VerifyCredentialChallenge(ctx, cloud.VerifyCredentialChallengeInput{
			CredentialID: credentialID,
			Inputs:       input.Body.Inputs,
			Access:       access,
		})
		if err != nil {
			return nil, accessFailure(ctx, err)
		}
		return &challengeOutput{Body: VerifyCloudAuthChallengeResponse{
			Credential: toCloudCredentialDTO(result.Credential, service),
			AuthStatus: result.AuthStatus,
		}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/cloud/credentials/{id}/disconnect",
		Summary:     "Disconnect cloud credential",
		Description: "Pause a cloud credential so it cannot start new imports. Can be reconnected later.",
		Tags:        []string{"cloud"},
		Guards:      guards,
		Success:     "Credential disconnected",
		Problems:    []httpx.Problem{invalid, unauthorized, notOwner, internal},
	}, func(ctx context.Context, input *credentialInput) (*successOutput, error) {
		access, err := credentialAccess(ctx)
		if err != nil {
			return nil, err
		}
		credentialID, err := parseID(ctx, input.ID)
		if err != nil {
			return nil, err
		}
		if err := service.DisconnectCredential(ctx, credentialID, access); err != nil {
			return nil, accessFailure(ctx, err)
		}
		return &successOutput{Body: httpx.SuccessResponse{Message: "credential disconnected"}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/cloud/credentials/{id}/reconnect",
		Summary:     "Reconnect cloud credential",
		Description: "Re-authenticate a disconnected or errored credential. If no password is provided, attempts to reuse the existing session.",
		Tags:        []string{"cloud"},
		Guards:      guards,
		Success:     "Reconnect result",
		Problems:    []httpx.Problem{invalid, unauthorized, notOwner, internal},
	}, func(ctx context.Context, input *reconnectInput) (*credentialResultOutput, error) {
		access, err := credentialAccess(ctx)
		if err != nil {
			return nil, err
		}
		credentialID, err := parseID(ctx, input.ID)
		if err != nil {
			return nil, err
		}
		ctx, cancel := context.WithTimeout(ctx, providerTimeout)
		defer cancel()
		result, err := service.ReconnectCredential(ctx, cloud.ReconnectCredentialInput{
			CredentialID: credentialID,
			Inputs:       input.Body.Inputs,
			Access:       access,
		})
		if err != nil {
			return nil, accessFailure(ctx, err)
		}
		return &credentialResultOutput{Body: CreateCloudCredentialResponse{
			Credential: toCloudCredentialDTO(result.Credential, service),
			AuthStatus: result.AuthStatus,
			Challenge:  toCloudAuthChallengeDTO(result.Challenge),
		}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodDelete,
		Path:        "/api/v1/cloud/credentials/{id}",
		Summary:     "Remove cloud credential",
		Description: "Permanently delete a cloud credential, its session data, and unbind associated repositories.",
		Tags:        []string{"cloud"},
		Guards:      guards,
		Success:     "Credential removed",
		Problems:    []httpx.Problem{invalid, unauthorized, notOwner, internal},
	}, func(ctx context.Context, input *credentialInput) (*successOutput, error) {
		access, err := credentialAccess(ctx)
		if err != nil {
			return nil, err
		}
		credentialID, err := parseID(ctx, input.ID)
		if err != nil {
			return nil, err
		}
		if err := service.RemoveCredential(ctx, credentialID, access); err != nil {
			return nil, accessFailure(ctx, err)
		}
		return &successOutput{Body: httpx.SuccessResponse{Message: "credential removed"}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/cloud/sync",
		Summary:     "Deprecated cloud sync endpoint",
		Description: "Deprecated. Use repo-scoped cloud import endpoints instead.",
		Tags:        []string{"cloud"},
		Guards:      guards,
		// The operation always refuses: its only documented response is
		// the 400 Problem below, which replaces this status's entry.
		Status:   http.StatusBadRequest,
		Problems: []httpx.Problem{{Status: http.StatusBadRequest, Description: "Deprecated endpoint"}},
	}, func(ctx context.Context, _ *struct{}) (*struct{}, error) {
		return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, errors.New("deprecated endpoint")))
	})
}

func registerRuns(api huma.API, service cloud.CloudSyncService) {
	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/cloud/import-runs/{id}",
		Summary:     "Get cloud import run",
		Description: "Return a cloud import run by ID.",
		Tags:        []string{"cloud"},
		Guards:      guards,
		Success:     "Import run",
		Problems: []httpx.Problem{
			invalid, unauthorized,
			{Status: http.StatusForbidden, Description: "Import run belongs to another user"},
			internal,
		},
	}, func(ctx context.Context, input *runInput) (*runOutput, error) {
		access, err := credentialAccess(ctx)
		if err != nil {
			return nil, err
		}
		runID, err := parseID(ctx, input.ID)
		if err != nil {
			return nil, err
		}
		run, err := service.GetImportRun(ctx, runID, access)
		if err != nil {
			return nil, accessFailure(ctx, err)
		}
		return &runOutput{Body: toCloudImportRunDTO(run)}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:  http.MethodPost,
		Path:    "/api/v1/cloud/import-runs/{id}/cancel",
		Summary: "Cancel cloud import run",
		Tags:    []string{"cloud"},
		Guards:  guards,
		Success: "Cancelled run",
	}, func(ctx context.Context, input *runInput) (*runOutput, error) {
		access, err := credentialAccess(ctx)
		if err != nil {
			return nil, err
		}
		runID, err := parseID(ctx, input.ID)
		if err != nil {
			return nil, err
		}
		run, err := service.CancelImportRun(ctx, runID, access)
		if err != nil {
			return nil, accessFailure(ctx, err)
		}
		return &runOutput{Body: toCloudImportRunDTO(run)}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:  http.MethodPost,
		Path:    "/api/v1/cloud/import-runs/{id}/resume",
		Summary: "Resume cloud import run",
		Tags:    []string{"cloud"},
		Guards:  guards,
		Success: "Resumed import",
	}, func(ctx context.Context, input *runInput) (*importStartedOutput, error) {
		access, err := credentialAccess(ctx)
		if err != nil {
			return nil, err
		}
		runID, err := parseID(ctx, input.ID)
		if err != nil {
			return nil, err
		}
		resumedID, err := service.ResumeImportRun(ctx, runID, access)
		if err != nil {
			return nil, accessFailure(ctx, err)
		}
		return started(ctx, service, resumedID, access)
	})
}

func registerRepositories(api huma.API, service cloud.CloudSyncService) {
	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/repositories/{id}/cloud",
		Summary:     "Get repository cloud status",
		Description: "Return cloud credential binding and latest import run for a repository.",
		Tags:        []string{"cloud"},
		Guards:      repositoryGuards,
		Success:     "Repository cloud status",
		Problems:    []httpx.Problem{invalid, unauthorized, internal},
	}, func(ctx context.Context, input *repositoryInput) (*repositoryStatusOutput, error) {
		access, err := adminAccess(ctx)
		if err != nil {
			return nil, err
		}
		repositoryID, err := parseID(ctx, input.ID)
		if err != nil {
			return nil, err
		}
		status, err := service.GetRepositoryCloudStatus(ctx, repositoryID, access)
		if err != nil {
			return nil, err
		}
		return &repositoryStatusOutput{Body: toRepositoryCloudStatusDTO(status, service)}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/repositories/{id}/cloud/sources",
		Summary:     "Bind a cloud source to a repository",
		Description: "Bind one user-owned credential plus remote scope to an existing repository and start an independent import run.",
		Tags:        []string{"cloud"},
		Guards:      repositoryGuards,
		Success:     "Source bound and import started",
	}, func(ctx context.Context, input *bindInput) (*importStartedOutput, error) {
		access, err := adminAccess(ctx)
		if err != nil {
			return nil, err
		}
		repositoryID, err := parseID(ctx, input.ID)
		if err != nil {
			return nil, err
		}
		credentialID, err := parseID(ctx, input.Body.CredentialID)
		if err != nil {
			return nil, err
		}
		runID, err := service.BindRepositoryCredentialAndStartImport(ctx, cloud.BindRepositoryCredentialInput{
			RepositoryID: repositoryID,
			CredentialID: credentialID,
			RemoteScope:  input.Body.RemoteScope,
			Access:       access,
		})
		if err != nil {
			return nil, accessFailure(ctx, err)
		}
		return started(ctx, service, runID, access)
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/repositories/{id}/cloud/import",
		Summary:     "Start repository cloud import",
		Description: "Start an import run for the repository's configured cloud credential.",
		Tags:        []string{"cloud"},
		Guards:      repositoryGuards,
		Success:     "Import started",
		Problems:    []httpx.Problem{invalid, unauthorized, internal},
	}, func(ctx context.Context, input *importInput) (*importStartedOutput, error) {
		access, err := adminAccess(ctx)
		if err != nil {
			return nil, err
		}
		repositoryID, err := parseID(ctx, input.ID)
		if err != nil {
			return nil, err
		}
		var credentialID uuid.UUID
		if input.Body != nil && input.Body.CredentialID != "" {
			if credentialID, err = parseID(ctx, input.Body.CredentialID); err != nil {
				return nil, err
			}
		}
		runID, err := service.StartRepositoryImport(ctx, cloud.StartRepositoryImportInput{
			RepositoryID: repositoryID,
			CredentialID: credentialID,
			Access:       access,
		})
		if err != nil {
			if refusal := admissionFailure(ctx, err); refusal != nil {
				return nil, refusal
			}
			return nil, err
		}
		return started(ctx, service, runID, access)
	})
}

// started answers a started or resumed import with its run.
func started(ctx context.Context, service cloud.CloudSyncService, runID uuid.UUID, access cloud.CredentialAccess) (*importStartedOutput, error) {
	run, err := service.GetImportRun(ctx, runID, access)
	if err != nil {
		return nil, err
	}
	return &importStartedOutput{Body: StartCloudImportResponse{Run: toCloudImportRunDTO(run)}}, nil
}

// credentialAccess scopes credentials and runs to the signed-in user, or
// opens them all to an administrator.
func credentialAccess(ctx context.Context) (cloud.CredentialAccess, error) {
	user, err := httpx.RequirePrincipal(ctx)
	if err != nil {
		return cloud.CredentialAccess{}, err
	}
	return cloud.CredentialAccess{UserID: int32(user.UserID), IsAdmin: auth.IsAdminRole(user.Role)}, nil
}

// adminAccess is the access of an administrator, the only caller of the
// Repository cloud operations.
func adminAccess(ctx context.Context) (cloud.CredentialAccess, error) {
	access, err := credentialAccess(ctx)
	if err != nil {
		return cloud.CredentialAccess{}, err
	}
	if !access.IsAdmin {
		return cloud.CredentialAccess{}, httpx.Fail(ctx, problem.New(problem.PermissionDenied, errors.New("admin access required")))
	}
	return access, nil
}

// parseID reads a UUID from the request; one that is not is a 400.
func parseID(ctx context.Context, raw string) (uuid.UUID, error) {
	id, err := uuid.Parse(raw)
	if err != nil {
		return uuid.UUID{}, httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
	}
	return id, nil
}

// accessFailure answers a credential or run refusal: 403 for another
// user's, the Repository admission refusals, and 500 otherwise.
func accessFailure(ctx context.Context, err error) error {
	if errors.Is(err, cloud.ErrCredentialAccessDenied) {
		return httpx.Fail(ctx, problem.About(http.StatusForbidden, err))
	}
	if refusal := admissionFailure(ctx, err); refusal != nil {
		return refusal
	}
	return err
}

// admissionFailure answers a Repository that cannot take an import with a
// 409 (a busy one with the retryable repository/busy Problem), or returns
// nil for any other error.
func admissionFailure(ctx context.Context, err error) error {
	switch {
	case errors.Is(err, storage.ErrRepositoryOffline),
		errors.Is(err, storage.ErrRepositoryBusy),
		errors.Is(err, admission.ErrRepositoryIdentityError),
		errors.Is(err, admission.ErrRepositoryRecoveryRequired),
		errors.Is(err, admission.ErrRepositoryUploadPaused),
		errors.Is(err, admission.ErrRepositoryUploadLowSpace),
		errors.Is(err, storage.ErrRepositoryReadOnly):
		return httpx.Fail(ctx, problem.About(http.StatusConflict, err))
	default:
		return nil
	}
}

func toCloudProviderDTO(provider cloud.ProviderDescriptor) CloudProviderDTO {
	return CloudProviderDTO{
		ID:              string(provider.ID),
		Title:           provider.Title,
		Description:     provider.Description,
		Status:          provider.Status,
		FormFields:      toCloudProviderFieldDTOs(provider.FormFields),
		ChallengeFields: toCloudProviderFieldDTOs(provider.ChallengeFields),
		SecurityNote:    provider.SecurityNote,
	}
}

func toCloudProviderFieldDTOs(fields []cloud.ProviderField) []CloudProviderFieldDTO {
	items := make([]CloudProviderFieldDTO, 0, len(fields))
	for _, field := range fields {
		options := make([]Option, 0, len(field.Options))
		for _, option := range field.Options {
			options = append(options, Option{Value: option.Value, Label: option.Label})
		}
		items = append(items, CloudProviderFieldDTO{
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

func toCloudAuthChallengeDTO(challenge *cloud.AuthChallenge) *CloudAuthChallengeDTO {
	if challenge == nil {
		return nil
	}
	return &CloudAuthChallengeDTO{
		Type:        challenge.Type,
		Title:       challenge.Title,
		Description: challenge.Description,
		Params:      challenge.Params,
		Fields:      toCloudProviderFieldDTOs(challenge.Fields),
	}
}

func toCloudCredentialDTO(credential repo.CloudCredential, service cloud.CloudSyncService) CloudCredentialDTO {
	return CloudCredentialDTO{
		ID:             credential.CredentialID.String(),
		Provider:       credential.Provider,
		ProviderTitle:  service.ProviderTitle(cloud.ProviderKind(credential.Provider)),
		DisplayName:    credential.DisplayName,
		MaskedIdentity: credential.MaskedIdentity,
		Status:         credential.Status,
		OwnerID:        credential.OwnerID,
		PublicConfig:   publicConfigMap(credential.PublicConfig),
		CreatedAt:      timeOrZero(credential.CreatedAt),
		UpdatedAt:      timeOrZero(credential.UpdatedAt),
	}
}

func toCloudImportRunDTO(run repo.CloudImportRun) CloudImportRunDTO {
	var operationProblem *problem.Reference
	if run.Status == "failed" || run.Status == "interrupted" {
		value := problem.ReferenceFor(problem.CloudImportFailed, run.RunID.String(), true)
		operationProblem = &value
	}
	return CloudImportRunDTO{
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
		StartedAt:       timePointer(run.StartedAt),
		FinishedAt:      timePointer(run.FinishedAt),
		CreatedAt:       timeOrZero(run.CreatedAt),
		UpdatedAt:       timeOrZero(run.UpdatedAt),
	}
}

func toRepositoryCloudStatusDTO(status cloud.RepositoryCloudStatus, service cloud.CloudSyncService) RepositoryCloudStatusDTO {
	result := RepositoryCloudStatusDTO{Sources: make([]RepositoryCloudSourceDTO, 0, len(status.Sources))}
	for _, source := range status.Sources {
		item := RepositoryCloudSourceDTO{
			Provider:    source.Binding.Provider,
			OwnerID:     source.Binding.OwnerID,
			Enabled:     source.Binding.Enabled,
			RemoteScope: publicConfigMap(source.Binding.RemoteScope),
			Credential:  toCloudCredentialDTO(source.Credential, service),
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
		credential := toCloudCredentialDTO(*status.Credential, service)
		result.Credential = &credential
	}
	if status.LatestRun != nil {
		run := toCloudImportRunDTO(*status.LatestRun)
		result.LatestRun = &run
	}
	return result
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

func timeOrZero(value dbtypes.Timestamp) time.Time {
	if !value.Valid {
		return time.Time{}
	}
	return value.Time
}

func timePointer(value dbtypes.Timestamp) *time.Time {
	if !value.Valid {
		return nil
	}
	t := value.Time
	return &t
}
