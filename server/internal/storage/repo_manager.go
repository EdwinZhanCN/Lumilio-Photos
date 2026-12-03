package storage

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"server/internal/catalog/catalogtx"
	"server/internal/catalog/dbtypes"
	"server/internal/catalog/repo"
	"server/internal/foundation/logging"
	"server/internal/lifecycle"
	"server/internal/storage/access"
	"server/internal/storage/hostfs"
	"server/internal/storage/layout"
	"server/internal/storage/marker"
	"server/internal/storage/pathsemantics"
	"server/internal/storage/repocfg"
	"server/internal/storage/storagestate"

	"github.com/google/uuid"
	"go.uber.org/zap"
)

// ValidationResult represents the result of repository validation
type ValidationResult struct {
	Valid    bool     `json:"valid"`
	Errors   []string `json:"errors,omitempty"`
	Warnings []string `json:"warnings,omitempty"`
}

var ErrPrimaryRepositoryNotRemovable = errors.New("primary repository cannot be removed")

type RepositoryRemovalImpact struct {
	RepositoryID      string
	RepositoryName    string
	AssetCount        int64
	CatalogMediaBytes int64
	AlbumCount        int64
	ActiveTaskCount   int64
	CloudImportCount  int64
	PrivateStateBytes int64
	PrivateStateFound bool
}

type StorageLocationRemovalImpact struct {
	StorageLocationID    string
	StorageLocationName  string
	Kind                 storagestate.StorageLocationKind
	RepositoryCount      int64
	ActiveOperationCount int64
	CanRemove            bool
	BlockingReason       string
	FilesPreserved       bool
}

type RepositoryCandidate struct {
	DirectoryName  string
	Classification string
	RepositoryID   string
	Name           string
	Writable       bool
	MountPoint     bool
	CanCreate      bool
	CanOpen        bool
	Actions        []string
	CapacityKnown  bool
	TotalBytes     uint64
	AvailableBytes uint64
	Filesystem     string
}

// RepositoryManager is the consumer-facing contract for the repository
// lifecycle. Implementations keep the database record and the on-disk
// repository (its directory structure and .lumiliorepo config) in sync: a
// successful mutating call has applied to both, and a failed one rolls back the
// filesystem side. Calls are not safe for concurrent use on the same repository;
// the caller serializes mutations.
type RepositoryManager interface {
	// OpenRepository is the durable user-facing attach workflow. It preserves
	// the repository-private state of a previous registration by class under a
	// recovery receipt before inserting the catalog row and scheduling an
	// authoritative initial scan.
	OpenRepository(ctx context.Context, path string, defaultOwnerID *int32, role storagestate.RepoRole, request LifecycleRequest) (*repo.Repository, error)
	ListDefaultRepositoryCandidates(ctx context.Context) ([]RepositoryCandidate, error)
	OpenDefaultRepositoryCandidate(ctx context.Context, directoryName string, defaultOwnerID *int32, request LifecycleRequest) (*repo.Repository, error)
	ResolveDefaultRepositoryCandidate(ctx context.Context, directoryName, resolution string, defaultOwnerID *int32, request LifecycleRequest) (*repo.Repository, error)

	// Storage Locations are host-authorized repository containers. The default
	// location comes from immutable config; external locations come only from a
	// native Desktop grant, never an arbitrary shared-API path.
	EnsureDefaultStorageLocation(ctx context.Context, path string, request ...LifecycleRequest) (*repo.StorageLocation, error)
	AddStorageLocation(ctx context.Context, path, name string, request ...LifecycleRequest) (*repo.StorageLocation, error)
	// ReconnectStorageLocation re-points an external Storage Location and its
	// child Repositories at the tree carrying its identity; it never moves data.
	ReconnectStorageLocation(ctx context.Context, id, path string, request ...LifecycleRequest) (*repo.StorageLocation, error)
	// StorageLocationActionPolicyFor derives the kind-aware Location policy
	// (reconnect, detach) the storage view and the commands share.
	StorageLocationActionPolicyFor(ctx context.Context, storageLocation repo.StorageLocation) (StorageLocationActionPolicy, error)
	ListStorageLocations(ctx context.Context) ([]repo.StorageLocation, error)
	GetStorageLocation(ctx context.Context, id string) (*repo.StorageLocation, error)
	PreviewStorageLocationRemoval(ctx context.Context, id string) (StorageLocationRemovalImpact, error)
	DeleteStorageLocation(ctx context.Context, id string, request ...LifecycleRequest) error
	ReconcileStorageLocations(ctx context.Context) error

	// ReconnectRepository re-points a positively unavailable registration at
	// the tree carrying its identity. Assets and Locations are untouched
	// because repository node paths are relative graph projections; data is
	// never moved.
	ReconnectRepository(ctx context.Context, id string, newPath string, request ...LifecycleRequest) (*repo.Repository, error)

	// RegisterRepositoryCopy registers a duplicated repository directory as an
	// independent repository by minting a fresh UUID into its .lumiliorepo.
	RegisterRepositoryCopy(ctx context.Context, path string, defaultOwnerID *int32, role storagestate.RepoRole, request ...LifecycleRequest) (*repo.Repository, error)

	// ReconcileAll re-checks every repository's recorded path against the
	// .lumiliorepo actually on disk, updating reachability status and refreshing
	// the cached config from disk.
	ReconcileAll(ctx context.Context) error

	// StorageRuntimeStatus derives current availability independently of the
	// durable first-run bootstrap phase. Only the default Storage Location and
	// primary repository can put the whole instance into degraded recovery.
	StorageRuntimeStatus(ctx context.Context) (StorageRuntimeStatus, error)
	RecoverLifecycleOperations(ctx context.Context) error
	RecordLifecycleAudit(ctx context.Context, input LifecycleAuditInput) (LifecycleAuditEvent, error)
	ListLifecycleAudit(ctx context.Context, filter LifecycleAuditFilter) ([]LifecycleAuditEvent, error)
	CheckRepositoryWriteCapacity(ctx context.Context, repositoryID string, expectedBytes uint64) (CapacityDecision, error)
	ReconcileRepositoryCapacity(ctx context.Context) error
	ScheduleInitialRepositoryScan(ctx context.Context, repositoryID string) error
	RetryPendingInitialRepositoryScans(ctx context.Context) error
	CreateHostAction(ctx context.Context, input CreateHostActionInput) (HostAction, error)
	GetHostAction(ctx context.Context, id string) (HostAction, error)
	ListPendingHostActions(ctx context.Context) ([]HostAction, error)
	SetHostActionExpectedVersion(ctx context.Context, actionID, nonce string, version uint64) (HostAction, error)
	ListHostActionsForActor(ctx context.Context, actorUserID int32) ([]HostAction, error)
	RecoverHostActions(ctx context.Context) error
	AcquireRuntimeStorageOwnership(ctx context.Context) (func(), error)
	ExecuteHostAction(ctx context.Context, actionID, nonce, hostInstanceID, selectedPath string, acknowledgedRisks []string) (HostAction, error)
	ResolveHostAction(ctx context.Context, actionID, resolution string, acknowledgedRisks []string) (HostAction, error)
	CancelHostAction(ctx context.Context, actionID string) (HostAction, error)

	// GetRepository returns the repository with the given UUID, or an error if
	// the id is malformed or no such repository exists.
	GetRepository(id string) (*repo.Repository, error)

	// GetRepositoryByPath returns the repository registered at the given path
	// (matched after cleaning to an absolute path), or an error if none is.
	GetRepositoryByPath(path string) (*repo.Repository, error)

	// ListRepositories returns all registered repositories.
	ListRepositories() ([]*repo.Repository, error)

	// HostOwnerID returns the initial administrator that represents ownership
	// of this host. The primary repository pins the identity after bootstrap;
	// before then, the first account is used. Nil means setup has no user yet.
	HostOwnerID(ctx context.Context) (*int32, error)

	// RenameRepository changes only the raw display name, re-reading the
	// catalog row and the complete marker under the lifecycle mutex; the
	// result carries the journal receipt a retry with the same request ID
	// receives again.
	RenameRepository(ctx context.Context, id, name string, request ...LifecycleRequest) (*RepositoryRenameResult, error)
	BeginRepositoryWork(ctx context.Context, id string, activity storagestate.RepositoryActivity) (*repo.Repository, func() error, error)
	ReadRepositorySidecar(ctx context.Context, repositoryID, assetID string) ([]byte, error)
	WriteRepositorySidecar(ctx context.Context, repositoryID, assetID string, data []byte) error

	// Removal deletes repository-scoped catalog state while preserving every
	// on-disk file and marker. Preview supplies the required confirmation facts.
	PreviewRepositoryRemoval(ctx context.Context, id string) (RepositoryRemovalImpact, error)
	RemoveRepository(ctx context.Context, id string, request ...LifecycleRequest) (LifecycleReceipt, error)
	// RepositoryActionPolicyFor is the role-aware action policy for one
	// registered Repository on current catalog facts.
	RepositoryActionPolicyFor(ctx context.Context, repository repo.Repository) (RepositoryActionPolicy, error)

	// GetRepositoryPath returns the absolute on-disk path of a repository.
	// face/people depend on this via their own narrow interfaces.
	GetRepositoryPath(repoID string) (string, error)

	// GetRepositoryDefaults / UpdateRepositoryDefaults are the storage-owned,
	// runtime-mutable defaults applied to newly created repositories.
	GetRepositoryDefaults(ctx context.Context) (RepoDefaults, error)
	UpdateRepositoryDefaults(ctx context.Context, defaults RepoDefaults) (RepoDefaults, error)

	// Provisioning: CreateRepository enforces the primary-first / single-primary
	// policy and path resolution; EnsurePrimaryRepository is its idempotent
	// bootstrap helper for the mandatory primary repository.
	CreateRepository(ctx context.Context, spec CreateRepositorySpec) (*CreateRepositoryResult, error)
	EnsurePrimaryRepository(ctx context.Context, root string, ownerID *int32) (*repo.Repository, error)

	// AssessCreateTarget reviews a create target read-only and mints the
	// consent token a later CreateRepository acknowledgement is bound to.
	AssessCreateTarget(ctx context.Context, request AssessCreateTargetRequest) (*CreateTargetAssessment, error)
	// AssessSetupPrimaryTarget reviews <default>/primary for first-run setup:
	// creatable, adoptable, or a state that only a fresh destination resolves.
	AssessSetupPrimaryTarget(ctx context.Context) (*SetupPrimaryAssessment, error)
	// AdoptPrimaryRepository registers the compatible Repository already at
	// <default>/primary as the Primary Repository, bound to that review.
	AdoptPrimaryRepository(ctx context.Context, spec AdoptPrimarySpec) (*AdoptPrimaryResult, error)
	// AssessDefaultStorageLocation compares storage.path with the registered
	// default and the markers on disk, read-only.
	AssessDefaultStorageLocation(ctx context.Context, configuredPath string) (DefaultStorageAssessment, error)
}

// DefaultRepositoryManager implements the RepositoryManager interface
type DefaultRepositoryManager struct {
	lockProvider  RepositoryLockProvider
	writer        *catalogtx.Writer
	reader        *catalogtx.Reader
	queries       *repo.Queries
	readerQueries *repo.Queries
	dirManager    DirectoryManager
	files         *RepositoryFSFactory
	logger        *zap.Logger
	observer      StorageObserver
	consentOnce   sync.Once
	consentKey    []byte
	auditProvider logging.RepositoryAuditProvider
	initialScan   func(context.Context, string) error
	markerFiles   marker.AtomicFS
	ownershipMu   sync.Mutex
	ownershipOn   bool
	ownership     map[string]runtimeOwnership
	// volumeQualifier measures the name comparison rule of a repository tree
	// at registration and reconnect; nil means pathsemantics.Qualify over the
	// root and its private directory. Tests inject foreign-volume rules on an
	// ordinary temporary directory through SetVolumeQualifier.
	volumeQualifier func(root string) (pathsemantics.Semantics, error)
}

// SetVolumeQualifier replaces the behavioral volume probe. Like the other
// backends it is installed before serving.
func (rm *DefaultRepositoryManager) SetVolumeQualifier(qualify func(root string) (pathsemantics.Semantics, error)) {
	rm.volumeQualifier = qualify
}

// qualifyRepositoryVolume measures the rule the repository's entries will be
// keyed under: the root and, once it exists, the private directory must
// agree (a per-directory case-folding flag makes a tree unkeyable). A rule
// that cannot be measured refuses the registration or reconnect; nothing is
// ever assumed from the host's default filesystem.
func (rm *DefaultRepositoryManager) qualifyRepositoryVolume(root string) (pathsemantics.Semantics, error) {
	if rm.volumeQualifier != nil {
		return rm.volumeQualifier(root)
	}
	dirs := []string{root}
	private := filepath.Join(root, layout.PrivateRoot)
	if info, err := os.Stat(private); err == nil && info.IsDir() {
		dirs = append(dirs, private)
	}
	return pathsemantics.Qualify(dirs...)
}

// SetMarkerFiles installs the filesystem the manager's guarded marker writes
// go through. Like the other backends it is installed before serving; tests
// inject write and replace failures through it.
func (rm *DefaultRepositoryManager) SetMarkerFiles(files marker.AtomicFS) { rm.markerFiles = files }

func (rm *DefaultRepositoryManager) markers() marker.AtomicFS {
	if rm.markerFiles != nil {
		return rm.markerFiles
	}
	return marker.OSAtomicFS{}
}

// SetInitialScanEnqueuer connects the storage lifecycle to the queue only
// after the queue has been constructed. Storage tests and maintenance tools
// can leave it nil; the running application always installs it before serving.
func (rm *DefaultRepositoryManager) SetInitialScanEnqueuer(enqueue func(context.Context, string) error) {
	rm.initialScan = enqueue
}

func (rm *DefaultRepositoryManager) ScheduleInitialRepositoryScan(ctx context.Context, repositoryID string) error {
	if rm.initialScan == nil {
		return nil
	}
	return rm.initialScan(ctx, repositoryID)
}

// NewRepositoryManager creates a new repository manager instance. Mutations
// run through writer and queries; status reads use the query-only reader and
// readerQueries, which falls back to queries when nil.
func NewRepositoryManager(
	writer *catalogtx.Writer,
	reader *catalogtx.Reader,
	queries *repo.Queries,
	readerQueries *repo.Queries,
	logger *zap.Logger,
	auditProvider logging.RepositoryAuditProvider,
	files *RepositoryFSFactory,
) (*DefaultRepositoryManager, error) {
	if logger == nil {
		logger = zap.NewNop()
	}
	if files == nil {
		files = NewRepositoryFSFactory(nil, queries)
	}

	if readerQueries == nil {
		readerQueries = queries
	}
	rm := &DefaultRepositoryManager{
		writer:        writer,
		reader:        reader,
		queries:       queries,
		readerQueries: readerQueries,
		dirManager:    NewDirectoryManager(),
		files:         files,
		logger:        logger.With(zap.String("component", "repository")),
		auditProvider: auditProvider,
	}
	return rm, nil
}

// Ensure the concrete type satisfies the consumer interface.
var _ RepositoryManager = (*DefaultRepositoryManager)(nil)

// HostOwnerID resolves the one host-level fallback owner used by every
// repository. Repository defaults are ingestion policy, not per-repository
// authorization; explicit upload and cloud owners still take precedence.
func (rm *DefaultRepositoryManager) HostOwnerID(ctx context.Context) (*int32, error) {
	ownerID, err := rm.queries.GetHostOwnerID(ctx)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("resolve host owner: %w", err)
	}
	return &ownerID, nil
}

// addRepository registers an existing repository with the catalog. Its
// callers (open, register-copy, adopt-primary) hold the Storage Location's
// lifecycle mutex shared and the Repository's lifecycle mutex already: the
// mutexes are not reentrant, so it never takes them itself.
func (rm *DefaultRepositoryManager) addRepository(ctx context.Context, path string, defaultOwnerID *int32, role storagestate.RepoRole, storageLocationID ...uuid.UUID) (*repo.Repository, error) {
	// Clean and validate path
	cleanPath, err := CanonicalizeRepositoryPath(path)
	if err != nil {
		rm.logger.Warn("repository add failed: invalid path", zap.String("operation", "repository.add"), zap.String("path", path), zap.Error(err))
		return nil, fmt.Errorf("invalid path: %w", err)
	}
	if err := rm.claimRuntimeStoragePath(ctx, "repository", cleanPath); err != nil {
		return nil, err
	}

	// Validate that this is a valid repository
	result, err := rm.validateRepository(cleanPath)
	if err != nil {
		rm.repoAudit(cleanPath).Error("repository.add", err, zap.String("repository_path", cleanPath))
		return nil, fmt.Errorf("failed to validate repository: %w", err)
	}
	if !result.Valid {
		validationErr := fmt.Errorf("invalid repository")
		rm.repoAudit(cleanPath).Error("repository.add", validationErr, zap.Strings("errors", result.Errors))
		return nil, fmt.Errorf("invalid repository at %s: %v", cleanPath, result.Errors)
	}

	// Check if repository is already registered
	_, err = rm.GetRepositoryByPath(cleanPath)
	if err == nil {
		return nil, fmt.Errorf("repository at %s is already registered", cleanPath)
	}

	// Load configuration
	config, err := repocfg.LoadConfigFromFile(cleanPath)
	if err != nil {
		return nil, fmt.Errorf("failed to load repository configuration: %w", err)
	}

	// The ID on disk is already registered somewhere else. Only the user can say
	// whether this is the same library that moved or an independent copy, so
	// surface both paths and let the caller offer the choice.
	if registered, err := rm.GetRepository(config.ID); err == nil {
		return nil, &RepositoryConflictError{
			RepositoryID:   config.ID,
			RegisteredPath: registered.Path,
			RequestedPath:  cleanPath,
			Actions:        repositoryConflictActions(registered.Path, config.ID),
		}
	}

	repoUUID, err := uuid.Parse(config.ID)
	if err != nil {
		return nil, fmt.Errorf("invalid repository ID: %w", err)
	}
	associatedStorageLocationID, err := rm.resolveRepositoryAssociation(ctx, cleanPath, storageLocationID)
	if err != nil {
		return nil, err
	}
	associatedStorageLocation, err := rm.queries.GetStorageLocation(ctx, associatedStorageLocationID)
	if err != nil {
		return nil, fmt.Errorf("load repository Storage Location: %w", err)
	}
	if err := rm.claimRuntimeStoragePath(ctx, "storage_location", associatedStorageLocation.Path); err != nil {
		return nil, err
	}
	rule, err := rm.qualifyRepositoryVolume(cleanPath)
	if err != nil {
		rm.repoAudit(cleanPath).Error("repository.add", err, zap.String("repository_id", config.ID))
		return nil, fmt.Errorf("qualify repository volume: %w", err)
	}
	now := time.Now()
	dbRepo, err := rm.queries.CreateRepository(ctx, repo.CreateRepositoryParams{
		RepoID:            repoUUID,
		Name:              config.Name,
		Path:              cleanPath,
		Config:            *config,
		Role:              normalizeRepoRole(role),
		Reachability:      storagestate.RepositoryReachabilityActive,
		Activity:          storagestate.RepositoryActivityIdle,
		DefaultOwnerID:    defaultOwnerID,
		CreatedAt:         dbtypes.NewTimestamp(config.CreatedAt),
		UpdatedAt:         dbtypes.NewTimestamp(now),
		StorageLocationID: associatedStorageLocationID,
		PathCase:          rule.Case,
		PathNormalization: rule.Normalization,
	})
	if err != nil {
		rm.repoAudit(cleanPath).Error("repository.add", err, zap.String("repository_id", config.ID))
		return nil, fmt.Errorf("failed to create database record: %w", err)
	}

	rm.repoAudit(cleanPath).Operation("repository.add",
		zap.String("repository_id", config.ID),
		zap.String("repository_name", config.Name),
	)
	rm.logger.Info("repository registered",
		zap.String("operation", "repository.add"),
		zap.String("repository_id", config.ID),
		zap.String("repository_path", cleanPath),
	)

	return &dbRepo, nil
}

// validateRepository validates a repository at the given path
func (rm *DefaultRepositoryManager) validateRepository(path string) (*ValidationResult, error) {
	result := &ValidationResult{
		Valid:    true,
		Errors:   []string{},
		Warnings: []string{},
	}

	cleanPath, err := CanonicalizeRepositoryPath(path)
	if err != nil {
		result.Valid = false
		result.Errors = append(result.Errors, fmt.Sprintf("Invalid path: %v", err))
		rm.logger.Warn("repository validation failed: invalid path", zap.String("operation", "repository.validate"), zap.String("path", path), zap.Error(err))
		return result, nil
	}

	// Check if directory exists
	observer := rm.observer
	if observer == nil {
		observer = OSStorageObserver{}
	}
	info, err := observer.Stat(cleanPath)
	if os.IsNotExist(err) {
		result.Valid = false
		result.Errors = append(result.Errors, "Repository directory does not exist")
		return result, nil
	}

	if err != nil || info == nil {
		result.Valid = false
		reading := ReadAccess(info, err)
		result.Errors = append(result.Errors, fmt.Sprintf("Repository directory observation %s: %v", reading.State, reading.Err))
		return result, nil
	}
	if !info.IsDir() {
		result.Valid = false
		result.Errors = append(result.Errors, "Path is not a directory")
		return result, nil
	}

	// Check for .lumiliorepo file
	configPath := filepath.Join(cleanPath, ".lumiliorepo")
	if _, err := os.Stat(configPath); os.IsNotExist(err) {
		result.Valid = false
		result.Errors = append(result.Errors, "Missing .lumiliorepo configuration file")
		return result, nil
	}

	// Validate configuration file
	config, err := repocfg.LoadConfigFromFile(cleanPath)
	if err != nil {
		result.Valid = false
		result.Errors = append(result.Errors, fmt.Sprintf("Invalid configuration: %v", err))
		return result, nil
	}

	// Use directory manager for structure validation
	structureValidation, err := rm.dirManager.ValidateStructure(cleanPath)
	if err != nil {
		result.Valid = false
		result.Errors = append(result.Errors, fmt.Sprintf("Directory structure validation failed: %v", err))
	} else {
		if !structureValidation.Valid {
			result.Valid = false
		}
		result.Errors = append(result.Errors, structureValidation.InvalidPaths...)
		result.Warnings = append(result.Warnings, structureValidation.Warnings...)
	}

	// Check for nested repositories
	isNested, parentRepo, err := rm.isNestedRepository(cleanPath)
	if err != nil {
		result.Warnings = append(result.Warnings, fmt.Sprintf("Could not check for nested repositories: %v", err))
	} else if isNested {
		result.Errors = append(result.Errors, fmt.Sprintf("Repository is nested inside another repository at: %s", parentRepo))
		result.Valid = false
	}

	// Validate configuration values
	if config.Version == "" {
		result.Errors = append(result.Errors, "Configuration missing version")
		result.Valid = false
	}

	if config.ID == "" {
		result.Errors = append(result.Errors, "Configuration missing repository ID")
		result.Valid = false
	} else {
		// Validate UUID format
		if _, err := uuid.Parse(config.ID); err != nil {
			result.Errors = append(result.Errors, "Repository ID is not a valid UUID")
			result.Valid = false
		}
	}

	if config.Name == "" {
		result.Errors = append(result.Errors, "Configuration missing repository name")
		result.Valid = false
	}

	// Check permissions
	if err := rm.checkDirectoryPermissions(cleanPath); err != nil {
		result.Warnings = append(result.Warnings, fmt.Sprintf("Permission issues: %v", err))
	}

	fields := []zap.Field{
		zap.String("repository_path", cleanPath),
		zap.Bool("valid", result.Valid),
		zap.Strings("warnings", result.Warnings),
	}
	if len(result.Errors) > 0 {
		rm.repoAudit(cleanPath).Error("repository.validate", fmt.Errorf("repository validation failed"), append(fields, zap.Strings("errors", result.Errors))...)
	} else {
		rm.repoAudit(cleanPath).Operation("repository.validate", fields...)
	}

	return result, nil
}

// isNestedRepository checks if a repository path is nested inside another repository
func (rm *DefaultRepositoryManager) isNestedRepository(path string) (bool, string, error) {
	cleanPath, err := CanonicalizeRepositoryPath(path)
	if err != nil {
		return false, "", err
	}

	// Start from parent directory and walk up
	currentPath := filepath.Dir(cleanPath)
	for currentPath != "/" && currentPath != "." && len(currentPath) > 1 {
		// Check if current directory has a .lumiliorepo file
		configPath := filepath.Join(currentPath, ".lumiliorepo")
		if _, err := os.Stat(configPath); err == nil {
			return true, currentPath, nil
		}

		// Move up one directory
		parentPath := filepath.Dir(currentPath)
		if parentPath == currentPath {
			break // Reached root
		}
		currentPath = parentPath
	}

	return false, "", nil
}

// checkDirectoryPermissions checks if we have proper read/write permissions
func (rm *DefaultRepositoryManager) checkDirectoryPermissions(path string) error {
	// Test read permission. The handle must be closed: on Windows an open handle
	// to a directory blocks its deletion, which surfaced as repositories and
	// test temp directories becoming undeletable ("The process cannot access the
	// file because it is being used by another process").
	dir, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("cannot read directory: %w", err)
	}
	if err := dir.Close(); err != nil {
		return fmt.Errorf("cannot close directory: %w", err)
	}

	return hostfs.RequireWritable(path)
}

func (rm *DefaultRepositoryManager) initializeRepository(
	ctx context.Context,
	path string,
	config repocfg.RepositoryConfig,
	defaultOwnerID *int32,
	role storagestate.RepoRole,
	operation *repo.LifecycleOperation,
	storageLocationID ...uuid.UUID,
) (*repo.Repository, error) {
	// Clean and validate path
	cleanPath, err := CanonicalizeRepositoryPath(path)
	if err != nil {
		rm.logger.Warn("repository init failed: invalid path", zap.String("operation", "repository.initialize"), zap.String("path", path), zap.Error(err))
		return nil, fmt.Errorf("invalid path: %w", err)
	}

	// Check if repository already exists
	if repocfg.IsStorageLocation(cleanPath) {
		return nil, fmt.Errorf("repository already exists at %s", cleanPath)
	}

	// Check for nested repositories
	isNested, parentRepo, err := rm.isNestedRepository(cleanPath)
	if err != nil {
		return nil, fmt.Errorf("failed to check for nested repositories: %w", err)
	}
	if isNested {
		return nil, fmt.Errorf("cannot create repository inside existing repository at %s", parentRepo)
	}

	// Validate configuration
	if err := config.Validate(); err != nil {
		return nil, fmt.Errorf("invalid configuration: %w", err)
	}
	repoUUID, err := uuid.Parse(config.ID)
	if err != nil {
		return nil, fmt.Errorf("invalid repository ID: %w", err)
	}
	associatedStorageLocationID, err := rm.resolveRepositoryAssociation(ctx, cleanPath, storageLocationID)
	if err != nil {
		return nil, err
	}
	associatedStorageLocation, err := rm.queries.GetStorageLocation(ctx, associatedStorageLocationID)
	if err != nil {
		return nil, fmt.Errorf("load repository Storage Location: %w", err)
	}
	if err := rm.claimRuntimeStoragePath(ctx, "storage_location", associatedStorageLocation.Path); err != nil {
		return nil, err
	}
	releaseLeases, err := rm.acquireLifecycleLeases(ctx, associatedStorageLocationID, repoUUID)
	if err != nil {
		return nil, err
	}
	defer releaseLeases()

	// A Server operator may bind-mount an empty host directory directly at this
	// path before creating the repository. Prove the exact target is empty and
	// writable, while remembering whether Lumilio owns the directory itself so
	// rollback never recursively removes a pre-existing mount.
	targetCreated, err := prepareRepositoryInitializationTarget(cleanPath)
	if err != nil {
		rm.repoAudit(cleanPath).Error("repository.initialize", err, zap.String("repository_name", config.Name))
		return nil, err
	}
	if err := rm.claimRuntimeStoragePath(ctx, "repository", cleanPath); err != nil {
		_ = cleanupRepositoryInitializationTarget(cleanPath, targetCreated)
		return nil, err
	}
	rollbackData := createRepositoryRollbackData{Path: cleanPath, TargetCreated: targetCreated}
	if operation != nil {
		if err := rm.updateLifecycleOperationPhase(ctx, operation.OperationID, lifecyclePhasePrepared, rollbackData); err != nil {
			_ = cleanupRepositoryInitializationTarget(cleanPath, targetCreated)
			return nil, fmt.Errorf("persist repository create preparation: %w", err)
		}
	}
	rollback := func(cause error) error {
		cleanupErr := cleanupRepositoryInitializationTarget(cleanPath, targetCreated)
		if operation != nil {
			_ = rm.failLifecycleOperation(ctx, operation.OperationID, cleanupErr == nil, cause, rollbackData)
		}
		if cleanupErr == nil {
			return cause
		}
		return errors.Join(cause, fmt.Errorf("rollback repository initialization: %w", cleanupErr))
	}

	// Create directory structure using directory manager
	if err := rm.dirManager.CreateStructure(cleanPath); err != nil {
		rm.repoAudit(cleanPath).Error("repository.initialize", err, zap.String("repository_name", config.Name))
		return nil, rollback(fmt.Errorf("failed to create repository structure: %w", err))
	}

	// Save configuration file
	if err := config.SaveConfigToFile(cleanPath); err != nil {
		rm.repoAudit(cleanPath).Error("repository.initialize", err, zap.String("repository_name", config.Name))
		return nil, rollback(fmt.Errorf("failed to save configuration: %w", err))
	}
	if operation != nil {
		if err := rm.updateLifecycleOperationPhase(ctx, operation.OperationID, lifecyclePhaseFilesystemApplied, rollbackData); err != nil {
			return nil, rollback(fmt.Errorf("persist repository filesystem phase: %w", err))
		}
	}

	// The tree now has its private directory; the volume rule is measured
	// on the tree itself before the row that will key under it exists.
	rule, err := rm.qualifyRepositoryVolume(cleanPath)
	if err != nil {
		rm.repoAudit(cleanPath).Error("repository.initialize", err, zap.String("repository_id", config.ID), zap.String("repository_name", config.Name))
		return nil, rollback(fmt.Errorf("qualify repository volume: %w", err))
	}
	now := time.Now()
	dbRepo, err := rm.queries.CreateRepository(ctx, repo.CreateRepositoryParams{
		RepoID:            repoUUID,
		Name:              config.Name,
		Path:              cleanPath,
		Config:            config,
		Role:              normalizeRepoRole(role),
		Reachability:      storagestate.RepositoryReachabilityActive,
		Activity:          storagestate.RepositoryActivityIdle,
		DefaultOwnerID:    defaultOwnerID,
		CreatedAt:         dbtypes.NewTimestamp(config.CreatedAt),
		UpdatedAt:         dbtypes.NewTimestamp(now),
		StorageLocationID: associatedStorageLocationID,
		PathCase:          rule.Case,
		PathNormalization: rule.Normalization,
	})
	if err != nil {
		rm.repoAudit(cleanPath).Error("repository.initialize", err, zap.String("repository_id", config.ID), zap.String("repository_name", config.Name))
		return nil, rollback(fmt.Errorf("failed to create database record: %w", err))
	}
	if operation != nil {
		if err := rm.updateLifecycleOperationPhase(ctx, operation.OperationID, lifecyclePhaseCatalogCommitted, rollbackData); err != nil {
			return nil, fmt.Errorf("repository created but journal commit phase failed: %w", err)
		}
		if err := rm.completeLifecycleOperation(ctx, operation.OperationID, createRepositoryOperationResult{RepositoryID: dbRepo.RepoID.String()}); err != nil {
			return nil, fmt.Errorf("repository created but journal completion failed: %w", err)
		}
	}

	rm.repoAudit(cleanPath).Operation("repository.initialize",
		zap.String("repository_id", config.ID),
		zap.String("repository_name", config.Name),
	)
	rm.logger.Info("repository initialized",
		zap.String("operation", "repository.initialize"),
		zap.String("repository_id", config.ID),
		zap.String("repository_path", cleanPath),
	)

	return &dbRepo, nil
}

func prepareRepositoryInitializationTarget(path string) (created bool, err error) {
	info, err := os.Stat(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		if err := os.Mkdir(path, 0o755); err != nil {
			return false, fmt.Errorf("%w: create target directory: %v", ErrRepositoryStorageNotWritable, err)
		}
		created = true
	case err != nil:
		return false, fmt.Errorf("%w: inspect target directory: %v", ErrRepositoryStorageNotWritable, err)
	case !info.IsDir():
		return false, fmt.Errorf("%w: target path is not a directory", ErrRepositoryTargetNotEmpty)
	default:
		entries, err := os.ReadDir(path)
		if err != nil {
			return false, fmt.Errorf("%w: read target directory: %v", ErrRepositoryStorageNotWritable, err)
		}
		if len(entries) != 0 {
			return false, fmt.Errorf("%w: %s", ErrRepositoryTargetNotEmpty, path)
		}
	}

	probe, err := os.CreateTemp(path, layout.TempPattern("write-probe"))
	if err != nil {
		if created {
			_ = os.RemoveAll(path)
		}
		return false, fmt.Errorf("%w: create probe file: %v", ErrRepositoryStorageNotWritable, err)
	}
	probePath := probe.Name()
	if closeErr := probe.Close(); closeErr != nil {
		_ = os.Remove(probePath)
		if created {
			_ = os.RemoveAll(path)
		}
		return false, fmt.Errorf("%w: close probe file: %v", ErrRepositoryStorageNotWritable, closeErr)
	}
	if removeErr := os.Remove(probePath); removeErr != nil {
		if created {
			_ = os.RemoveAll(path)
		}
		return false, fmt.Errorf("%w: remove probe file: %v", ErrRepositoryStorageNotWritable, removeErr)
	}
	return created, nil
}

func cleanupRepositoryInitializationTarget(path string, targetCreated bool) error {
	if targetCreated {
		return os.RemoveAll(path)
	}

	var cleanupErrors []error
	for _, name := range []string{
		".lumiliorepo",
		layout.PrivateRoot,
		layout.Inbox,
	} {
		target := filepath.Join(path, name)
		if err := os.RemoveAll(target); err != nil {
			cleanupErrors = append(cleanupErrors, fmt.Errorf("remove %s: %w", target, err))
		}
	}
	return errors.Join(cleanupErrors...)
}

func (rm *DefaultRepositoryManager) GetRepository(id string) (*repo.Repository, error) {
	repoUUID, err := uuid.Parse(id)
	if err != nil {
		return nil, fmt.Errorf("invalid repository ID: %w", err)
	}

	dbRepo, err := rm.queries.GetRepository(context.Background(), repoUUID)
	if err != nil {
		return nil, fmt.Errorf("repository not found: %w", err)
	}

	return &dbRepo, nil
}

func (rm *DefaultRepositoryManager) GetRepositoryByPath(path string) (*repo.Repository, error) {
	cleanPath, err := CanonicalizeRepositoryPath(path)
	if err != nil {
		return nil, fmt.Errorf("invalid path: %w", err)
	}

	dbRepo, err := rm.queries.GetRepositoryByPath(context.Background(), cleanPath)
	if err != nil {
		return nil, fmt.Errorf("repository not found at path %s: %w", cleanPath, err)
	}

	return &dbRepo, nil
}

func (rm *DefaultRepositoryManager) ListRepositories() ([]*repo.Repository, error) {
	repos, err := rm.queries.ListRepositories(context.Background())
	if err != nil {
		return nil, fmt.Errorf("failed to list repositories: %w", err)
	}

	result := make([]*repo.Repository, len(repos))
	for i := range repos {
		result[i] = &repos[i]
	}

	return result, nil
}

func (rm *DefaultRepositoryManager) PreviewRepositoryRemoval(ctx context.Context, id string) (RepositoryRemovalImpact, error) {
	repoUUID, err := uuid.Parse(id)
	if err != nil {
		return RepositoryRemovalImpact{}, fmt.Errorf("invalid repository ID: %w", err)
	}
	existing, err := rm.queries.GetRepository(ctx, repoUUID)
	if err != nil {
		return RepositoryRemovalImpact{}, fmt.Errorf("load repository removal impact: %w", err)
	}
	impact := RepositoryRemovalImpact{
		RepositoryID: existing.RepoID.String(), RepositoryName: existing.Name,
	}
	if err := rm.reader.Statements().QueryRowContext(ctx, `
		WITH repository_assets AS (
			SELECT occurrence.asset_id, max(occurrence.file_size) AS file_size
			FROM active_asset_occurrences occurrence
			WHERE occurrence.repository_id = ?
			GROUP BY occurrence.asset_id
		)
		SELECT count(*), coalesce(sum(file_size), 0)
		FROM repository_assets
	`, repoUUID).Scan(&impact.AssetCount, &impact.CatalogMediaBytes); err != nil {
		return RepositoryRemovalImpact{}, fmt.Errorf("count repository assets: %w", err)
	}
	if err := rm.reader.Statements().QueryRowContext(ctx, `
		SELECT count(DISTINCT album_assets.album_id)
		FROM album_assets
		JOIN active_asset_occurrences occurrence
		  ON occurrence.asset_id = album_assets.asset_id
		WHERE occurrence.repository_id = ?
	`, repoUUID).Scan(&impact.AlbumCount); err != nil {
		return RepositoryRemovalImpact{}, fmt.Errorf("count affected albums: %w", err)
	}
	if err := rm.reader.Statements().QueryRowContext(ctx, `
		SELECT count(*) FROM repository_scans
		WHERE repository_id=? AND status IN ('queued','walking','sweeping')
	`, repoUUID).Scan(&impact.ActiveTaskCount); err != nil {
		return RepositoryRemovalImpact{}, fmt.Errorf("count repository catalog work: %w", err)
	}
	if err := rm.reader.Statements().QueryRowContext(ctx, `
		SELECT count(*) FROM cloud_import_runs WHERE repository_id = ?
	`, repoUUID).Scan(&impact.CloudImportCount); err != nil {
		return RepositoryRemovalImpact{}, fmt.Errorf("count repository cloud import receipts: %w", err)
	}
	privatePath := filepath.Join(existing.Path, layout.PrivateRoot)
	if info, statErr := os.Stat(privatePath); statErr == nil && info.IsDir() {
		size, measureErr := directoryTreeSize(privatePath)
		if measureErr != nil {
			impact.PrivateStateFound = false
			impact.PrivateStateBytes = 0
		} else {
			impact.PrivateStateFound = true
			impact.PrivateStateBytes = size
		}
	}
	return impact, nil
}

func (rm *DefaultRepositoryManager) RemoveRepository(ctx context.Context, id string, requests ...LifecycleRequest) (LifecycleReceipt, error) {
	repoUUID, err := uuid.Parse(id)
	if err != nil {
		return LifecycleReceipt{}, fmt.Errorf("invalid repository ID: %w", err)
	}
	request := firstLifecycleRequest(requests)
	// A retry of a detach that already completed finds no row to re-read; the
	// journal answers it with the same receipt. Any other payload under the
	// same request ID is a conflict.
	if replayed, ok, err := rm.replayCompletedDetach(ctx, request.RequestID, id); err != nil {
		return LifecycleReceipt{}, err
	} else if ok {
		return replayed, nil
	}
	existing, err := rm.queries.GetRepository(ctx, repoUUID)
	if err != nil {
		return LifecycleReceipt{}, err
	}
	// The projected facts give a typed refusal before any barrier; the
	// decision that counts is re-derived on the row read under the lifecycle
	// mutex.
	if err := rm.admitRepositoryAction(ctx, existing, ActionDetach); err != nil {
		return LifecycleReceipt{}, err
	}
	releaseMutation, err := rm.acquireRepositoryMutationContext(ctx, repoUUID)
	if err != nil {
		return LifecycleReceipt{}, fmt.Errorf("%w: repository is busy: %v", ErrRepositoryBusy, err)
	}
	defer releaseMutation()

	existing, err = rm.queries.GetRepository(ctx, repoUUID)
	if err != nil {
		return LifecycleReceipt{}, err
	}
	if err := rm.admitRepositoryAction(ctx, existing, ActionDetach); err != nil {
		return LifecycleReceipt{}, err
	}
	if existing.Activity != storagestate.RepositoryActivityIdle {
		// The policy admitted stale activity only because the original is
		// positively unavailable; nothing can finish it, so it is cleared.
		if _, err := rm.queries.FinishRepositoryActivity(ctx, repo.FinishRepositoryActivityParams{
			RepoID: repoUUID, Activity: existing.Activity, UpdatedAt: dbtypes.NewTimestamp(time.Now().UTC()),
		}); err != nil {
			return LifecycleReceipt{}, fmt.Errorf("clear offline repository activity before detach: %w", err)
		}
		existing, err = rm.queries.GetRepository(ctx, repoUUID)
		if err != nil {
			return LifecycleReceipt{}, err
		}
		if existing.Activity != storagestate.RepositoryActivityIdle {
			return LifecycleReceipt{}, fmt.Errorf("%w: repository activity is %s", ErrRepositoryBusy, existing.Activity)
		}
	}
	operation, replay, err := rm.beginLifecycleOperation(ctx, lifecycleBeginInput{
		RequestID: request.RequestID, Kind: lifecycleKindDetachRepository,
		Payload: detachRepositoryOperationPayload{RepositoryID: id, Path: existing.Path, Name: existing.Name},
		Actor:   request.Actor, ActorUserID: request.ActorUserID, HostInstanceID: request.HostInstanceID,
		TargetType: "repository", TargetID: &id,
	})
	if err != nil {
		return LifecycleReceipt{}, err
	}
	if replay {
		if err := lifecycleReplayError(operation); err != nil {
			return LifecycleReceipt{}, err
		}
		return receiptFor(operation, true), nil
	}
	failPrepared := func(cause error) (LifecycleReceipt, error) {
		// The drain can end with ctx, so the refusal is recorded on a cleanup
		// context: the journal never stays prepared for a removal that did
		// not run.
		cleanup, cancel := catalogtx.CleanupContext(ctx)
		defer cancel()
		_ = rm.failLifecycleOperation(cleanup, operation.OperationID, true, cause, nil)
		return LifecycleReceipt{}, cause
	}
	// The barrier refuses new handles from here, in memory and then in the
	// catalog row, and the removal waits for the open ones to close: no
	// handle writes into the tree after the removal commits.
	barrier := rm.enterMaintenance(repoUUID)
	defer barrier.Leave()
	if _, err := rm.queries.BeginRepositoryMaintenance(ctx, repo.BeginRepositoryMaintenanceParams{
		RepoID: repoUUID, UpdatedAt: dbtypes.NewTimestamp(time.Now().UTC()),
	}); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return failPrepared(fmt.Errorf("%w: repository changed state before maintenance began", ErrRepositoryBusy))
		}
		return failPrepared(fmt.Errorf("enter repository removal maintenance: %w", err))
	}
	maintenanceCommitted := true
	defer func() {
		if !maintenanceCommitted {
			return
		}
		cleanup, cancel := catalogtx.CleanupContext(ctx)
		defer cancel()
		_, _ = rm.queries.EndRepositoryMaintenance(cleanup, repo.EndRepositoryMaintenanceParams{
			RepoID: repoUUID, Reachability: existing.Reachability, Activity: existing.Activity,
			UpdatedAt: dbtypes.NewTimestamp(time.Now().UTC()),
		})
	}()
	if err := barrier.DrainContext(ctx); err != nil {
		return failPrepared(err)
	}
	tx, err := rm.writer.BeginTx(ctx, catalogtx.OperationRepositoryRemove, nil)
	if err != nil {
		return failPrepared(fmt.Errorf("begin repository removal: %w", err))
	}
	defer func() { _ = tx.Rollback() }()
	// The catalog has one writer: the removal transaction must be rolled back
	// before the journal records the failure in its own transaction.
	failInTx := func(cause error) (LifecycleReceipt, error) {
		_ = tx.Rollback()
		return failPrepared(cause)
	}
	queries := rm.queries.WithTx(tx.Raw())
	// The maintenance barrier keeps every handle out of this transaction, and
	// the catalog row refuses new repository compute. Catalog cascades remove its durable
	// desired state; the disposable River projection is not part of removal.
	// Logical media and stacks are projections of Assets, not repository-owned
	// filesystem entries. Rehome them before deleting the repository whenever a
	// member still has an active Location elsewhere; otherwise the repository
	// foreign-key cascade would discard a valid exact-copy projection.
	if _, err := tx.ExecContext(ctx, `
		UPDATE media_items AS item
		SET repository_id = (
			SELECT occurrence.repository_id
			FROM active_asset_occurrences occurrence
			WHERE occurrence.repository_id <> ?
			  AND (
				occurrence.asset_id = item.primary_asset_id
				OR EXISTS (
					SELECT 1 FROM media_item_assets member
					WHERE member.media_item_id = item.media_item_id
					  AND member.asset_id = occurrence.asset_id
				)
			  )
			ORDER BY occurrence.repository_id
			LIMIT 1
		)
		WHERE item.repository_id = ?
		  AND EXISTS (
			SELECT 1 FROM active_asset_occurrences occurrence
			WHERE occurrence.repository_id <> ?
			  AND (
				occurrence.asset_id = item.primary_asset_id
				OR EXISTS (
					SELECT 1 FROM media_item_assets member
					WHERE member.media_item_id = item.media_item_id
					  AND member.asset_id = occurrence.asset_id
				)
			  )
		  )
	`, repoUUID, repoUUID, repoUUID); err != nil {
		return failInTx(fmt.Errorf("rehome repository media items: %w", err))
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE asset_stacks AS stack
		SET repository_id = (
			SELECT item.repository_id
			FROM asset_stack_members member
			JOIN media_items item ON item.media_item_id = member.media_item_id
			WHERE member.stack_id = stack.stack_id
			  AND item.repository_id IS NOT NULL
			  AND item.repository_id <> ?
			ORDER BY item.repository_id
			LIMIT 1
		)
		WHERE stack.repository_id = ?
		  AND EXISTS (
			SELECT 1
			FROM asset_stack_members member
			JOIN media_items item ON item.media_item_id = member.media_item_id
			WHERE member.stack_id = stack.stack_id
			  AND item.repository_id IS NOT NULL
			  AND item.repository_id <> ?
		  )
	`, repoUUID, repoUUID, repoUUID); err != nil {
		return failInTx(fmt.Errorf("rehome repository asset stacks: %w", err))
	}
	// Repository removal leaves the files in place and purges the
	// repository's entries through the lifecycle's single purge path: Assets
	// with an entry elsewhere survive, and Assets whose files here were
	// already missing are collected too.
	if _, err := lifecycle.PurgeRepositoryEntriesTx(ctx, tx.Raw(), repoUUID); err != nil {
		return failInTx(err)
	}
	if err := queries.DeleteRepository(ctx, repoUUID); err != nil {
		return failInTx(fmt.Errorf("delete repository catalog: %w", err))
	}
	if _, err := recordLifecycleAuditWithQueries(ctx, queries, LifecycleAuditInput{
		Actor: request.Actor, ActorUserID: request.ActorUserID, HostInstanceID: request.HostInstanceID, RequestID: request.RequestID,
		Action: "remove_repository", TargetType: "repository", TargetID: id,
		Source: auditSourceForActor(request.Actor), ConfirmationType: "exact_repository_name",
		OldPath: existing.Path, Result: AuditResultSucceeded,
		Details: map[string]any{"repository_name": existing.Name, "files_preserved": true},
	}); err != nil {
		return failInTx(fmt.Errorf("audit repository removal: %w", err))
	}
	// The journal completes in the same transaction as the removal, so no
	// crash leaves a detached Repository with a running operation.
	result := detachRepositoryOperationResult{RepositoryID: id, FilesPreserved: true}
	encoded, err := marshalOptionalLifecycleJSON(result)
	if err != nil {
		return failInTx(err)
	}
	completed, err := queries.CompleteLifecycleOperation(ctx, repo.CompleteLifecycleOperationParams{
		OperationID: operation.OperationID, Result: encoded, UpdatedAt: dbtypes.NewTimestamp(time.Now().UTC()),
	})
	if err != nil {
		return failInTx(fmt.Errorf("complete repository detach journal: %w", err))
	}
	if err := rm.recordJournalAudit(ctx, queries, operation, AuditResultSucceeded, "", result); err != nil {
		return failInTx(err)
	}
	if err := tx.Commit(); err != nil {
		return failInTx(fmt.Errorf("commit repository removal: %w", err))
	}
	maintenanceCommitted = false

	rm.repoAudit(existing.Path).Operation("repository.remove",
		zap.String("repository_id", id),
		zap.String("repository_name", existing.Name),
		zap.String("preserved_path", existing.Path),
	)
	return receiptFor(completed, false), nil
}

// replayCompletedDetach answers a retried detach whose Repository row is
// already gone. The journal payload must name the same Repository.
func (rm *DefaultRepositoryManager) replayCompletedDetach(ctx context.Context, requestID, repositoryID string) (LifecycleReceipt, bool, error) {
	requestID = strings.TrimSpace(requestID)
	if requestID == "" {
		return LifecycleReceipt{}, false, nil
	}
	operation, err := rm.queries.GetLifecycleOperationByRequestID(ctx, requestID)
	if errors.Is(err, sql.ErrNoRows) {
		return LifecycleReceipt{}, false, nil
	}
	if err != nil {
		return LifecycleReceipt{}, false, fmt.Errorf("find lifecycle request: %w", err)
	}
	if operation.Kind != lifecycleKindDetachRepository {
		return LifecycleReceipt{}, false, ErrLifecycleRequestConflict
	}
	var payload detachRepositoryOperationPayload
	if err := json.Unmarshal(operation.Payload, &payload); err != nil || payload.RepositoryID != repositoryID {
		return LifecycleReceipt{}, false, ErrLifecycleRequestConflict
	}
	if err := lifecycleReplayError(operation); err != nil {
		return LifecycleReceipt{}, false, err
	}
	return receiptFor(operation, true), true, nil
}

func firstLifecycleRequest(requests []LifecycleRequest) LifecycleRequest {
	if len(requests) == 0 {
		return LifecycleRequest{Actor: "server"}
	}
	return requests[0]
}

func repositoryReachabilityAllowsStaleActivityDetach(reachability storagestate.RepositoryReachability) bool {
	return reachability == storagestate.RepositoryReachabilityOffline ||
		reachability == storagestate.RepositoryReachabilityIdentityError
}

func directoryTreeSize(root string) (int64, error) {
	var total int64
	err := filepath.WalkDir(root, func(_ string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		total += info.Size()
		return nil
	})
	return total, err
}

// BeginRepositoryWork establishes the repository's own persistent activity gate
// used by lifecycle maintenance. Its callers publish only catalog/queue intent, so
// they deliberately take neither the lifecycle mutex nor the maintenance
// barrier: waiting for active media readers would put an unbounded
// filesystem operation on a synchronous request path. The activity compare-and-swap admits work only
// while the child itself is reachable and idle, and serializes enqueue with
// repository removal; the worker resolves the current Location again before
// execution. Parent Storage Location health, status, marker, and lifecycle
// mutexes never participate in admission.
//
// Callers must invoke the returned release function after their catalog write
// or queue-enqueue section.
func (rm *DefaultRepositoryManager) BeginRepositoryWork(ctx context.Context, id string, activity storagestate.RepositoryActivity) (*repo.Repository, func() error, error) {
	repositoryID, err := uuid.Parse(strings.TrimSpace(id))
	if err != nil {
		return nil, nil, fmt.Errorf("invalid repository ID: %w", err)
	}
	started, err := rm.queries.BeginRepositoryActivity(ctx, repo.BeginRepositoryActivityParams{
		RepoID: repositoryID, Activity: activity, UpdatedAt: dbtypes.NewTimestamp(time.Now().UTC()),
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil, fmt.Errorf("%w: repository is unavailable or has active work", ErrRepositoryBusy)
		}
		return nil, nil, fmt.Errorf("begin repository work: %w", err)
	}
	released := false
	release := func() error {
		if released {
			return nil
		}
		released = true
		cleanup, cancel := catalogtx.CleanupContext(ctx)
		defer cancel()
		_, finishErr := rm.queries.FinishRepositoryActivity(cleanup, repo.FinishRepositoryActivityParams{
			RepoID: repositoryID, Activity: activity, UpdatedAt: dbtypes.NewTimestamp(time.Now().UTC()),
		})
		return finishErr
	}
	return &started, release, nil
}

func (rm *DefaultRepositoryManager) WriteRepositorySidecar(ctx context.Context, repositoryID, assetID string, data []byte) error {
	id, err := uuid.Parse(strings.TrimSpace(repositoryID))
	if err != nil {
		return err
	}
	repository, err := rm.queries.BeginRepositoryActivity(ctx, repo.BeginRepositoryActivityParams{
		RepoID: id, Activity: storagestate.RepositoryActivityProcessing, UpdatedAt: dbtypes.NewTimestamp(time.Now().UTC()),
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: repository is unavailable or has active work", ErrRepositoryBusy)
		}
		return err
	}
	defer func() {
		cleanup, cancel := catalogtx.CleanupContext(ctx)
		defer cancel()
		_, _ = rm.queries.FinishRepositoryActivity(cleanup, repo.FinishRepositoryActivityParams{
			RepoID: id, Activity: storagestate.RepositoryActivityProcessing, UpdatedAt: dbtypes.NewTimestamp(time.Now().UTC()),
		})
	}()
	repositoryFS, err := rm.files.OpenContext(ctx, repository)
	if err != nil {
		return err
	}
	defer repositoryFS.Close()
	target, err := studioRecordPath(assetID)
	if err != nil {
		return err
	}
	if err := repositoryFS.MkdirAllPrivate(layout.StudioDir(), 0o755); err != nil {
		return err
	}
	if err := repositoryFS.VerifyIdentity(); err != nil {
		return err
	}
	_, err = repositoryFS.WritePrivateFileAtomic(target, bytes.NewReader(data), 0o644)
	return err
}

func (rm *DefaultRepositoryManager) ReadRepositorySidecar(ctx context.Context, repositoryID, assetID string) ([]byte, error) {
	id, err := uuid.Parse(strings.TrimSpace(repositoryID))
	if err != nil {
		return nil, err
	}
	repository, err := rm.queries.GetRepository(ctx, id)
	if err != nil {
		return nil, err
	}
	repositoryFS, err := rm.files.OpenContext(ctx, repository)
	if err != nil {
		return nil, err
	}
	defer repositoryFS.Close()
	target, err := studioRecordPath(assetID)
	if err != nil {
		return nil, err
	}
	content, err := repositoryFS.ReadPrivateFile(target)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return content, err
}

// studioRecordPath is the Studio record of one Asset.
func studioRecordPath(assetID string) (layout.Path, error) {
	id, err := uuid.Parse(strings.TrimSpace(assetID))
	if err != nil {
		return layout.Path{}, fmt.Errorf("%w: asset id %q", layout.ErrPathInvalid, assetID)
	}
	return layout.Studio(id)
}

// RenameRepository changes only the mutable display name. Storage strategy,
// duplicate handling, identity, ownership, role, root and path are copied from
// the authoritative existing marker/catalog record and cannot be supplied by
// the caller. The repository's own marker and path decide the write; parent
// Storage Location status and marker are not consulted.
// RepositoryRenameResult is the renamed row and the journal receipt.
type RepositoryRenameResult struct {
	Repository repo.Repository
	Receipt    LifecycleReceipt
}

// Test seams for the rename race and rollback proofs (R5, R12). They run
// only when a test installs them.
var (
	testHookBeforeRenameLease         func()
	testHookBeforeRenameCatalogCommit func() error
)

// RenameRepository changes only the raw display name. Everything that decides
// the outcome is read under the lifecycle mutex: the current catalog row (a
// reconnect may have moved the Repository), the role-aware policy on those
// facts, and the complete marker at the current path. The marker is replaced
// with a guarded atomic write that refuses a changed identity, and so is the
// rollback, so a marker another writer replaced is never overwritten.
func (rm *DefaultRepositoryManager) RenameRepository(ctx context.Context, id, name string, requests ...LifecycleRequest) (*RepositoryRenameResult, error) {
	if err := ValidateRepositoryName(name); err != nil {
		return nil, err
	}
	repositoryID, err := uuid.Parse(id)
	if err != nil {
		return nil, fmt.Errorf("invalid repository ID: %w", err)
	}
	repository, err := rm.queries.GetRepository(ctx, repositoryID)
	if err != nil {
		return nil, err
	}
	if err := rm.admitRepositoryAction(ctx, repository, ActionRename); err != nil {
		return nil, err
	}
	if testHookBeforeRenameLease != nil {
		testHookBeforeRenameLease()
	}
	// Rename takes only the lifecycle mutex: it rewrites the marker's name
	// with a guarded replace and changes no path, so open handles stay
	// valid and nothing waits for them.
	releaseRepository, err := rm.acquireRepositoryMutationContext(ctx, repositoryID)
	if err != nil {
		return nil, fmt.Errorf("%w: repository is busy: %v", ErrRepositoryBusy, err)
	}
	defer releaseRepository()

	repository, err = rm.queries.GetRepository(ctx, repositoryID)
	if err != nil {
		return nil, err
	}
	if err := rm.admitRepositoryAction(ctx, repository, ActionRename); err != nil {
		return nil, err
	}
	current, err := rm.identities().LoadRepository(repository.Path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, fmt.Errorf("%w: %s", ErrRepositoryOffline, repository.Path)
	case err != nil:
		return nil, fmt.Errorf("%w: %v", ErrRepositoryMarkerInvalid, err)
	case current.ID != id:
		return nil, fmt.Errorf("%w: %s holds repository %s, not %s", ErrRepositoryIDMismatch, repository.Path, current.ID, id)
	}
	previous := *current
	updated := *current
	updated.Name = name
	request := firstLifecycleRequest(requests)
	rollback := renameRepositoryRollbackData{PreviousConfig: previous}
	operation, existed, err := rm.beginLifecycleOperation(ctx, lifecycleBeginInput{
		RequestID: request.RequestID, Kind: lifecycleKindRenameRepository,
		Payload: renameRepositoryOperationPayload{
			RepositoryID: id, Path: repository.Path, NewName: name,
		},
		Actor: request.Actor, ActorUserID: request.ActorUserID, HostInstanceID: request.HostInstanceID, TargetType: "repository", TargetID: &id,
		RollbackData: rollback,
	})
	if err != nil {
		return nil, err
	}
	if existed {
		switch operation.Status {
		case lifecycleStatusCompleted:
			result, err := rm.queries.GetRepository(ctx, repositoryID)
			if err != nil {
				return nil, err
			}
			return &RepositoryRenameResult{Repository: result, Receipt: receiptFor(operation, true)}, nil
		case lifecycleStatusRunning:
			if err := rm.recoverRenameRepositoryOperation(ctx, operation); err != nil {
				return nil, err
			}
			result, err := rm.queries.GetRepository(ctx, repositoryID)
			if err != nil {
				return nil, err
			}
			recovered, err := rm.queries.GetLifecycleOperation(ctx, operation.OperationID)
			if err != nil {
				return nil, err
			}
			return &RepositoryRenameResult{Repository: result, Receipt: receiptFor(recovered, true)}, nil
		default:
			return nil, lifecycleReplayError(operation)
		}
	}

	files := rm.markers()
	if err := updated.SaveGuarded(files, repository.Path, id); err != nil {
		_ = rm.failLifecycleOperation(ctx, operation.OperationID, true, err, rollback)
		if errors.Is(err, marker.ErrIdentityChanged) {
			return nil, fmt.Errorf("%w: marker at %s changed before the rename was written", ErrRepositoryIDMismatch, repository.Path)
		}
		return nil, fmt.Errorf("write renamed repository marker: %w", err)
	}
	// From here the only legal rollback is the previous complete marker, and
	// only while the marker still carries this identity.
	rollbackMarker := func() bool {
		return previous.SaveGuarded(files, repository.Path, id) == nil
	}
	if err := rm.updateLifecycleOperationPhase(ctx, operation.OperationID, lifecyclePhaseFilesystemApplied, rollback); err != nil {
		rolledBack := rollbackMarker()
		_ = rm.failLifecycleOperation(ctx, operation.OperationID, rolledBack, err, rollback)
		return nil, fmt.Errorf("record renamed repository marker: %w", err)
	}
	if testHookBeforeRenameCatalogCommit != nil {
		if err := testHookBeforeRenameCatalogCommit(); err != nil {
			rolledBack := rollbackMarker()
			_ = rm.failLifecycleOperation(ctx, operation.OperationID, rolledBack, err, rollback)
			return nil, fmt.Errorf("commit renamed repository: %w", err)
		}
	}
	renamed, err := rm.queries.UpdateRepository(ctx, repo.UpdateRepositoryParams{
		RepoID: repositoryID, Name: name, Config: updated,
		DefaultOwnerID: repository.DefaultOwnerID,
		UpdatedAt:      dbtypes.NewTimestamp(time.Now().UTC()),
	})
	if err != nil {
		rolledBack := rollbackMarker()
		_ = rm.failLifecycleOperation(ctx, operation.OperationID, rolledBack, err, rollback)
		return nil, fmt.Errorf("commit renamed repository: %w", err)
	}
	if err := rm.completeLifecycleOperation(ctx, operation.OperationID,
		renameRepositoryOperationResult{RepositoryID: id, Name: name}); err != nil {
		return nil, err
	}
	completed, err := rm.queries.GetLifecycleOperation(ctx, operation.OperationID)
	if err != nil {
		return nil, err
	}
	return &RepositoryRenameResult{Repository: renamed, Receipt: receiptFor(completed, false)}, nil
}

func (rm *DefaultRepositoryManager) repoAudit(repoPath string) logging.RepositoryAuditLogger {
	if rm.auditProvider == nil {
		return logging.NoopRepositoryAuditLogger()
	}
	return rm.auditProvider.ForPath(repoPath)
}

// acquireRepositoryMutationContext takes one Repository's lifecycle mutex.
// It excludes other lifecycle operations and the reconciler; handles never
// take it.
func (rm *DefaultRepositoryManager) acquireRepositoryMutationContext(ctx context.Context, repositoryID uuid.UUID) (func(), error) {
	if rm == nil || rm.files == nil || rm.files.AccessCoordinator() == nil {
		return func() {}, nil
	}
	return rm.files.AccessCoordinator().AcquireRepositoryLifecycleContext(ctx, []uuid.UUID{repositoryID})
}

// acquireLifecycleLeases takes a Storage Location's lifecycle mutex shared
// and then the lifecycle mutexes of repositoryIDs, in the lock order of
// docs/architecture.md. Neither wait outlasts ctx (or access.RepositoryLeaseWait
// without a deadline): a busy mutex returns ErrRepositoryBusy and leaves
// nothing held. Handles never take these mutexes, so holding them does not
// keep a reader out; an operation that must is a barrier operation and also
// enters maintenance ([DefaultRepositoryManager.enterMaintenance]).
func (rm *DefaultRepositoryManager) acquireLifecycleLeases(ctx context.Context, storageLocationID uuid.UUID, repositoryIDs ...uuid.UUID) (func(), error) {
	if rm == nil || rm.files == nil || rm.files.AccessCoordinator() == nil {
		return func() {}, nil
	}
	coordinator := rm.files.AccessCoordinator()
	releaseStorageLocation, err := coordinator.AcquireStorageLocationChildLifecycleContext(ctx, storageLocationID)
	if err != nil {
		return nil, fmt.Errorf("%w: Storage Location is busy: %v", ErrRepositoryBusy, err)
	}
	releaseRepositories, err := coordinator.AcquireRepositoryLifecycleContext(ctx, repositoryIDs)
	if err != nil {
		releaseStorageLocation()
		return nil, fmt.Errorf("%w: repository is busy: %v", ErrRepositoryBusy, err)
	}
	return func() {
		releaseRepositories()
		releaseStorageLocation()
	}, nil
}

// enterMaintenance puts Repositories under the maintenance barrier. The
// caller holds their lifecycle mutexes, defers Leave, and drains the barrier
// before it changes a path or an identity.
func (rm *DefaultRepositoryManager) enterMaintenance(repositoryIDs ...uuid.UUID) *access.MaintenanceBarrier {
	if rm == nil || rm.files == nil {
		return nil
	}
	return rm.files.AccessCoordinator().EnterMaintenance(repositoryIDs...)
}

func normalizeRepoRole(role storagestate.RepoRole) storagestate.RepoRole {
	switch role {
	case storagestate.RepoRolePrimary:
		return storagestate.RepoRolePrimary
	default:
		return storagestate.RepoRoleRegular
	}
}

// GetRepositoryPath returns the repository path for use in asset filtering
func (rm *DefaultRepositoryManager) GetRepositoryPath(repoID string) (string, error) {
	repository, err := rm.GetRepository(repoID)
	if err != nil {
		return "", fmt.Errorf("failed to get repository: %w", err)
	}
	// Same reason as the media read path: a caller handed an unreachable path
	// can only produce a bare I/O error, which cannot be told apart from missing
	// data.
	if repository.Reachability != storagestate.RepositoryReachabilityActive {
		return "", fmt.Errorf("%w: %s", ErrRepositoryOffline, repository.Name)
	}
	return repository.Path, nil
}
