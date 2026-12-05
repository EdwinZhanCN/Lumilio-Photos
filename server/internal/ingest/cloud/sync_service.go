package cloud

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"server/internal/catalog/catalogtx"
	"server/internal/catalog/dbtypes"
	"server/internal/catalog/repo"
	"server/internal/foundation/secretbox"
	"server/internal/ingest/cloud/icloud"
	"server/internal/ingest/sourcing"
	"server/internal/storage"
	"server/internal/storage/admission"
	"server/internal/storage/storagestate"
)

const (
	CredentialStatusConnected        = "connected"
	CredentialStatusPendingChallenge = "pending_challenge"
	CredentialStatusDisabled         = "disabled"
	CredentialStatusError            = "error"
	CredentialStatusRemoved          = "removed"

	ImportRunStatusQueued      = "queued"
	ImportRunStatusRunning     = "running"
	ImportRunStatusCompleted   = "completed"
	ImportRunStatusFailed      = "failed"
	ImportRunStatusInterrupted = "interrupted"
)

var ErrCredentialAccessDenied = errors.New("cloud credential access denied")

// CredentialAccess identifies the caller for owner-scoped cloud operations.
// Administrators may access every credential; other users may access only
// credentials, bindings, and import runs owned by UserID.
type CredentialAccess struct {
	UserID  int32
	IsAdmin bool
}

// CreateCloudCredentialInput holds provider-neutral credential inputs.
type CreateCloudCredentialInput struct {
	Provider    ProviderKind
	DisplayName string
	Inputs      map[string]string
	Access      CredentialAccess
}

// CreateCloudCredentialResult is returned after attempting provider auth.
type CreateCloudCredentialResult struct {
	Credential Credential
	AuthStatus string
	Challenge  *AuthChallenge
}

// VerifyCredentialChallengeInput holds provider challenge inputs.
type VerifyCredentialChallengeInput struct {
	CredentialID uuid.UUID
	Inputs       map[string]string
	Access       CredentialAccess
}

// StartRepositoryImportInput identifies a repository import request.
type StartRepositoryImportInput struct {
	RepositoryID  uuid.UUID
	CredentialID  uuid.UUID
	ResumeOfRunID *string
	Access        CredentialAccess
}

// BindRepositoryCredentialInput binds a repo to a credential and starts import.
type BindRepositoryCredentialInput struct {
	RepositoryID uuid.UUID
	CredentialID uuid.UUID
	RemoteScope  map[string]string
	Access       CredentialAccess
}

// RepositoryCloudSource describes one independently resumable source bound to
// a repository. Multiple credentials from the same provider remain distinct.
type RepositoryCloudSource struct {
	Binding    Binding
	Credential Credential
	LatestRun  *ImportRun
}

// RepositoryCloudStatus describes a repository's cloud binding and latest run.
type RepositoryCloudStatus struct {
	Sources    []RepositoryCloudSource
	Binding    *Binding
	Credential *Credential
	LatestRun  *ImportRun
}

// CloudSyncService manages cloud providers, credentials, and repo-scoped imports.
type CloudSyncService interface {
	ListProviders(ctx context.Context) ([]ProviderDescriptor, error)
	ListCredentials(ctx context.Context, access CredentialAccess) ([]Credential, error)
	CreateCredential(ctx context.Context, input CreateCloudCredentialInput) (CreateCloudCredentialResult, error)
	VerifyCredentialChallenge(ctx context.Context, input VerifyCredentialChallengeInput) (CreateCloudCredentialResult, error)
	DisconnectCredential(ctx context.Context, credentialID uuid.UUID, access CredentialAccess) error
	ReconnectCredential(ctx context.Context, input ReconnectCredentialInput) (CreateCloudCredentialResult, error)
	RemoveCredential(ctx context.Context, credentialID uuid.UUID, access CredentialAccess) error
	BindRepositoryCredentialAndStartImport(ctx context.Context, input BindRepositoryCredentialInput) (uuid.UUID, error)
	StartRepositoryImport(ctx context.Context, input StartRepositoryImportInput) (uuid.UUID, error)
	GetRepositoryCloudStatus(ctx context.Context, repositoryID uuid.UUID, access CredentialAccess) (RepositoryCloudStatus, error)
	GetImportRun(ctx context.Context, runID uuid.UUID, access CredentialAccess) (ImportRun, error)
	CancelImportRun(ctx context.Context, runID uuid.UUID, access CredentialAccess) (ImportRun, error)
	ResumeImportRun(ctx context.Context, runID uuid.UUID, access CredentialAccess) (uuid.UUID, error)
	RecoverInterruptedRuns(ctx context.Context) error
	ProviderTitle(provider ProviderKind) string
}

// ReconnectCredentialInput holds inputs for reconnecting a disabled/error credential.
type ReconnectCredentialInput struct {
	CredentialID uuid.UUID
	Inputs       map[string]string // optional; if empty, tries existing session
	Access       CredentialAccess
}

type pendingICloudAuth struct {
	client    *icloud.Client
	phoneID   int
	phoneMode string
}

type pendingCredentialAuth struct {
	provider ProviderKind
	state    any
}

// activeImport tracks an in-flight import run so it can be single-flighted per
// repository and cancelled (e.g. when its credential is disabled).
type activeImport struct {
	repoID       uuid.UUID
	credentialID uuid.UUID
	cancel       context.CancelFunc
	done         chan struct{}
}

type cloudSyncService struct {
	queries       *repo.Queries
	materializer  *sourcing.SourceMaterializer
	staging       storage.StagingManager
	logger        *zap.Logger
	registry      *ProviderRegistry
	secretBox     *secretbox.Box
	capacityGuard RepositoryCapacityGuard

	mu            sync.Mutex
	pendingAuth   map[uuid.UUID]pendingCredentialAuth
	activeImports map[uuid.UUID]*activeImport // keyed by run ID
}

// NewCloudSyncService creates a CloudSyncService.
func NewCloudSyncService(
	queries *repo.Queries,
	materializer *sourcing.SourceMaterializer,
	staging storage.StagingManager,
	capacityGuard RepositoryCapacityGuard,
	secretKeyPath string,
	cloudStateDir string,
	logger *zap.Logger,
) CloudSyncService {
	if logger == nil {
		logger = zap.NewNop()
	}
	scopedLogger := logger.With(zap.String("component", "cloud_sync_service"))
	box, err := secretbox.New(strings.TrimSpace(secretKeyPath), "cloud.credentials.encryption.v1")
	if err != nil {
		scopedLogger.Warn("cloud credential secret box unavailable", zap.Error(err))
	}
	return &cloudSyncService{
		queries:       queries,
		materializer:  materializer,
		staging:       staging,
		logger:        scopedLogger,
		registry:      NewDefaultProviderRegistry(cloudStateDir),
		secretBox:     box,
		capacityGuard: capacityGuard,
		pendingAuth:   make(map[uuid.UUID]pendingCredentialAuth),
		activeImports: make(map[uuid.UUID]*activeImport),
	}
}

// RecoverInterruptedRuns flags any import run left in queued/running (e.g. by a
// crash or restart) as interrupted.
func (s *cloudSyncService) RecoverInterruptedRuns(ctx context.Context) error {
	if err := s.queries.FinalizeStaleCloudImportCancellations(ctx); err != nil {
		return err
	}
	if err := s.queries.MarkStaleCloudImportRunsInterrupted(ctx); err != nil {
		return err
	}
	_, err := s.queries.ResetRepositoriesByActivity(ctx, repo.ResetRepositoriesByActivityParams{
		Activity:  storagestate.RepositoryActivityImporting,
		UpdatedAt: dbtypes.NewTimestamp(time.Now().UTC()),
	})
	return err
}

func (s *cloudSyncService) ListProviders(ctx context.Context) ([]ProviderDescriptor, error) {
	_ = ctx
	providers := s.registry.List()
	descriptors := make([]ProviderDescriptor, 0, len(providers))
	for _, provider := range providers {
		descriptors = append(descriptors, provider.Descriptor())
	}
	return descriptors, nil
}

func (s *cloudSyncService) ListCredentials(ctx context.Context, access CredentialAccess) ([]Credential, error) {
	var rows []repo.CloudCredential
	var err error
	if access.IsAdmin {
		rows, err = s.queries.ListCloudCredentials(ctx)
	} else {
		rows, err = s.queries.ListCloudCredentialsForOwner(ctx, access.UserID)
	}
	if err != nil {
		return nil, err
	}
	return toCredentials(rows), nil
}

func (s *cloudSyncService) ProviderTitle(provider ProviderKind) string {
	credentialProvider, err := s.registry.Get(provider)
	if err != nil {
		return string(provider)
	}
	return credentialProvider.Descriptor().Title
}

func (s *cloudSyncService) CreateCredential(ctx context.Context, input CreateCloudCredentialInput) (CreateCloudCredentialResult, error) {
	provider, err := s.registry.Get(input.Provider)
	if err != nil {
		return CreateCloudCredentialResult{}, err
	}

	identity, err := provider.Identity(input.Inputs)
	if err != nil {
		return CreateCloudCredentialResult{}, err
	}

	credentialID := uuid.New()
	displayName := strings.TrimSpace(input.DisplayName)
	if displayName == "" {
		displayName = identity.DefaultDisplayName
	}
	artifactDir := provider.DefaultArtifactDir(credentialID)

	existing, err := s.queries.GetCloudCredentialByIdentity(ctx, repo.GetCloudCredentialByIdentityParams{
		Provider:     string(input.Provider),
		IdentityHash: identity.IdentityHash,
	})
	if err == nil {
		if err := authorizeCredential(existing, input.Access); err != nil {
			return CreateCloudCredentialResult{}, err
		}
		credentialID = existing.CredentialID
		if strings.TrimSpace(existing.DisplayName) != "" {
			displayName = existing.DisplayName
		}
		if existing.ArtifactDir != nil && strings.TrimSpace(*existing.ArtifactDir) != "" {
			artifactDir = *existing.ArtifactDir
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return CreateCloudCredentialResult{}, err
	}

	authResult, err := provider.Authenticate(ctx, CredentialAuthInput{
		CredentialID: credentialID,
		DisplayName:  displayName,
		Inputs:       input.Inputs,
		ArtifactDir:  artifactDir,
		Identity:     identity,
	})
	if err != nil {
		return CreateCloudCredentialResult{}, err
	}

	credential, err := s.upsertCredentialForAuth(ctx, credentialID, input.Provider, displayName, identity, authResult, input.Access)
	if err != nil {
		return CreateCloudCredentialResult{}, err
	}
	if authResult.PendingState != nil {
		s.mu.Lock()
		s.pendingAuth[credentialID] = pendingCredentialAuth{provider: input.Provider, state: authResult.PendingState}
		s.mu.Unlock()
	}
	return CreateCloudCredentialResult{
		Credential: toCredential(credential),
		AuthStatus: authResult.AuthStatus,
		Challenge:  authResult.Challenge,
	}, nil
}

func (s *cloudSyncService) VerifyCredentialChallenge(ctx context.Context, input VerifyCredentialChallengeInput) (CreateCloudCredentialResult, error) {
	credential, err := s.getAuthorizedCredential(ctx, input.CredentialID, input.Access)
	if err != nil {
		return CreateCloudCredentialResult{}, err
	}

	s.mu.Lock()
	pending, ok := s.pendingAuth[input.CredentialID]
	s.mu.Unlock()
	if !ok {
		return CreateCloudCredentialResult{}, fmt.Errorf("no pending authentication challenge for credential")
	}

	provider, err := s.registry.Get(pending.provider)
	if err != nil {
		return CreateCloudCredentialResult{}, err
	}

	authResult, err := provider.VerifyChallenge(ctx, CredentialChallengeInput{
		Credential:   credential,
		Inputs:       input.Inputs,
		PendingState: pending.state,
	})
	if err != nil {
		_, _ = s.queries.UpdateCloudCredentialStatus(ctx, repo.UpdateCloudCredentialStatusParams{
			CredentialID: input.CredentialID,
			Status:       CredentialStatusError,
		})
		return CreateCloudCredentialResult{}, err
	}

	updated, err := s.updateCredentialAuthState(ctx, credential, authResult)
	if err != nil {
		return CreateCloudCredentialResult{}, err
	}
	s.mu.Lock()
	delete(s.pendingAuth, input.CredentialID)
	s.mu.Unlock()
	return CreateCloudCredentialResult{Credential: toCredential(updated), AuthStatus: authResult.AuthStatus}, nil
}

func (s *cloudSyncService) DisconnectCredential(ctx context.Context, credentialID uuid.UUID, access CredentialAccess) error {
	if _, err := s.getAuthorizedCredential(ctx, credentialID, access); err != nil {
		return err
	}
	_, err := s.queries.UpdateCloudCredentialStatus(ctx, repo.UpdateCloudCredentialStatusParams{
		CredentialID: credentialID,
		Status:       CredentialStatusDisabled,
	})
	if err == nil {
		s.cancelCredentialWork(credentialID)
	}
	return err
}

func (s *cloudSyncService) ReconnectCredential(ctx context.Context, input ReconnectCredentialInput) (CreateCloudCredentialResult, error) {
	credential, err := s.getAuthorizedCredential(ctx, input.CredentialID, input.Access)
	if err != nil {
		return CreateCloudCredentialResult{}, fmt.Errorf("credential not found: %w", err)
	}
	if credential.Status == CredentialStatusConnected && len(input.Inputs) == 0 {
		return CreateCloudCredentialResult{Credential: toCredential(credential), AuthStatus: AuthStatusConnected}, nil
	}

	provider, err := s.registry.Get(ProviderKind(credential.Provider))
	if err != nil {
		return CreateCloudCredentialResult{}, err
	}

	artifactDir := stringPtrValue(credential.ArtifactDir)
	password := strings.TrimSpace(input.Inputs["password"])

	if password == "" {
		// Try existing session
		importer, err := provider.NewImporter(ctx, credential)
		if err != nil {
			return CreateCloudCredentialResult{
				Credential: toCredential(credential),
				AuthStatus: AuthStatusPasswordRequired,
			}, nil
		}
		if authenticator, ok := importer.(interface{ ForceAuth(context.Context) error }); ok {
			if err := authenticator.ForceAuth(ctx); err != nil {
				return CreateCloudCredentialResult{
					Credential: toCredential(credential),
					AuthStatus: AuthStatusPasswordRequired,
				}, nil
			}
		}
		// Session is valid, restore connected status
		updated, err := s.queries.UpdateCloudCredentialStatus(ctx, repo.UpdateCloudCredentialStatusParams{
			CredentialID: input.CredentialID,
			Status:       CredentialStatusConnected,
		})
		if err != nil {
			return CreateCloudCredentialResult{}, err
		}
		return CreateCloudCredentialResult{Credential: toCredential(updated), AuthStatus: AuthStatusConnected}, nil
	}

	// Full re-authentication with password
	identity, _ := provider.Identity(map[string]string{
		"username": credential.MaskedIdentity,
		"domain":   unmarshalPublicConfig(credential.PublicConfig)["domain"],
	})

	authResult, err := provider.Authenticate(ctx, CredentialAuthInput{
		CredentialID: input.CredentialID,
		DisplayName:  credential.DisplayName,
		Inputs:       input.Inputs,
		ArtifactDir:  artifactDir,
		Identity:     identity,
	})
	if err != nil {
		return CreateCloudCredentialResult{}, fmt.Errorf("reconnect authentication failed: %w", err)
	}

	updated, err := s.updateCredentialAuthState(ctx, credential, authResult)
	if err != nil {
		return CreateCloudCredentialResult{}, err
	}
	if authResult.PendingState != nil {
		s.mu.Lock()
		s.pendingAuth[input.CredentialID] = pendingCredentialAuth{provider: ProviderKind(credential.Provider), state: authResult.PendingState}
		s.mu.Unlock()
	}
	return CreateCloudCredentialResult{
		Credential: toCredential(updated),
		AuthStatus: authResult.AuthStatus,
		Challenge:  authResult.Challenge,
	}, nil
}

func (s *cloudSyncService) RemoveCredential(ctx context.Context, credentialID uuid.UUID, access CredentialAccess) error {
	credential, err := s.getAuthorizedCredential(ctx, credentialID, access)
	if err != nil {
		return fmt.Errorf("credential not found: %w", err)
	}

	s.cancelCredentialWork(credentialID)

	if err := s.queries.DisableRepositoryCloudBindingsByCredential(ctx, credentialID); err != nil {
		s.logger.Warn("failed to disable bindings on credential removal", zap.Error(err))
	}

	// Import receipts and source history retain a foreign key to the credential.
	// Retire secrets and identity in place rather than destroying that durable
	// provenance or making cancellation race a DELETE RESTRICT failure.
	if _, err := s.queries.RetireCloudCredential(ctx, credentialID); err != nil {
		return fmt.Errorf("retire credential: %w", err)
	}

	if dir := stringPtrValue(credential.ArtifactDir); dir != "" {
		if err := os.RemoveAll(dir); err != nil {
			s.logger.Warn("failed to remove credential artifact directory", zap.String("dir", dir), zap.Error(err))
		}
	}

	return nil
}

func (s *cloudSyncService) cancelCredentialWork(credentialID uuid.UUID) {
	s.mu.Lock()
	delete(s.pendingAuth, credentialID)
	for _, imp := range s.activeImports {
		if imp.credentialID == credentialID && imp.cancel != nil {
			imp.cancel()
		}
	}
	s.mu.Unlock()
}

func (s *cloudSyncService) BindRepositoryCredentialAndStartImport(ctx context.Context, input BindRepositoryCredentialInput) (uuid.UUID, error) {
	credential, err := s.getAuthorizedCredential(ctx, input.CredentialID, input.Access)
	if err != nil {
		return uuid.Nil, err
	}
	if credential.Status != CredentialStatusConnected {
		return uuid.Nil, fmt.Errorf("cloud credential is not connected")
	}

	if _, err := s.registry.Get(ProviderKind(credential.Provider)); err != nil {
		return uuid.Nil, err
	}

	remoteScope, err := marshalRemoteScope(input.RemoteScope)
	if err != nil {
		return uuid.Nil, err
	}
	if _, err := s.queries.UpsertRepositoryCloudBinding(ctx, repo.UpsertRepositoryCloudBindingParams{
		RepositoryID: input.RepositoryID,
		CredentialID: input.CredentialID,
		Provider:     credential.Provider,
		OwnerID:      credential.OwnerID,
		RemoteScope:  remoteScope,
	}); err != nil {
		return uuid.Nil, err
	}
	// Binding is the explicit scope-change boundary. Restart provider paging so
	// a newly selected scope cannot inherit a cursor from a different album.
	if err := s.queries.DeleteCloudSyncCursorForSource(ctx, repo.DeleteCloudSyncCursorForSourceParams{
		RepositoryID: input.RepositoryID,
		CredentialID: input.CredentialID,
		Provider:     credential.Provider,
	}); err != nil {
		return uuid.Nil, err
	}

	return s.StartRepositoryImport(ctx, StartRepositoryImportInput{
		RepositoryID: input.RepositoryID,
		CredentialID: input.CredentialID,
		Access:       input.Access,
	})
}

func (s *cloudSyncService) StartRepositoryImport(ctx context.Context, input StartRepositoryImportInput) (uuid.UUID, error) {
	var binding repo.RepositoryCloudBinding
	var err error
	if input.CredentialID != uuid.Nil {
		binding, err = s.queries.GetActiveRepositoryCloudBindingByCredential(ctx, repo.GetActiveRepositoryCloudBindingByCredentialParams{
			RepositoryID: input.RepositoryID,
			CredentialID: input.CredentialID,
		})
	} else {
		binding, err = s.queries.GetActiveRepositoryCloudBinding(ctx, input.RepositoryID)
	}
	if err != nil {
		return uuid.Nil, err
	}
	if !binding.Enabled {
		return uuid.Nil, fmt.Errorf("repository cloud binding is disabled")
	}
	if !input.Access.IsAdmin && binding.OwnerID != input.Access.UserID {
		return uuid.Nil, ErrCredentialAccessDenied
	}

	credential, err := s.queries.GetCloudCredential(ctx, binding.CredentialID)
	if err != nil {
		return uuid.Nil, err
	}
	if credential.Status != CredentialStatusConnected {
		return uuid.Nil, fmt.Errorf("cloud credential is not connected")
	}
	if _, err := s.registry.Get(ProviderKind(credential.Provider)); err != nil {
		return uuid.Nil, err
	}

	repository, err := storage.ReadRepository(ctx, s.queries, input.RepositoryID)
	if err != nil {
		return uuid.Nil, err
	}
	if err := admission.CheckUpload(repository, admission.WriteFacts{}); err != nil {
		return uuid.Nil, err
	}

	runID := uuid.New()
	s.mu.Lock()
	for _, imp := range s.activeImports {
		if imp.repoID == input.RepositoryID {
			s.mu.Unlock()
			return uuid.Nil, fmt.Errorf("an import is already running for this repository")
		}
	}
	entry := &activeImport{repoID: input.RepositoryID, credentialID: binding.CredentialID, done: make(chan struct{})}
	s.activeImports[runID] = entry
	s.mu.Unlock()

	if _, err := s.queries.BeginRepositoryActivity(ctx, repo.BeginRepositoryActivityParams{
		RepoID: input.RepositoryID, Activity: storagestate.RepositoryActivityImporting,
		UpdatedAt: dbtypes.NewTimestamp(time.Now().UTC()),
	}); err != nil {
		s.finishActiveImport(runID)
		return uuid.Nil, fmt.Errorf("repository is unavailable or busy: %w", err)
	}
	releaseActivity := true
	defer func() {
		if releaseActivity {
			cleanup, cancel := catalogtx.CleanupContext(ctx)
			defer cancel()
			_, _ = s.queries.FinishRepositoryActivity(cleanup, repo.FinishRepositoryActivityParams{
				RepoID: input.RepositoryID, Activity: storagestate.RepositoryActivityImporting,
				UpdatedAt: dbtypes.NewTimestamp(time.Now().UTC()),
			})
		}
	}()

	run, err := s.queries.CreateCloudImportRun(ctx, repo.CreateCloudImportRunParams{
		RunID:         runID,
		RepositoryID:  input.RepositoryID,
		CredentialID:  binding.CredentialID,
		Provider:      credential.Provider,
		Status:        ImportRunStatusQueued,
		OwnerID:       binding.OwnerID,
		ResumeOfRunID: input.ResumeOfRunID,
	})
	if err != nil {
		s.finishActiveImport(runID)
		return uuid.Nil, err
	}
	if _, err := s.queries.UpdateRepositoryCloudBindingLastRun(ctx, repo.UpdateRepositoryCloudBindingLastRunParams{
		RepositoryID:    input.RepositoryID,
		CredentialID:    binding.CredentialID,
		LastImportRunID: uuid.NullUUID{UUID: run.RunID, Valid: true},
	}); err != nil {
		s.finishActiveImport(runID)
		return uuid.Nil, err
	}

	runCtx, cancel := context.WithCancel(context.Background())
	s.mu.Lock()
	entry.cancel = cancel
	s.mu.Unlock()

	go s.runImport(runCtx, run, credential, binding.OwnerID)
	releaseActivity = false
	return run.RunID, nil
}

func (s *cloudSyncService) finishActiveImport(runID uuid.UUID) {
	s.mu.Lock()
	entry, ok := s.activeImports[runID]
	if ok {
		delete(s.activeImports, runID)
		close(entry.done)
	}
	s.mu.Unlock()
	if ok && entry.cancel != nil {
		entry.cancel()
	}
}

func (s *cloudSyncService) GetRepositoryCloudStatus(ctx context.Context, repositoryID uuid.UUID, access CredentialAccess) (RepositoryCloudStatus, error) {
	bindings, err := s.queries.ListRepositoryCloudBindings(ctx, repositoryID)
	if err != nil {
		return RepositoryCloudStatus{}, err
	}
	status := RepositoryCloudStatus{Sources: make([]RepositoryCloudSource, 0, len(bindings))}
	for i := range bindings {
		binding := bindings[i]
		if !access.IsAdmin && binding.OwnerID != access.UserID {
			continue
		}
		credential, credentialErr := s.queries.GetCloudCredential(ctx, binding.CredentialID)
		if credentialErr != nil {
			return RepositoryCloudStatus{}, credentialErr
		}
		source := RepositoryCloudSource{Binding: toBinding(binding), Credential: toCredential(credential)}
		if binding.LastImportRunID.Valid {
			run, runErr := s.queries.GetCloudImportRun(ctx, binding.LastImportRunID.UUID)
			if runErr == nil {
				latest := toImportRun(run)
				source.LatestRun = &latest
			} else if !errors.Is(runErr, sql.ErrNoRows) {
				return RepositoryCloudStatus{}, runErr
			}
		}
		status.Sources = append(status.Sources, source)
	}
	if len(status.Sources) > 0 {
		first := &status.Sources[0]
		status.Binding = &first.Binding
		status.Credential = &first.Credential
		status.LatestRun = first.LatestRun
	}
	return status, nil
}

func (s *cloudSyncService) GetImportRun(ctx context.Context, runID uuid.UUID, access CredentialAccess) (ImportRun, error) {
	run, err := s.getImportRun(ctx, runID, access)
	if err != nil {
		return ImportRun{}, err
	}
	return toImportRun(run), nil
}

func (s *cloudSyncService) getImportRun(ctx context.Context, runID uuid.UUID, access CredentialAccess) (repo.CloudImportRun, error) {
	run, err := s.queries.GetCloudImportRun(ctx, runID)
	if err != nil {
		return repo.CloudImportRun{}, err
	}
	if !access.IsAdmin && run.OwnerID != access.UserID {
		return repo.CloudImportRun{}, ErrCredentialAccessDenied
	}
	return run, nil
}

func (s *cloudSyncService) CancelImportRun(ctx context.Context, runID uuid.UUID, access CredentialAccess) (ImportRun, error) {
	run, err := s.cancelImportRun(ctx, runID, access)
	return toImportRun(run), err
}

func (s *cloudSyncService) cancelImportRun(ctx context.Context, runID uuid.UUID, access CredentialAccess) (repo.CloudImportRun, error) {
	run, err := s.getImportRun(ctx, runID, access)
	if err != nil {
		return repo.CloudImportRun{}, err
	}
	if run.Status == "cancelled" {
		return run, nil
	}
	if run.Status != ImportRunStatusQueued && run.Status != ImportRunStatusRunning && run.Status != "cancelling" {
		return repo.CloudImportRun{}, fmt.Errorf("cloud import run is not cancellable")
	}
	if run.Status != "cancelling" {
		run, err = s.queries.BeginCloudImportCancellation(ctx, runID)
		if err != nil {
			if !errors.Is(err, sql.ErrNoRows) {
				return repo.CloudImportRun{}, err
			}
			run, err = s.getImportRun(ctx, runID, access)
			if err != nil {
				return repo.CloudImportRun{}, err
			}
			if run.Status == "cancelled" {
				return run, nil
			}
			if run.Status != "cancelling" {
				return repo.CloudImportRun{}, fmt.Errorf("cloud import run is not cancellable")
			}
		}
	}
	s.mu.Lock()
	active := s.activeImports[runID]
	s.mu.Unlock()
	if active != nil && active.cancel != nil {
		active.cancel()
	}
	if active != nil {
		select {
		case <-active.done:
		case <-ctx.Done():
			return run, fmt.Errorf("cloud import cancellation is still draining: %w", ctx.Err())
		}
	}
	cancelled, err := s.queries.FinalizeCloudImportCancellation(ctx, runID)
	if errors.Is(err, sql.ErrNoRows) {
		current, readErr := s.getImportRun(ctx, runID, access)
		if readErr == nil && current.Status == "cancelled" {
			return current, nil
		}
	}
	return cancelled, err
}

func (s *cloudSyncService) ResumeImportRun(ctx context.Context, runID uuid.UUID, access CredentialAccess) (uuid.UUID, error) {
	previous, err := s.getImportRun(ctx, runID, access)
	if err != nil {
		return uuid.Nil, err
	}
	switch previous.Status {
	case ImportRunStatusInterrupted, ImportRunStatusFailed, "cancelled":
	default:
		return uuid.Nil, fmt.Errorf("cloud import run is not resumable")
	}
	// A durable terminal receipt can be visible just before the previous worker
	// releases its RepositoryFS/activity lease. Never race the resumed run across
	// that cleanup boundary.
	s.mu.Lock()
	active := s.activeImports[runID]
	s.mu.Unlock()
	if active != nil {
		select {
		case <-active.done:
		case <-ctx.Done():
			return uuid.Nil, fmt.Errorf("previous cloud import is still draining: %w", ctx.Err())
		}
	}
	resumeOf := previous.RunID.String()
	return s.StartRepositoryImport(ctx, StartRepositoryImportInput{
		RepositoryID:  previous.RepositoryID,
		CredentialID:  previous.CredentialID,
		ResumeOfRunID: &resumeOf,
		Access:        access,
	})
}

func (s *cloudSyncService) runImport(ctx context.Context, run repo.CloudImportRun, credential repo.CloudCredential, ownerID int32) {
	runID := run.RunID
	repositoryID := run.RepositoryID
	credentialID := run.CredentialID
	defer s.finishActiveImport(runID)

	// Bookkeeping lands even after the import was cancelled: each write
	// waits for SQLite's writer on a cleanup context of its own.
	bookkeeping := func() (context.Context, context.CancelFunc) { return catalogtx.CleanupContext(ctx) }
	defer func() {
		cleanup, cancel := bookkeeping()
		defer cancel()
		if _, err := s.queries.FinishRepositoryActivity(cleanup, repo.FinishRepositoryActivityParams{
			RepoID: repositoryID, Activity: storagestate.RepositoryActivityImporting,
			UpdatedAt: dbtypes.NewTimestamp(time.Now().UTC()),
		}); err != nil {
			s.logger.Error("failed to clear repository importing activity", zap.String("repository_id", repositoryID.String()), zap.Error(err))
		}
	}()
	started, cancelStarted := bookkeeping()
	_, err := s.queries.MarkCloudImportRunStarted(started, runID)
	cancelStarted()
	if err != nil {
		s.logger.Error("failed to mark cloud import started", zap.String("run_id", runID.String()), zap.Error(err))
		return
	}

	finish := func(status string, err error) {
		var errorText *string
		if err != nil {
			text := err.Error()
			errorText = &text
		}
		cleanup, cancel := bookkeeping()
		defer cancel()
		if _, finishErr := s.queries.FinishCloudImportRun(cleanup, repo.FinishCloudImportRunParams{
			RunID:  runID,
			Status: status,
			Error:  errorText,
		}); finishErr != nil && !errors.Is(finishErr, sql.ErrNoRows) {
			s.logger.Error("failed to finish cloud import run", zap.String("run_id", runID.String()), zap.Error(finishErr))
		}
	}

	credentialProvider, err := s.registry.Get(ProviderKind(credential.Provider))
	if err != nil {
		finish(ImportRunStatusFailed, err)
		return
	}
	provider, err := credentialProvider.NewImporter(ctx, credential)
	if err != nil {
		finish(ImportRunStatusFailed, err)
		return
	}
	if authenticator, ok := provider.(interface{ ForceAuth(context.Context) error }); ok {
		if err := authenticator.ForceAuth(ctx); err != nil {
			cleanup, cancel := bookkeeping()
			_, _ = s.queries.UpdateCloudCredentialStatus(cleanup, repo.UpdateCloudCredentialStatusParams{
				CredentialID: credentialID,
				Status:       CredentialStatusError,
			})
			cancel()
			finish(ImportRunStatusFailed, fmt.Errorf("cloud credential session is not valid; reconnect the credential"))
			return
		}
	}

	var pmu sync.Mutex
	var acc ImportProgressDelta
	progress := func(delta ImportProgressDelta) {
		pmu.Lock()
		acc.TotalSeen += delta.TotalSeen
		acc.Downloaded += delta.Downloaded
		acc.Imported += delta.Imported
		acc.Skipped += delta.Skipped
		acc.Failed += delta.Failed
		pmu.Unlock()
	}
	flush := func() {
		pmu.Lock()
		d := acc
		acc = ImportProgressDelta{}
		pmu.Unlock()
		if d == (ImportProgressDelta{}) {
			return
		}
		cleanup, cancel := bookkeeping()
		defer cancel()
		if _, err := s.queries.IncrementCloudImportRunCounts(cleanup, repo.IncrementCloudImportRunCountsParams{
			RunID:           runID,
			TotalSeen:       d.TotalSeen,
			DownloadedCount: d.Downloaded,
			ImportedCount:   d.Imported,
			SkippedCount:    d.Skipped,
			FailedCount:     d.Failed,
		}); err != nil {
			s.logger.Warn("failed to update cloud import progress", zap.String("run_id", runID.String()), zap.Error(err))
		}
	}

	flusherDone := make(chan struct{})
	go func() {
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-flusherDone:
				return
			case <-ticker.C:
				flush()
			}
		}
	}()

	repository, err := storage.ReadRepository(ctx, s.queries, repositoryID)
	if err != nil {
		finish(ImportRunStatusFailed, fmt.Errorf("get repository: %w", err))
		return
	}
	binding, err := s.queries.GetRepositoryCloudBindingByCredential(ctx, repo.GetRepositoryCloudBindingByCredentialParams{
		RepositoryID: repositoryID,
		CredentialID: credentialID,
	})
	if err != nil {
		finish(ImportRunStatusFailed, fmt.Errorf("get cloud source binding: %w", err))
		return
	}
	stateStore := NewSQLiteSyncStateStore(s.queries, credentialID)
	source := NewCloudImportSource(CloudImportSourceConfig{
		Provider:      provider,
		State:         stateStore,
		Repository:    repository,
		Staging:       s.staging,
		OwnerID:       &ownerID,
		OnProgress:    progress,
		RemoteScope:   unmarshalRemoteScope(binding.RemoteScope),
		CapacityGuard: s.capacityGuard,
	})
	consumer := NewCloudSyncConsumer(source, s.materializer, stateStore, progress, s.logger)

	s.logger.Info("cloud import started",
		zap.String("run_id", runID.String()),
		zap.String("repository_id", repositoryID.String()),
		zap.String("credential_id", credentialID.String()),
		zap.String("provider", credential.Provider),
	)

	runErr := consumer.Run(ctx)
	close(flusherDone)
	flush()

	switch {
	case ctx.Err() != nil:
		finish(ImportRunStatusInterrupted, nil)
	case runErr != nil:
		finish(ImportRunStatusFailed, runErr)
	default:
		finish(ImportRunStatusCompleted, nil)
	}
}

func marshalRemoteScope(scope map[string]string) (dbtypes.JSON, error) {
	if scope == nil {
		scope = map[string]string{}
	}
	encoded, err := json.Marshal(scope)
	if err != nil {
		return nil, fmt.Errorf("encode cloud remote scope: %w", err)
	}
	return dbtypes.JSON(encoded), nil
}

func unmarshalRemoteScope(encoded dbtypes.JSON) map[string]string {
	if len(encoded) == 0 {
		return nil
	}
	var scope map[string]string
	if err := json.Unmarshal(encoded, &scope); err != nil {
		return nil
	}
	return scope
}

func (s *cloudSyncService) upsertCredentialForAuth(
	ctx context.Context,
	credentialID uuid.UUID,
	provider ProviderKind,
	displayName string,
	identity CredentialIdentity,
	authResult CredentialAuthResult,
	access CredentialAccess,
) (repo.CloudCredential, error) {
	existing, err := s.queries.GetCloudCredentialByIdentity(ctx, repo.GetCloudCredentialByIdentityParams{
		Provider:     string(provider),
		IdentityHash: identity.IdentityHash,
	})
	if err == nil {
		if err := authorizeCredential(existing, access); err != nil {
			return repo.CloudCredential{}, err
		}
		return s.updateCredentialAuthState(ctx, existing, authResult)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return repo.CloudCredential{}, err
	}

	publicConfig, err := marshalPublicConfig(authResult.PublicConfig)
	if err != nil {
		return repo.CloudCredential{}, err
	}
	artifactDir := nullableString(authResult.ArtifactDir)
	return s.queries.CreateCloudCredential(ctx, repo.CreateCloudCredentialParams{
		CredentialID:     credentialID,
		Provider:         string(provider),
		DisplayName:      displayName,
		IdentityHash:     identity.IdentityHash,
		MaskedIdentity:   identity.MaskedIdentity,
		Status:           authResult.Status,
		PublicConfig:     publicConfig,
		SecretCiphertext: authResult.SecretCiphertext,
		ArtifactDir:      artifactDir,
		OwnerID:          access.UserID,
	})
}

func (s *cloudSyncService) getAuthorizedCredential(ctx context.Context, credentialID uuid.UUID, access CredentialAccess) (repo.CloudCredential, error) {
	credential, err := s.queries.GetCloudCredential(ctx, credentialID)
	if err != nil {
		return repo.CloudCredential{}, err
	}
	if err := authorizeCredential(credential, access); err != nil {
		return repo.CloudCredential{}, err
	}
	return credential, nil
}

func authorizeCredential(credential repo.CloudCredential, access CredentialAccess) error {
	if access.IsAdmin || credential.OwnerID == access.UserID {
		return nil
	}
	return ErrCredentialAccessDenied
}

func (s *cloudSyncService) updateCredentialAuthState(ctx context.Context, credential repo.CloudCredential, authResult CredentialAuthResult) (repo.CloudCredential, error) {
	publicConfig := authResult.PublicConfig
	if publicConfig == nil {
		publicConfig = unmarshalPublicConfig(credential.PublicConfig)
	}
	publicConfigBytes, err := marshalPublicConfig(publicConfig)
	if err != nil {
		return repo.CloudCredential{}, err
	}
	secretCiphertext := authResult.SecretCiphertext
	if secretCiphertext == nil {
		secretCiphertext = credential.SecretCiphertext
	}
	artifactDir := authResult.ArtifactDir
	if strings.TrimSpace(artifactDir) == "" {
		artifactDir = stringPtrValue(credential.ArtifactDir)
	}
	return s.queries.UpdateCloudCredentialAuthState(ctx, repo.UpdateCloudCredentialAuthStateParams{
		CredentialID:     credential.CredentialID,
		Status:           authResult.Status,
		PublicConfig:     publicConfigBytes,
		SecretCiphertext: secretCiphertext,
		ArtifactDir:      nullableString(artifactDir),
	})
}

func nullableString(value string) *string {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	return &value
}
