// Package http is the HTTP edge of the cloud unit: the provider list, the
// credentials of the signed-in user and their authentication challenges, the
// import runs, and the administrator's cloud sources of a Repository,
// registered through huma as the old server registered them (DESIGN 9.1,
// amendment 483; legacy: server/internal/api/cloud). huma has already checked
// the gates of gates.tsv (signed in and initialized, and an administrator for
// the Repository's sources) and the parameters and the JSON bodies against the
// contract; a handler maps what it is given to the operations of
// internal/cloud/ops and the answers to the contract's DTOs.
package http

import (
	"errors"
	nethttp "net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/cloud"
	"lumilio.dev/server/internal/cloud/ops"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/httpapi/dto"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/upload"
)

// Reads is what the Read operations ask of the unit: the providers and, on the
// reader of the request's own read scope, the credentials, runs and sources. It
// holds no writer (DESIGN 9.3).
type Reads interface {
	Providers() []ops.Descriptor
	ProviderTitle(provider string) string
	Credentials(rd *catalog.Reader, dl wait.Deadline, scope owner.Scope) ([]cloud.Credential, error)
	Run(rd *catalog.Reader, dl wait.Deadline, scope owner.Scope, run id.ID) (cloud.ImportRun, error)
	RepositoryStatus(rd *catalog.Reader, dl wait.Deadline, scope owner.Scope, repository id.ID) (ops.Status, error)
}

// Writes is what the Write operations ask of the unit.
type Writes interface {
	ProviderTitle(provider string) string
	CreateCredential(rq ops.Request, in ops.CreateIn) (ops.AuthOut, error)
	VerifyChallenge(rq ops.Request, credential id.ID, inputs map[string]string, access ops.Access) (ops.AuthOut, error)
	Disconnect(rq ops.Request, credential id.ID, access ops.Access) error
	Reconnect(rq ops.Request, credential id.ID, inputs map[string]string, access ops.Access) (ops.AuthOut, error)
	RemoveCredential(rq ops.Request, credential id.ID, access ops.Access) error
	CancelRun(rq ops.Request, run id.ID, access ops.Access) (cloud.ImportRun, error)
	ResumeRun(rq ops.Request, run id.ID, access ops.Access) (cloud.ImportRun, error)
	StartImport(rq ops.Request, in ops.StartIn) (cloud.ImportRun, error)
	BindAndStart(rq ops.Request, in ops.BindIn) (cloud.ImportRun, error)
}

var (
	_ Reads  = (*ops.Reads)(nil)
	_ Writes = (*ops.Service)(nil)
)

var cloudTags = []string{"cloud"}

// The documented error responses of the old operations (legacy:
// api/cloud/cloud.go:30-35).
var (
	invalid      = httpapi.Problem{Status: nethttp.StatusBadRequest, Description: "Invalid request"}
	unauthorized = httpapi.Problem{Status: nethttp.StatusUnauthorized, Description: "Unauthorized"}
	internal     = httpapi.Problem{Status: nethttp.StatusInternalServerError, Description: "Internal server error"}
	notOwner     = httpapi.Problem{Status: nethttp.StatusForbidden, Description: "Credential belongs to another user"}
	notFound     = httpapi.Problem{Status: nethttp.StatusNotFound, Description: "Credential not found"}
	runNotFound  = httpapi.Problem{Status: nethttp.StatusNotFound, Description: "Import run not found"}
	repoNotFound = httpapi.Problem{Status: nethttp.StatusNotFound, Description: "Repository or credential not found"}
)

// Register adds the fourteen operations to api, in the old registration
// order: the credentials, the runs, the Repository's sources (legacy:
// api/cloud/cloud.go:94-480). The gates are gates.tsv's; the GETs are Read
// operations, the rest change the catalog.
func Register(api *httpapi.API, reads Reads, writes Writes) {
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/cloud/providers",
		Summary:     "List cloud providers",
		Description: "List cloud provider descriptors for credential creation.",
		Tags:        cloudTags,
		Access:      httpapi.Read,
		Success:     "Provider list",
		Problems:    []httpapi.Problem{unauthorized, internal},
	}, read(reads, providers))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/cloud/credentials",
		Summary:     "List cloud credentials",
		Description: "List the current user's cloud credentials without exposing secrets. Administrators receive all credentials.",
		Tags:        cloudTags,
		Access:      httpapi.Read,
		Success:     "Credential list",
		Problems:    []httpapi.Problem{unauthorized, internal},
	}, read(reads, listCredentials))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/cloud/credentials",
		Summary:     "Create cloud credential",
		Description: "Authenticate with a cloud provider and save a user-owned, repo-reusable credential. Provider-specific challenges return auth_status=challenge_required.",
		Tags:        cloudTags,
		Access:      httpapi.Write,
		Success:     "Credential creation result",
		Problems:    []httpapi.Problem{invalid, unauthorized, notOwner, internal},
	}, write(writes, createCredential))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/cloud/credentials/{id}/auth-challenge",
		Summary:     "Verify cloud credential challenge",
		Description: "Submit challenge inputs to complete cloud credential creation.",
		Tags:        cloudTags,
		Access:      httpapi.Write,
		Success:     "Challenge verified successfully",
		Problems:    []httpapi.Problem{invalid, unauthorized, notOwner, notFound, internal},
	}, write(writes, authChallenge))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/cloud/credentials/{id}/disconnect",
		Summary:     "Disconnect cloud credential",
		Description: "Pause a cloud credential so it cannot start new imports. Can be reconnected later.",
		Tags:        cloudTags,
		Access:      httpapi.Write,
		Success:     "Credential disconnected",
		Problems:    []httpapi.Problem{invalid, unauthorized, notOwner, notFound, internal},
	}, write(writes, disconnect))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/cloud/credentials/{id}/reconnect",
		Summary:     "Reconnect cloud credential",
		Description: "Re-authenticate a disconnected or errored credential. If no password is provided, attempts to reuse the existing session.",
		Tags:        cloudTags,
		Access:      httpapi.Write,
		Success:     "Reconnect result",
		Problems:    []httpapi.Problem{invalid, unauthorized, notOwner, notFound, internal},
	}, write(writes, reconnect))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodDelete,
		Path:        "/api/v1/cloud/credentials/{id}",
		Summary:     "Remove cloud credential",
		Description: "Permanently delete a cloud credential, its session data, and unbind associated repositories.",
		Tags:        cloudTags,
		Access:      httpapi.Write,
		Success:     "Credential removed",
		Problems:    []httpapi.Problem{invalid, unauthorized, notOwner, notFound, internal},
	}, write(writes, removeCredential))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/cloud/sync",
		Summary:     "Deprecated cloud sync endpoint",
		Description: "Deprecated. Use repo-scoped cloud import endpoints instead.",
		Tags:        cloudTags,
		Access:      httpapi.Write,
		// The operation always refuses: its only documented response is the
		// 400 Problem below, which replaces this status's entry.
		Status:   nethttp.StatusBadRequest,
		Problems: []httpapi.Problem{{Status: nethttp.StatusBadRequest, Description: "Deprecated endpoint"}},
	}, write(writes, deprecatedSync))

	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/cloud/import-runs/{id}",
		Summary:     "Get cloud import run",
		Description: "Return a cloud import run by ID.",
		Tags:        cloudTags,
		Access:      httpapi.Read,
		Success:     "Import run",
		Problems: []httpapi.Problem{
			invalid, unauthorized,
			{Status: nethttp.StatusForbidden, Description: "Import run belongs to another user"},
			runNotFound, internal,
		},
	}, read(reads, getRun))
	httpapi.Register(api, httpapi.Operation{
		Method:  nethttp.MethodPost,
		Path:    "/api/v1/cloud/import-runs/{id}/cancel",
		Summary: "Cancel cloud import run",
		Tags:    cloudTags,
		Access:  httpapi.Write,
		Success: "Cancelled run",
	}, write(writes, cancelRun))
	httpapi.Register(api, httpapi.Operation{
		Method:  nethttp.MethodPost,
		Path:    "/api/v1/cloud/import-runs/{id}/resume",
		Summary: "Resume cloud import run",
		Tags:    cloudTags,
		Access:  httpapi.Write,
		Success: "Resumed import",
	}, write(writes, resumeRun))

	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/repositories/{id}/cloud",
		Summary:     "Get repository cloud status",
		Description: "Return cloud credential binding and latest import run for a repository.",
		Tags:        cloudTags,
		Access:      httpapi.Read,
		Success:     "Repository cloud status",
		Problems:    []httpapi.Problem{invalid, unauthorized, repoNotFound, internal},
	}, read(reads, repositoryStatus))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/repositories/{id}/cloud/sources",
		Summary:     "Bind a cloud source to a repository",
		Description: "Bind one user-owned credential plus remote scope to an existing repository and start an independent import run.",
		Tags:        cloudTags,
		Access:      httpapi.Write,
		Success:     "Source bound and import started",
	}, write(writes, bindSource))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/repositories/{id}/cloud/import",
		Summary:     "Start repository cloud import",
		Description: "Start an import run for the repository's configured cloud credential.",
		Tags:        cloudTags,
		Access:      httpapi.Write,
		Success:     "Import started",
		Problems:    []httpapi.Problem{invalid, unauthorized, repoNotFound, internal},
	}, write(writes, startImport))
}

func read[I, O any](reads Reads, f func(Reads, *httpapi.Call, *I) (*O, error)) func(*httpapi.Call, *I) (*O, error) {
	return func(c *httpapi.Call, in *I) (*O, error) { return f(reads, c, in) }
}

func write[I, O any](writes Writes, f func(Writes, *httpapi.Call, *I) (*O, error)) func(*httpapi.Call, *I) (*O, error) {
	return func(c *httpapi.Call, in *I) (*O, error) { return f(writes, c, in) }
}

// access is the caller as the operations see it; a call that has no principal
// is refused as the gate would have (a handler is never reached without one).
func access(c *httpapi.Call) (ops.Access, error) {
	if c.Principal == nil {
		return ops.Access{}, problem.Refuse(problem.AboutUnauthorized, errors.New("unauthorized"))
	}
	return ops.Access{User: c.Principal.User, Admin: c.Principal.Admin}, nil
}

// parseID reads a UUID of the request; one that is not is a 400 (legacy:
// parseID; the contract types the ids as plain strings).
func parseID(text string) (id.ID, error) {
	v, err := id.Parse(text)
	if err != nil {
		return id.ID{}, httpapi.BadRequest(err)
	}
	return v, nil
}

// fail is the refusal a cloud operation's error is (legacy: accessFailure and
// admissionFailure): another user's credential or run is 403 (the cells' owner
// refusal, amendments 525, 526), a Repository that cannot take an import 409
// (a busy one repository/busy), an unknown credential, run or Repository 404
// (cloud/credential-not-found), a run that cannot be cancelled or resumed 409
// (E77); everything else is the old plain error.
func fail(err error) error {
	var refusal problem.Refusal
	switch {
	case err == nil:
		return nil
	case errors.As(err, &refusal):
		return err
	case errors.Is(err, cloud.ErrAccessDenied):
		return problem.Refuse(problem.AboutForbidden, err)
	case errors.Is(err, repofs.ErrBusy), errors.Is(err, storage.ErrRepositoryBusy), errors.Is(err, upload.ErrBusy):
		return problem.Refuse(problem.RepositoryBusy, err)
	case errors.Is(err, storage.ErrRepositoryOffline), errors.Is(err, storage.ErrRepositoryIdentityError),
		errors.Is(err, storage.ErrRepositoryRecoveryRequired), errors.Is(err, storage.ErrRepositoryUploadPaused),
		errors.Is(err, storage.ErrRepositoryUploadLowSpace), errors.Is(err, storage.ErrRepositoryReadOnly):
		return problem.Refuse(problem.AboutConflict, err)
	case errors.Is(err, cloud.ErrNotCancellable), errors.Is(err, cloud.ErrNotResumable):
		return problem.Refuse(problem.AboutConflict, err)
	case errors.Is(err, cloud.ErrNotFound):
		return problem.Refuse(problem.CloudCredentialNotFound, err)
	}
	return err
}

// ---- inputs and outputs (legacy: api/cloud/cloud.go:37-92) ----

// ProvidersOutput is the provider list.
type ProvidersOutput struct{ Body ListCloudProvidersResponse }

// CredentialsOutput is the caller's credentials.
type CredentialsOutput struct{ Body ListCloudCredentialsResponse }

// CreateInput is a credential to create.
type CreateInput struct{ Body CreateCloudCredentialRequest }

// CredentialResultOutput is the answer of a creation or a reconnect.
type CredentialResultOutput struct{ Body CreateCloudCredentialResponse }

// CredentialInput names a credential.
type CredentialInput struct {
	ID string `path:"id" doc:"Credential UUID"`
}

// ChallengeInput is the answer to a credential's challenge.
type ChallengeInput struct {
	ID   string `path:"id" doc:"Credential UUID"`
	Body VerifyCloudAuthChallengeRequest
}

// ChallengeOutput is the verified credential.
type ChallengeOutput struct {
	Body VerifyCloudAuthChallengeResponse
}

// ReconnectInput is a credential to authenticate again.
type ReconnectInput struct {
	ID   string `path:"id" doc:"Credential UUID"`
	Body ReconnectCloudCredentialRequest
}

// SuccessOutput is a plain success.
type SuccessOutput struct{ Body dto.SuccessResponse }

// RepositoryInput names a Repository.
type RepositoryInput struct {
	ID string `path:"id" doc:"Repository UUID"`
}

// ImportInput starts an import of a Repository. Body selects one source when
// the Repository has several; it may be omitted only for a single source.
type ImportInput struct {
	ID   string                             `path:"id" doc:"Repository UUID"`
	Body *StartRepositoryCloudImportRequest `required:"false"`
}

// BindInput binds a source to a Repository.
type BindInput struct {
	ID   string `path:"id" doc:"Repository UUID"`
	Body BindRepositoryCloudSourceRequest
}

// ImportStartedOutput is a started or resumed import's run.
type ImportStartedOutput struct{ Body StartCloudImportResponse }

// RepositoryStatusOutput is a Repository's cloud sources.
type RepositoryStatusOutput struct{ Body RepositoryCloudStatusDTO }

// RunInput names an import run.
type RunInput struct {
	ID string `path:"id" doc:"Import run UUID"`
}

// RunOutput is one import run.
type RunOutput struct{ Body CloudImportRunDTO }

// ---- the DTOs, field for field and tag for tag the old server's (legacy:
// api/cloud/types.go) ----

// CloudProviderFieldDTO describes one provider-specific form input.
// Label, Placeholder, and HelpText carry frontend i18n keys.
type CloudProviderFieldDTO struct {
	Name         string               `json:"name" example:"username"`
	Label        string               `json:"label" example:"cloudProvider.icloud.field.username"`
	Type         string               `json:"type" example:"email"`
	Required     bool                 `json:"required" example:"true"`
	Placeholder  string               `json:"placeholder,omitempty" example:"you@example.com"`
	HelpText     string               `json:"help_text,omitempty"`
	Options      httpapi.List[Option] `json:"options,omitempty"`
	Autocomplete string               `json:"autocomplete,omitempty" example:"username"`
}

// Option is a generic select option.
type Option struct {
	Value string `json:"value" example:"com"`
	Label string `json:"label" example:"Global"`
}

// CloudProviderDTO describes a cloud provider that can create credentials.
// Title, Description, and SecurityNote carry frontend i18n keys.
type CloudProviderDTO struct {
	ID              string                              `json:"id" example:"icloud"`
	Title           string                              `json:"title" example:"cloudProvider.icloud.title"`
	Description     string                              `json:"description" example:"cloudProvider.icloud.description"`
	Status          string                              `json:"status" example:"enabled"`
	FormFields      httpapi.List[CloudProviderFieldDTO] `json:"form_fields"`
	ChallengeFields httpapi.List[CloudProviderFieldDTO] `json:"challenge_fields,omitempty"`
	SecurityNote    string                              `json:"security_note,omitempty"`
}

// ListCloudProvidersResponse is the response for listing provider descriptors.
type ListCloudProvidersResponse struct {
	Providers httpapi.List[CloudProviderDTO] `json:"providers"`
}

// CreateCloudCredentialRequest is the provider-neutral request body for creating a cloud credential.
type CreateCloudCredentialRequest struct {
	Provider    string            `json:"provider" minLength:"1" example:"icloud"`
	DisplayName string            `json:"display_name,omitempty" example:"Personal cloud account"`
	Inputs      map[string]string `json:"inputs"`
}

// VerifyCloudAuthChallengeRequest submits provider-specific challenge inputs.
type VerifyCloudAuthChallengeRequest struct {
	Inputs map[string]string `json:"inputs"`
}

// ReconnectCloudCredentialRequest is the request for reconnecting a credential.
type ReconnectCloudCredentialRequest struct {
	Inputs map[string]string `json:"inputs,omitempty"`
}

// CloudAuthChallengeDTO describes a pending credential authentication challenge.
// Title and Description carry frontend i18n keys; Params holds interpolation values.
type CloudAuthChallengeDTO struct {
	Type        string                              `json:"type" example:"verification_code"`
	Title       string                              `json:"title" example:"cloudProvider.icloud.challenge.sms.title"`
	Description string                              `json:"description" example:"cloudProvider.icloud.challenge.sms.description"`
	Params      map[string]string                   `json:"params,omitempty"`
	Fields      httpapi.List[CloudProviderFieldDTO] `json:"fields"`
}

// CloudCredentialDTO is a safe public view of a saved cloud credential.
type CloudCredentialDTO struct {
	ID             string            `json:"id" example:"550e8400-e29b-41d4-a716-446655440000"`
	OwnerID        int32             `json:"owner_id" example:"123"`
	Provider       string            `json:"provider" example:"icloud"`
	ProviderTitle  string            `json:"provider_title" example:"cloudProvider.icloud.title"`
	DisplayName    string            `json:"display_name" example:"Personal cloud account"`
	MaskedIdentity string            `json:"masked_identity" example:"u***r@example.com"`
	Status         string            `json:"status" example:"connected"`
	PublicConfig   map[string]string `json:"public_config,omitempty"`
	CreatedAt      time.Time         `json:"created_at"`
	UpdatedAt      time.Time         `json:"updated_at"`
}

// CreateCloudCredentialResponse is the response for credential creation.
type CreateCloudCredentialResponse struct {
	Credential CloudCredentialDTO     `json:"credential"`
	AuthStatus string                 `json:"auth_status" example:"connected"`
	Challenge  *CloudAuthChallengeDTO `json:"challenge,omitempty"`
}

// VerifyCloudAuthChallengeResponse is returned after challenge verification.
type VerifyCloudAuthChallengeResponse struct {
	Credential CloudCredentialDTO `json:"credential"`
	AuthStatus string             `json:"auth_status" example:"connected"`
}

// ListCloudCredentialsResponse is the response for listing cloud credentials.
type ListCloudCredentialsResponse struct {
	Credentials httpapi.List[CloudCredentialDTO] `json:"credentials"`
}

// ProblemReferenceDTO is the reference to cloud/import-failed of a failed or
// interrupted run (legacy: api/problem/problem.go:483-495).
type ProblemReferenceDTO struct {
	Type      string `json:"type"`
	Instance  string `json:"instance"`
	Retryable bool   `json:"retryable"`
}

// Schema documents the reference as the contract's ProblemReference union,
// as the old Reference did (legacy: api/problem/problem.go:491-495).
func (ProblemReferenceDTO) Schema(huma.Registry) *huma.Schema {
	return &huma.Schema{Ref: "#/components/schemas/ProblemReference"}
}

// CloudImportRunDTO is a safe public view of a repo-scoped cloud import run.
type CloudImportRunDTO struct {
	ID              string               `json:"id" example:"550e8400-e29b-41d4-a716-446655440000"`
	OwnerID         int32                `json:"owner_id" example:"123"`
	RepositoryID    string               `json:"repository_id" example:"550e8400-e29b-41d4-a716-446655440000"`
	CredentialID    string               `json:"credential_id" example:"550e8400-e29b-41d4-a716-446655440000"`
	Provider        string               `json:"provider" example:"icloud"`
	Status          string               `json:"status" example:"running"`
	TotalSeen       int64                `json:"total_seen" example:"120"`
	DownloadedCount int64                `json:"downloaded_count" example:"80"`
	ImportedCount   int64                `json:"imported_count" example:"75"`
	SkippedCount    int64                `json:"skipped_count" example:"40"`
	FailedCount     int64                `json:"failed_count" example:"5"`
	Problem         *ProblemReferenceDTO `json:"problem,omitempty"`
	StartedAt       *time.Time           `json:"started_at,omitempty"`
	FinishedAt      *time.Time           `json:"finished_at,omitempty"`
	CreatedAt       time.Time            `json:"created_at"`
	UpdatedAt       time.Time            `json:"updated_at"`
}

// StartCloudImportResponse is returned when a cloud import run is queued.
type StartCloudImportResponse struct {
	Run CloudImportRunDTO `json:"run"`
}

// BindRepositoryCloudSourceRequest binds one credential and provider-specific
// remote scope to an existing repository.
type BindRepositoryCloudSourceRequest struct {
	CredentialID string            `json:"credential_id" minLength:"1" format:"uuid"`
	RemoteScope  map[string]string `json:"remote_scope,omitempty"`
}

// StartRepositoryCloudImportRequest selects one source when a repository has
// multiple cloud connections. It may be omitted only for a single source.
type StartRepositoryCloudImportRequest struct {
	CredentialID string `json:"credential_id,omitempty"`
}

// RepositoryCloudSourceDTO describes one connection independently of all
// other cloud sources bound to the repository.
type RepositoryCloudSourceDTO struct {
	Provider      string             `json:"provider"`
	OwnerID       int32              `json:"owner_id"`
	Enabled       bool               `json:"enabled"`
	RemoteScope   map[string]string  `json:"remote_scope" required:"false"`
	Credential    CloudCredentialDTO `json:"credential"`
	LatestRun     *CloudImportRunDTO `json:"latest_run,omitempty"`
	LastImportRun string             `json:"last_import_run_id,omitempty"`
}

// RepositoryCloudStatusDTO describes a repository's cloud binding: every
// source, and the first one's facts again at the top level, as the single
// binding the old client read.
type RepositoryCloudStatusDTO struct {
	Sources       httpapi.List[RepositoryCloudSourceDTO] `json:"sources"`
	Provider      string                                 `json:"provider,omitempty" example:"icloud"`
	OwnerID       int32                                  `json:"owner_id,omitempty" example:"123"`
	Enabled       bool                                   `json:"enabled" example:"true"`
	Credential    *CloudCredentialDTO                    `json:"credential,omitempty"`
	LatestRun     *CloudImportRunDTO                     `json:"latest_run,omitempty"`
	LastImportRun string                                 `json:"last_import_run_id,omitempty"`
}

// ---- handlers ----

func fieldDTOs(fields []ops.Field) httpapi.List[CloudProviderFieldDTO] {
	out := make(httpapi.List[CloudProviderFieldDTO], 0, len(fields))
	for _, f := range fields {
		d := CloudProviderFieldDTO{Name: f.Name, Label: f.Label, Type: f.Type, Required: f.Required, Placeholder: f.Placeholder,
			HelpText: f.HelpText, Autocomplete: f.Autocomplete}
		for _, o := range f.Options {
			d.Options = append(d.Options, Option{Value: o.Value, Label: o.Label})
		}
		out = append(out, d)
	}
	return out
}

func providers(svc Reads, _ *httpapi.Call, _ *struct{}) (*ProvidersOutput, error) {
	items := make([]CloudProviderDTO, 0, len(svc.Providers()))
	for _, p := range svc.Providers() {
		items = append(items, CloudProviderDTO{
			ID: string(p.ID), Title: p.Title, Description: p.Description, Status: p.Status,
			FormFields: fieldDTOs(p.FormFields), ChallengeFields: fieldDTOs(p.ChallengeFields), SecurityNote: p.SecurityNote,
		})
	}
	return &ProvidersOutput{Body: ListCloudProvidersResponse{Providers: items}}, nil
}

func credentialDTO(c cloud.Credential, title func(string) string) CloudCredentialDTO {
	return CloudCredentialDTO{
		ID: c.ID.String(), OwnerID: int32(c.Owner), Provider: c.Provider, ProviderTitle: title(c.Provider),
		DisplayName: c.DisplayName, MaskedIdentity: c.MaskedIdentity, Status: string(c.Status),
		PublicConfig: nonEmpty(c.PublicConfig), CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt,
	}
}

// nonEmpty is nil for a map with nothing in it, which the old DTO omitted.
func nonEmpty(m map[string]string) map[string]string {
	if len(m) == 0 {
		return nil
	}
	return m
}

func listCredentials(svc Reads, c *httpapi.Call, _ *struct{}) (*CredentialsOutput, error) {
	rows, err := svc.Credentials(c.Read.Reader, c.Deadline(wait.ReadSnapshot), c.Read.Scope)
	if err != nil {
		return nil, fail(err)
	}
	items := make([]CloudCredentialDTO, 0, len(rows))
	for _, r := range rows {
		items = append(items, credentialDTO(r, svc.ProviderTitle))
	}
	return &CredentialsOutput{Body: ListCloudCredentialsResponse{Credentials: items}}, nil
}

func challengeDTO(ch *ops.Challenge) *CloudAuthChallengeDTO {
	if ch == nil {
		return nil
	}
	return &CloudAuthChallengeDTO{Type: ch.Type, Title: ch.Title, Description: ch.Description, Params: ch.Params, Fields: fieldDTOs(ch.Fields)}
}

func authResponse(out ops.AuthOut, title func(string) string) *CredentialResultOutput {
	return &CredentialResultOutput{Body: CreateCloudCredentialResponse{
		Credential: credentialDTO(out.Credential, title), AuthStatus: out.AuthStatus, Challenge: challengeDTO(out.Challenge),
	}}
}

func createCredential(svc Writes, c *httpapi.Call, in *CreateInput) (*CredentialResultOutput, error) {
	acc, err := access(c)
	if err != nil {
		return nil, err
	}
	out, err := svc.CreateCredential(c, ops.CreateIn{Provider: in.Body.Provider, DisplayName: in.Body.DisplayName, Inputs: in.Body.Inputs, Access: acc})
	if err != nil {
		return nil, fail(err)
	}
	return authResponse(out, svc.ProviderTitle), nil
}

func authChallenge(svc Writes, c *httpapi.Call, in *ChallengeInput) (*ChallengeOutput, error) {
	acc, err := access(c)
	if err != nil {
		return nil, err
	}
	credential, err := parseID(in.ID)
	if err != nil {
		return nil, err
	}
	out, err := svc.VerifyChallenge(c, credential, in.Body.Inputs, acc)
	if err != nil {
		return nil, fail(err)
	}
	return &ChallengeOutput{Body: VerifyCloudAuthChallengeResponse{Credential: credentialDTO(out.Credential, svc.ProviderTitle), AuthStatus: out.AuthStatus}}, nil
}

func disconnect(svc Writes, c *httpapi.Call, in *CredentialInput) (*SuccessOutput, error) {
	acc, err := access(c)
	if err != nil {
		return nil, err
	}
	credential, err := parseID(in.ID)
	if err != nil {
		return nil, err
	}
	if err := svc.Disconnect(c, credential, acc); err != nil {
		return nil, fail(err)
	}
	return &SuccessOutput{Body: dto.SuccessResponse{Message: "credential disconnected"}}, nil
}

func reconnect(svc Writes, c *httpapi.Call, in *ReconnectInput) (*CredentialResultOutput, error) {
	acc, err := access(c)
	if err != nil {
		return nil, err
	}
	credential, err := parseID(in.ID)
	if err != nil {
		return nil, err
	}
	out, err := svc.Reconnect(c, credential, in.Body.Inputs, acc)
	if err != nil {
		return nil, fail(err)
	}
	return authResponse(out, svc.ProviderTitle), nil
}

func removeCredential(svc Writes, c *httpapi.Call, in *CredentialInput) (*SuccessOutput, error) {
	acc, err := access(c)
	if err != nil {
		return nil, err
	}
	credential, err := parseID(in.ID)
	if err != nil {
		return nil, err
	}
	if err := svc.RemoveCredential(c, credential, acc); err != nil {
		return nil, fail(err)
	}
	return &SuccessOutput{Body: dto.SuccessResponse{Message: "credential removed"}}, nil
}

// deprecatedSync always refuses (legacy: "deprecated endpoint").
func deprecatedSync(_ Writes, _ *httpapi.Call, _ *struct{}) (*struct{}, error) {
	return nil, problem.Refuse(problem.AboutBadRequest, errors.New("deprecated endpoint"))
}

func runDTO(r cloud.ImportRun) CloudImportRunDTO {
	d := CloudImportRunDTO{
		ID: r.ID.String(), OwnerID: int32(r.Owner), RepositoryID: r.Repository.String(), CredentialID: r.Credential.String(),
		Provider: r.Provider, Status: string(r.Status), TotalSeen: r.TotalSeen, DownloadedCount: r.DownloadedCount,
		ImportedCount: r.ImportedCount, SkippedCount: r.SkippedCount, FailedCount: r.FailedCount,
		StartedAt: timePtr(r.StartedAt), FinishedAt: timePtr(r.FinishedAt), CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
	if r.Status == cloud.RunFailed || r.Status == cloud.RunInterrupted {
		row, _ := problem.Lookup(problem.CloudImportFailed)
		d.Problem = &ProblemReferenceDTO{Type: row.Type, Instance: problem.StableInstance(problem.CloudImportFailed, r.ID.String()), Retryable: true}
	}
	return d
}

func timePtr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func getRun(svc Reads, c *httpapi.Call, in *RunInput) (*RunOutput, error) {
	run, err := parseID(in.ID)
	if err != nil {
		return nil, err
	}
	r, err := svc.Run(c.Read.Reader, c.Deadline(wait.ReadSnapshot), c.Read.Scope, run)
	if err != nil {
		return nil, fail(err)
	}
	return &RunOutput{Body: runDTO(r)}, nil
}

func cancelRun(svc Writes, c *httpapi.Call, in *RunInput) (*RunOutput, error) {
	acc, err := access(c)
	if err != nil {
		return nil, err
	}
	run, err := parseID(in.ID)
	if err != nil {
		return nil, err
	}
	r, err := svc.CancelRun(c, run, acc)
	if err != nil {
		return nil, fail(err)
	}
	return &RunOutput{Body: runDTO(r)}, nil
}

func resumeRun(svc Writes, c *httpapi.Call, in *RunInput) (*ImportStartedOutput, error) {
	acc, err := access(c)
	if err != nil {
		return nil, err
	}
	run, err := parseID(in.ID)
	if err != nil {
		return nil, err
	}
	r, err := svc.ResumeRun(c, run, acc)
	if err != nil {
		return nil, fail(err)
	}
	return &ImportStartedOutput{Body: StartCloudImportResponse{Run: runDTO(r)}}, nil
}

func repositoryStatus(svc Reads, c *httpapi.Call, in *RepositoryInput) (*RepositoryStatusOutput, error) {
	repository, err := parseID(in.ID)
	if err != nil {
		return nil, err
	}
	st, err := svc.RepositoryStatus(c.Read.Reader, c.Deadline(wait.ReadSnapshot), c.Read.Scope, repository)
	if err != nil {
		return nil, fail(err)
	}
	out := RepositoryCloudStatusDTO{Sources: make([]RepositoryCloudSourceDTO, 0, len(st.Sources))}
	for _, s := range st.Sources {
		item := RepositoryCloudSourceDTO{
			Provider: s.Binding.Provider, OwnerID: int32(s.Binding.Owner), Enabled: s.Binding.Enabled,
			RemoteScope: nonEmpty(s.Binding.RemoteScope), Credential: credentialDTO(s.Credential, svc.ProviderTitle),
		}
		if !s.Binding.LastRun.IsZero() {
			item.LastImportRun = s.Binding.LastRun.String()
		}
		if s.LatestRun != nil {
			run := runDTO(*s.LatestRun)
			item.LatestRun = &run
		}
		out.Sources = append(out.Sources, item)
	}
	if len(out.Sources) > 0 {
		first := out.Sources[0]
		out.Provider, out.OwnerID, out.Enabled, out.LastImportRun = first.Provider, first.OwnerID, first.Enabled, first.LastImportRun
		cred := first.Credential
		out.Credential, out.LatestRun = &cred, first.LatestRun
	}
	return &RepositoryStatusOutput{Body: out}, nil
}

func startImport(svc Writes, c *httpapi.Call, in *ImportInput) (*ImportStartedOutput, error) {
	acc, err := access(c)
	if err != nil {
		return nil, err
	}
	repository, err := parseID(in.ID)
	if err != nil {
		return nil, err
	}
	var credential id.ID
	if in.Body != nil && in.Body.CredentialID != "" {
		if credential, err = parseID(in.Body.CredentialID); err != nil {
			return nil, err
		}
	}
	run, err := svc.StartImport(c, ops.StartIn{Repository: repository, Credential: credential, Access: acc})
	if err != nil {
		return nil, fail(err)
	}
	return &ImportStartedOutput{Body: StartCloudImportResponse{Run: runDTO(run)}}, nil
}

func bindSource(svc Writes, c *httpapi.Call, in *BindInput) (*ImportStartedOutput, error) {
	acc, err := access(c)
	if err != nil {
		return nil, err
	}
	repository, err := parseID(in.ID)
	if err != nil {
		return nil, err
	}
	credential, err := parseID(in.Body.CredentialID)
	if err != nil {
		return nil, err
	}
	run, err := svc.BindAndStart(c, ops.BindIn{Repository: repository, Credential: credential, RemoteScope: in.Body.RemoteScope, Access: acc})
	if err != nil {
		return nil, fail(err)
	}
	return &ImportStartedOutput{Body: StartCloudImportResponse{Run: runDTO(run)}}, nil
}
