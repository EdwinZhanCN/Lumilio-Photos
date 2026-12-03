package storage

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"server/config"
	"server/internal/catalog"
	"server/internal/catalog/dbtypes"
	"server/internal/catalog/repo"
	"server/internal/storage/access"
	"server/internal/storage/hostfs"
	"server/internal/storage/layout"
	"server/internal/storage/repocfg"
	"server/internal/storage/storagestate"

	"github.com/google/uuid"
	"go.uber.org/zap"
)

func newCatalogRepositoryManager(t *testing.T) (*catalog.DB, *DefaultRepositoryManager) {
	t.Helper()
	ctx := context.Background()
	catalogDirectory := t.TempDir()
	if err := os.Chmod(catalogDirectory, 0o700); err != nil {
		t.Fatal(err)
	}
	catalog, err := catalog.Open(ctx, config.DatabaseConfig{Path: filepath.Join(catalogDirectory, "catalog.sqlite3")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = catalog.Close(context.Background()) })
	if err := catalog.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	files := NewRepositoryFSFactory(access.NewRepositoryAccessCoordinator(), catalog.Queries)
	manager, err := NewRepositoryManager(catalog.Writer, catalog.Reader, catalog.Queries, catalog.ReaderQueries, zap.NewNop(), nil, files)
	if err != nil {
		t.Fatal(err)
	}
	return catalog, manager
}

// createAcknowledgedForTest reviews the spec's target and acknowledges every
// reported risk, the way an administrator does through the Web review, so
// tests that only need a Repository on a non-default Location stay focused.
func createAcknowledgedForTest(t *testing.T, manager *DefaultRepositoryManager, spec CreateRepositorySpec) (*CreateRepositoryResult, error) {
	t.Helper()
	review, err := manager.AssessCreateTarget(context.Background(), AssessCreateTargetRequest{
		Intent: createIntentForRole(spec.Role), StorageLocationID: spec.StorageLocationID, DirectoryName: spec.DirectoryName,
	})
	if err != nil {
		return nil, err
	}
	spec.AssessmentToken, spec.AcknowledgedRisks = review.Token, RiskCodes(review.Risks)
	return manager.CreateRepository(context.Background(), spec)
}

func initializeDefaultStorageForTest(t *testing.T, manager *DefaultRepositoryManager, rootPath string) {
	t.Helper()
	ctx := context.Background()
	storageLocation, err := manager.EnsureDefaultStorageLocation(ctx, rootPath)
	if err != nil {
		t.Fatal(err)
	}
	if storageLocation.MountFingerprint == "" || storageLocation.MountFingerprint != hostfs.InspectPath(rootPath).MountFingerprint {
		t.Fatalf("registered mount fingerprint = %q", storageLocation.MountFingerprint)
	}
	if _, err := manager.CreateRepository(ctx, CreateRepositorySpec{
		RequestID: "test-primary:" + storageLocation.StorageLocationID.String(), Actor: "test",
		Name: "Primary", DirectoryName: "primary", Role: storagestate.RepoRolePrimary,
		StorageLocationID: storageLocation.StorageLocationID.String(),
	}); err != nil {
		t.Fatal(err)
	}
}

func TestRegisterRepositoryCopyRejectsPrimaryIdentityAsRegular(t *testing.T) {
	_, manager := newCatalogRepositoryManager(t)
	ctx := context.Background()
	rootPath := filepath.Join(t.TempDir(), "default")
	initializeDefaultStorageForTest(t, manager, rootPath)
	primary, err := manager.queries.GetPrimaryRepositoryRecord(ctx)
	if err != nil {
		t.Fatal(err)
	}
	config, err := repocfg.LoadConfigFromFile(primary.Path)
	if err != nil {
		t.Fatal(err)
	}
	copyPath := filepath.Join(t.TempDir(), "primary-copy")
	if err := os.MkdirAll(copyPath, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := config.SaveConfigToFile(copyPath); err != nil {
		t.Fatal(err)
	}
	if err := manager.dirManager.CreateStructure(copyPath); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.RegisterRepositoryCopy(ctx, copyPath, nil, storagestate.RepoRoleRegular); !errors.Is(err, ErrPathNotAllowed) {
		t.Fatalf("primary copy error = %v, want ErrPathNotAllowed", err)
	}
	loaded, err := repocfg.LoadConfigFromFile(copyPath)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.ID != primary.RepoID.String() {
		t.Fatalf("rejected primary copy identity changed to %s", loaded.ID)
	}
}

func TestCreateRepositoryLifecycleRequestIsDurablyIdempotent(t *testing.T) {
	catalog, manager := newCatalogRepositoryManager(t)
	ctx := context.Background()
	rootPath := filepath.Join(t.TempDir(), "default")
	storageLocation, err := manager.EnsureDefaultStorageLocation(ctx, rootPath)
	if err != nil {
		t.Fatal(err)
	}
	actor, err := catalog.Queries.CreateUser(ctx, repo.CreateUserParams{
		Username: "lifecycle-actor", Password: "test", DisplayName: "Lifecycle Actor", Role: "admin",
		WebauthnUserHandle: []byte("lifecycle-actor-handle"),
	})
	if err != nil {
		t.Fatal(err)
	}
	spec := CreateRepositorySpec{
		RequestID: "create-primary-1", Actor: "test:user:1", ActorUserID: &actor.UserID, HostInstanceID: "web-server-1",
		Name: "Primary", DirectoryName: "primary", Role: storagestate.RepoRolePrimary,
		StorageLocationID: storageLocation.StorageLocationID.String(),
	}
	first, err := manager.CreateRepository(ctx, spec)
	if err != nil {
		t.Fatal(err)
	}
	second, err := manager.CreateRepository(ctx, spec)
	if err != nil {
		t.Fatal(err)
	}
	if first.Repository.RepoID != second.Repository.RepoID {
		t.Fatalf("idempotent retry returned %s, want %s", second.Repository.RepoID, first.Repository.RepoID)
	}

	changed := spec
	changed.Name = "Different payload"
	if _, err := manager.CreateRepository(ctx, changed); !errors.Is(err, ErrLifecycleRequestConflict) {
		t.Fatalf("changed payload error = %v, want ErrLifecycleRequestConflict", err)
	}

	var completed int
	if err := catalog.SQL.QueryRowContext(ctx, `
		SELECT count(*) FROM lifecycle_operations
		WHERE request_id = 'create-primary-1' AND status = 'completed'
	`).Scan(&completed); err != nil {
		t.Fatal(err)
	}
	if completed != 1 {
		t.Fatalf("completed lifecycle rows = %d, want 1", completed)
	}
	var audited int
	if err := catalog.SQL.QueryRowContext(ctx, `
		SELECT count(*) FROM lifecycle_audit_events
		WHERE request_id = 'create-primary-1' AND action = 'create_repository'
			  AND result = 'succeeded' AND actor = 'test:user:1'
			  AND actor_user_id = ? AND host_instance_id = 'web-server-1'
	`, actor.UserID).Scan(&audited); err != nil {
		t.Fatal(err)
	}
	if audited != 1 {
		t.Fatalf("durable successful audit rows = %d, want 1", audited)
	}
}

func TestCreateRepositoryRequiresAndAuditsStorageRiskConfirmation(t *testing.T) {
	_, manager := newCatalogRepositoryManager(t)
	ctx := context.Background()
	base := t.TempDir()
	initializeDefaultStorageForTest(t, manager, filepath.Join(base, "default"))
	riskyRootPath := filepath.Join(base, "Dropbox")
	if err := os.Mkdir(riskyRootPath, 0o755); err != nil {
		t.Fatal(err)
	}
	storageLocation, err := manager.AddStorageLocation(ctx, riskyRootPath, "Cloud-synced disk")
	if err != nil {
		t.Fatal(err)
	}
	spec := CreateRepositorySpec{
		RequestID: "risk-confirmation-create", Actor: "web:test-admin", Name: "Risk Archive",
		DirectoryName: "risk-archive", Role: storagestate.RepoRoleRegular, StorageLocationID: storageLocation.StorageLocationID.String(),
	}
	var consent *StorageRiskConfirmationError
	if _, err := manager.CreateRepository(ctx, spec); !errors.As(err, &consent) || !errors.Is(err, ErrRepositoryRiskConfirmationRequired) {
		t.Fatalf("unconfirmed risky create error = %v, want StorageRiskConfirmationError", err)
	}
	if consent.Token == "" || !acknowledgesRisks(RiskCodes(consent.Risks), []StorageRisk{RiskCloudSync, RiskNonDefault}) {
		t.Fatalf("consent refusal = %+v, want a token and the cloud-sync and non-default risks", consent)
	}
	if _, err := os.Stat(filepath.Join(riskyRootPath, "risk-archive")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unconfirmed risky create mutated disk: %v", err)
	}
	rejected, err := manager.ListLifecycleAudit(ctx, LifecycleAuditFilter{Limit: 20})
	if err != nil {
		t.Fatal(err)
	}
	var rejectedRisk *LifecycleAuditEvent
	for index := range rejected {
		if rejected[index].RequestID == spec.RequestID {
			rejectedRisk = &rejected[index]
			break
		}
	}
	if rejectedRisk == nil || rejectedRisk.Result != AuditResultRejected ||
		rejectedRisk.FailureStage != "risk_confirmation" || rejectedRisk.ConfirmationType != "none" {
		t.Fatalf("rejected risk audit = %#v", rejectedRisk)
	}
	spec.AssessmentToken = consent.Token
	spec.AcknowledgedRisks = RiskCodes(consent.Risks)
	created, err := manager.CreateRepository(ctx, spec)
	if err != nil {
		t.Fatal(err)
	}
	events, err := manager.ListLifecycleAudit(ctx, LifecycleAuditFilter{
		TargetType: "repository", TargetID: created.Repository.RepoID.String(), Limit: 20,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].ConfirmationType != "storage_risk" || events[0].Result != AuditResultSucceeded {
		t.Fatalf("risk confirmation audit = %#v", events)
	}
}

func TestRecoverLifecycleOperationsRollsBackUncommittedCreate(t *testing.T) {
	_, manager := newCatalogRepositoryManager(t)
	ctx := context.Background()
	target := filepath.Join(t.TempDir(), "interrupted")
	if err := os.Mkdir(target, 0o755); err != nil {
		t.Fatal(err)
	}
	config := repocfg.NewRepositoryConfig("Interrupted")
	if err := manager.dirManager.CreateStructure(target); err != nil {
		t.Fatal(err)
	}
	if err := config.SaveConfigToFile(target); err != nil {
		t.Fatal(err)
	}
	targetID := config.ID
	operation, _, err := manager.beginLifecycleOperation(ctx, lifecycleBeginInput{
		RequestID: "interrupted-create", Kind: lifecycleKindCreateRepository,
		Payload: createRepositoryOperationPayload{
			Name: "Interrupted", Path: target, StorageLocationID: uuid.NewString(), Role: storagestate.RepoRoleRegular,
			StorageStrategy: "date", DuplicateHandling: "rename",
		},
		Actor: "web:admin", HostInstanceID: "web-server-recovery", TargetType: "repository", TargetID: &targetID,
		RollbackData: createRepositoryRollbackData{Path: target, TargetCreated: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := manager.updateLifecycleOperationPhase(ctx, operation.OperationID, lifecyclePhaseFilesystemApplied,
		createRepositoryRollbackData{Path: target, TargetCreated: true}); err != nil {
		t.Fatal(err)
	}

	if err := manager.RecoverLifecycleOperations(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(target); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("interrupted create target still exists: %v", err)
	}
	recovered, err := manager.queries.GetLifecycleOperation(ctx, operation.OperationID)
	if err != nil {
		t.Fatal(err)
	}
	if recovered.Status != lifecycleStatusRolledBack {
		t.Fatalf("recovered status = %q, want rolled_back", recovered.Status)
	}
	events, err := manager.ListLifecycleAudit(ctx, LifecycleAuditFilter{
		TargetType: "repository", TargetID: targetID, Limit: 20,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].Result != AuditResultRecovered || events[0].Source != "recovery" ||
		events[0].FailureStage != lifecyclePhaseFailed || events[0].Actor != "web:admin" ||
		events[0].HostInstanceID != "web-server-recovery" || events[0].RequestID != "interrupted-create" {
		t.Fatalf("recovery audit = %#v", events)
	}
}

func TestLifecycleRecoveryClaimsEveryJournalOnlyTargetBeforeMutation(t *testing.T) {
	_, manager := newCatalogRepositoryManager(t)
	ctx := context.Background()
	initializeDefaultStorageForTest(t, manager, filepath.Join(t.TempDir(), "default"))
	releaseOwnership, err := manager.AcquireRuntimeStorageOwnership(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer releaseOwnership()

	tests := []struct {
		kind     string
		lockKind string
		payload  func(string) any
	}{
		{lifecycleKindCreateRepository, "repository", func(path string) any { return createRepositoryOperationPayload{Path: path} }},
		{lifecycleKindOpenRepository, "repository", func(path string) any { return openRepositoryOperationPayload{Path: path} }},
		{lifecycleKindRegisterRepositoryCopy, "repository", func(path string) any { return registerRepositoryCopyOperationPayload{Path: path} }},
		{lifecycleKindRenameRepository, "repository", func(path string) any { return renameRepositoryOperationPayload{Path: path} }},
		{lifecycleKindCreateStorageLocation, "storage_location", func(path string) any { return createStorageLocationOperationPayload{Path: path} }},
		{lifecycleKindSwitchDefaultStorage, "storage_location", func(path string) any { return switchDefaultStorageOperationPayload{NewPath: path} }},
		{lifecycleKindReconnectStorage, "storage_location", func(path string) any { return switchDefaultStorageOperationPayload{NewPath: path} }},
	}
	for _, test := range tests {
		t.Run(test.kind, func(t *testing.T) {
			target := t.TempDir()
			var release func()
			var lockErr error
			if test.lockKind == "storage_location" {
				release, lockErr = acquireStorageLocationPathLock(ctx, target, true)
			} else {
				release, lockErr = acquireRepositoryPathLock(ctx, target, true)
			}
			if lockErr != nil {
				t.Fatal(lockErr)
			}
			defer release()
			payload, marshalErr := marshalLifecycleJSON(test.payload(target))
			if marshalErr != nil {
				t.Fatal(marshalErr)
			}
			recoveryCtx, cancel := context.WithTimeout(ctx, 25*time.Millisecond)
			defer cancel()
			err := manager.claimLifecycleRecoveryTargets(recoveryCtx, repo.LifecycleOperation{
				OperationID: uuid.NewString(), Kind: test.kind, Payload: payload,
			})
			if !errors.Is(err, hostfs.ErrLockUnavailable) {
				t.Fatalf("recovery lock error = %v", err)
			}
		})
	}
}

func TestStorageLocationAndCopyRegistrationUseDurableJournal(t *testing.T) {
	catalog, manager := newCatalogRepositoryManager(t)
	ctx := context.Background()
	base := t.TempDir()
	initializeDefaultStorageForTest(t, manager, filepath.Join(base, "default"))

	externalPath := filepath.Join(base, "external")
	if err := os.Mkdir(externalPath, 0o755); err != nil {
		t.Fatal(err)
	}
	request := LifecycleRequest{RequestID: "add-external-1", Actor: "test"}
	firstRoot, err := manager.AddStorageLocation(ctx, externalPath, "External", request)
	if err != nil {
		t.Fatal(err)
	}
	secondRoot, err := manager.AddStorageLocation(ctx, externalPath, "External", request)
	if err != nil {
		t.Fatal(err)
	}
	if firstRoot.StorageLocationID != secondRoot.StorageLocationID {
		t.Fatalf("Storage Location retry returned %s, want %s", secondRoot.StorageLocationID, firstRoot.StorageLocationID)
	}
	if _, err := manager.AddStorageLocation(ctx, externalPath, "Changed", request); !errors.Is(err, ErrLifecycleRequestConflict) {
		t.Fatalf("changed Storage Location request error = %v", err)
	}

	original, err := createAcknowledgedForTest(t, manager, CreateRepositorySpec{
		RequestID: "create-copy-source", Actor: "test", Name: "Source", DirectoryName: "source",
		Role: storagestate.RepoRoleRegular, StorageLocationID: firstRoot.StorageLocationID.String(),
	})
	if err != nil {
		t.Fatal(err)
	}
	copyPath := filepath.Join(firstRoot.Path, "copy")
	if err := os.Mkdir(copyPath, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := manager.dirManager.CreateStructure(copyPath); err != nil {
		t.Fatal(err)
	}
	copyConfig := original.Repository.Config
	if err := copyConfig.SaveConfigToFile(copyPath); err != nil {
		t.Fatal(err)
	}
	oldPrivateFile := filepath.Join(copyPath, layout.PrivateRoot, "work", "old-state")
	if err := os.MkdirAll(filepath.Dir(oldPrivateFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(oldPrivateFile, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}

	var scanned []string
	manager.SetInitialScanEnqueuer(func(_ context.Context, repositoryID string) error {
		scanned = append(scanned, repositoryID)
		return nil
	})
	copyRequest := LifecycleRequest{RequestID: "register-copy-1", Actor: "test"}
	registered, err := manager.RegisterRepositoryCopy(ctx, copyPath, nil, storagestate.RepoRoleRegular, copyRequest)
	if err != nil {
		t.Fatal(err)
	}
	replayed, err := manager.RegisterRepositoryCopy(ctx, copyPath, nil, storagestate.RepoRoleRegular, copyRequest)
	if err != nil {
		t.Fatal(err)
	}
	if registered.RepoID != replayed.RepoID || registered.RepoID == original.Repository.RepoID {
		t.Fatalf("copy identities: source=%s first=%s retry=%s", original.Repository.RepoID, registered.RepoID, replayed.RepoID)
	}
	if len(scanned) != 1 || scanned[0] != registered.RepoID.String() {
		t.Fatalf("copy initial scans = %#v", scanned)
	}
	// Simulate the at-least-once handoff crash window after queue acceptance
	// but before its lifecycle receipt. Restart retry may enqueue once more, and
	// then persists the receipt so further retries are no-ops.
	if _, err := catalog.SQL.ExecContext(ctx, `
		UPDATE lifecycle_operations
		SET result = json_set(result, '$.initial_scan_queued', json('false'))
		WHERE request_id = ?
	`, copyRequest.RequestID); err != nil {
		t.Fatal(err)
	}
	if err := manager.RetryPendingInitialRepositoryScans(ctx); err != nil {
		t.Fatal(err)
	}
	if err := manager.RetryPendingInitialRepositoryScans(ctx); err != nil {
		t.Fatal(err)
	}
	if len(scanned) != 2 || scanned[1] != registered.RepoID.String() {
		t.Fatalf("durably retried copy scans = %#v", scanned)
	}
	recovered, err := filepath.Glob(filepath.Join(copyPath, filepath.FromSlash(layout.RecoveryDir().String()), "*", "work", "old-state"))
	if err != nil {
		t.Fatal(err)
	}
	if len(recovered) != 1 {
		t.Fatalf("preserved staging files = %v", recovered)
	}
	receiptData, err := os.ReadFile(strings.TrimSuffix(filepath.Dir(filepath.Dir(recovered[0])), string(filepath.Separator)) + ".json")
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := ParseRecoveryReceipt(receiptData)
	if err != nil || receipt.Event != RecoveryEventRegisterCopy ||
		receipt.SourceRepositoryID != original.Repository.RepoID.String() || receipt.RepositoryID != registered.RepoID.String() {
		t.Fatalf("copy receipt = %+v, err=%v", receipt, err)
	}
	var completed int
	if err := catalog.SQL.QueryRowContext(ctx, `
		SELECT count(*) FROM lifecycle_operations
		WHERE request_id IN ('add-external-1', 'register-copy-1') AND status = 'completed'
	`).Scan(&completed); err != nil {
		t.Fatal(err)
	}
	if completed != 2 {
		t.Fatalf("completed journal rows = %d, want 2", completed)
	}
}

func TestRemoveRepositoryClearsCatalogAndPreservesFiles(t *testing.T) {
	catalog, manager := newCatalogRepositoryManager(t)
	ctx := context.Background()
	base := t.TempDir()
	initializeDefaultStorageForTest(t, manager, filepath.Join(base, "default"))
	storageLocation, err := manager.queries.GetDefaultStorageLocation(ctx)
	if err != nil {
		t.Fatal(err)
	}
	created, err := manager.CreateRepository(ctx, CreateRepositorySpec{
		RequestID: "remove-regular-create", Actor: "test", Name: "Removable Archive",
		DirectoryName: "removable", Role: storagestate.RepoRoleRegular, StorageLocationID: storageLocation.StorageLocationID.String(),
	})
	if err != nil {
		t.Fatal(err)
	}

	originalPath := filepath.Join(created.Repository.Path, layout.Inbox, "kept.jpg")
	if err := os.WriteFile(originalPath, []byte("original-media"), 0o644); err != nil {
		t.Fatal(err)
	}
	privatePath := filepath.Join(created.Repository.Path, layout.PrivateRoot, "work", "kept-state")
	if err := os.MkdirAll(filepath.Dir(privatePath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(privatePath, []byte("private-state"), 0o644); err != nil {
		t.Fatal(err)
	}
	owner, err := catalog.Queries.CreateUser(ctx, repo.CreateUserParams{
		Username: "removal-impact-owner", Password: "test", DisplayName: "Owner", Role: "admin",
		WebauthnUserHandle: []byte("removal-impact-owner-handle"),
	})
	if err != nil {
		t.Fatal(err)
	}
	assetID := uuid.New()
	contentID := uuid.New()
	seedRepositoryAssetOccurrence(
		t, catalog, created.Repository.RepoID, assetID, contentID, owner.UserID,
		"kept.jpg", int64(len("original-media")), true,
	)
	credentialID := uuid.New()
	if _, err := catalog.SQL.ExecContext(ctx, `
		INSERT INTO cloud_credentials (
			credential_id, provider, display_name, identity_hash, masked_identity,
			owner_id, created_at, updated_at
		) VALUES (?, 'icloud', 'Archive account', 'impact-identity', 'a***@example.com', ?, 1, 1)
	`, credentialID, owner.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.SQL.ExecContext(ctx, `
		INSERT INTO cloud_import_runs (
			run_id, repository_id, credential_id, owner_id, provider, status, created_at, updated_at
		) VALUES (?, ?, ?, ?, 'icloud', 'completed', 1, 1)
	`, uuid.New(), created.Repository.RepoID, credentialID, owner.UserID); err != nil {
		t.Fatal(err)
	}

	impact, err := manager.PreviewRepositoryRemoval(ctx, created.Repository.RepoID.String())
	if err != nil {
		t.Fatal(err)
	}
	if impact.RepositoryName != "Removable Archive" || impact.AssetCount != 1 || impact.CatalogMediaBytes != int64(len("original-media")) {
		t.Fatalf("removal impact = %+v", impact)
	}
	if impact.CloudImportCount != 1 {
		t.Fatalf("cloud import receipt impact = %d, want 1", impact.CloudImportCount)
	}
	if impact.ActiveTaskCount != 0 {
		t.Fatalf("catalog work impact = %d, want 0", impact.ActiveTaskCount)
	}
	if !impact.PrivateStateFound || impact.PrivateStateBytes < int64(len("private-state")) {
		t.Fatalf("private-state impact = %+v", impact)
	}
	if _, err := manager.RemoveRepository(ctx, created.Repository.RepoID.String(), LifecycleRequest{
		RequestID: "remove-regular", Actor: "test",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.queries.GetRepository(ctx, created.Repository.RepoID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("removed repository lookup error = %v, want sql.ErrNoRows", err)
	}
	var assets int
	if err := catalog.SQL.QueryRowContext(ctx, "SELECT count(*) FROM assets WHERE asset_id = ?", assetID).Scan(&assets); err != nil {
		t.Fatal(err)
	}
	if assets != 0 {
		t.Fatalf("remaining catalog assets = %d, want 0", assets)
	}
	// The purged entries queue no sidecar removal: the tree keeps its asset
	// sidecars for the catalog that opens it next.
	var sidecarRemovals int
	if err := catalog.SQL.QueryRowContext(ctx, "SELECT count(*) FROM asset_sidecar_removals").Scan(&sidecarRemovals); err != nil {
		t.Fatal(err)
	}
	if sidecarRemovals != 0 {
		t.Fatalf("a Repository removal queued %d sidecar removals, want none", sidecarRemovals)
	}
	var removalAudit int
	if err := catalog.SQL.QueryRowContext(ctx, `
		SELECT count(*) FROM lifecycle_audit_events
		WHERE request_id = 'remove-regular' AND action = 'remove_repository'
		  AND result = 'succeeded' AND confirmation_type = 'exact_repository_name'
		  AND old_path = ? AND json_extract(details, '$.files_preserved') = 1
	`, created.Repository.Path).Scan(&removalAudit); err != nil {
		t.Fatal(err)
	}
	if removalAudit != 1 {
		t.Fatalf("repository removal audit rows = %d, want 1", removalAudit)
	}
	for _, preservedPath := range []string{
		originalPath,
		privatePath,
		filepath.Join(created.Repository.Path, repoConfigFile),
	} {
		if _, err := os.Stat(preservedPath); err != nil {
			t.Fatalf("preserved file %s: %v", preservedPath, err)
		}
	}

	primary, err := manager.queries.GetPrimaryRepositoryRecord(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := manager.RemoveRepository(ctx, primary.RepoID.String()); !errors.Is(err, ErrPrimaryRepositoryNotRemovable) {
		t.Fatalf("primary removal error = %v, want ErrPrimaryRepositoryNotRemovable", err)
	}
}

func TestRemoveRepositoryPreservesAssetsWithLocationsElsewhere(t *testing.T) {
	catalog, manager := newCatalogRepositoryManager(t)
	ctx := context.Background()
	initializeDefaultStorageForTest(t, manager, filepath.Join(t.TempDir(), "default"))
	storageLocation, err := manager.queries.GetDefaultStorageLocation(ctx)
	if err != nil {
		t.Fatal(err)
	}
	create := func(name, directory string) repo.Repository {
		t.Helper()
		result, createErr := manager.CreateRepository(ctx, CreateRepositorySpec{
			RequestID: "create-" + directory, Actor: "test", Name: name,
			DirectoryName: directory, Role: storagestate.RepoRoleRegular, StorageLocationID: storageLocation.StorageLocationID.String(),
		})
		if createErr != nil {
			t.Fatal(createErr)
		}
		return *result.Repository
	}
	target := create("Exact Copy A", "exact-copy-a")
	survivor := create("Exact Copy B", "exact-copy-b")
	owner, err := catalog.Queries.CreateUser(ctx, repo.CreateUserParams{
		Username: "shared-removal-owner", Password: "test", DisplayName: "Shared Owner", Role: "admin",
		WebauthnUserHandle: []byte("shared-removal-owner-handle"),
	})
	if err != nil {
		t.Fatal(err)
	}
	assetID := uuid.New()
	contentID := uuid.New()
	seedRepositoryAssetOccurrence(
		t, catalog, target.RepoID, assetID, contentID, owner.UserID, "shared.jpg", 12, true,
	)
	seedRepositoryAssetOccurrence(
		t, catalog, survivor.RepoID, assetID, contentID, owner.UserID, "copy.jpg", 12, false,
	)

	mediaItemID := uuid.New()
	stackID := uuid.New()
	if _, err := catalog.SQL.ExecContext(ctx, `
		INSERT INTO media_items (
			media_item_id, owner_id, repository_id, media_kind,
			primary_asset_id, created_at, updated_at
		) VALUES (?, ?, ?, 'photo', ?, 1, 1)
	`, mediaItemID, owner.UserID, target.RepoID, assetID); err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.SQL.ExecContext(ctx, `
		INSERT INTO media_item_assets (asset_id, media_item_id, relation, created_at)
		VALUES (?, ?, 'original', 1)
	`, assetID, mediaItemID); err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.SQL.ExecContext(ctx, `
		INSERT INTO asset_stacks (
			stack_id, owner_id, repository_id, stack_kind,
			cover_media_item_id, created_at, updated_at
		) VALUES (?, ?, ?, 'manual', ?, 1, 1)
	`, stackID, owner.UserID, target.RepoID, mediaItemID); err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.SQL.ExecContext(ctx, `
		INSERT INTO asset_stack_members (media_item_id, stack_id, created_at)
		VALUES (?, ?, 1)
	`, mediaItemID, stackID); err != nil {
		t.Fatal(err)
	}
	var albumID int64
	if err := catalog.SQL.QueryRowContext(ctx, `
		INSERT INTO albums (user_id, album_name, created_at, updated_at)
		VALUES (?, 'Shared album', 1, 1)
		RETURNING album_id
	`, owner.UserID).Scan(&albumID); err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.SQL.ExecContext(ctx, `
		INSERT INTO album_assets (album_id, asset_id, added_time)
		VALUES (?, ?, 1)
	`, albumID, assetID); err != nil {
		t.Fatal(err)
	}
	assetIDs := `["` + assetID.String() + `"]`
	if _, err := catalog.SQL.ExecContext(ctx, `
		INSERT INTO share_links (
			share_id, owner_id, token_hash, title, source_kind, asset_ids,
			asset_count, expires_at, created_at, updated_at
		) VALUES (?, ?, ?, 'Shared link', 'asset_snapshot', ?, 1, 999999, 1, 1)
	`, uuid.New(), owner.UserID, []byte("shared-removal-token"), assetIDs); err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.SQL.ExecContext(ctx, `
		INSERT INTO agent_pins (pin_id, user_id, title, asset_ids, created_at, updated_at)
		VALUES (?, ?, 'Shared pin', ?, 1, 1)
	`, uuid.New(), owner.UserID, assetIDs); err != nil {
		t.Fatal(err)
	}

	impact, err := manager.PreviewRepositoryRemoval(ctx, target.RepoID.String())
	if err != nil {
		t.Fatal(err)
	}
	if impact.AssetCount != 1 || impact.CatalogMediaBytes != 12 || impact.AlbumCount != 1 || impact.ActiveTaskCount != 0 {
		t.Fatalf("shared-location removal impact = %+v", impact)
	}
	if _, err := manager.RemoveRepository(ctx, target.RepoID.String()); err != nil {
		t.Fatal(err)
	}

	assertStorageCount(t, catalog.SQL, `SELECT count(*) FROM assets WHERE asset_id = ?`, 1, assetID)
	assertStorageCount(t, catalog.SQL, `
		SELECT count(*) FROM active_asset_occurrences
		WHERE asset_id = ? AND repository_id = ?
	`, 1, assetID, survivor.RepoID)
	assertStorageCount(t, catalog.SQL, `SELECT count(*) FROM album_assets WHERE asset_id = ?`, 1, assetID)
	assertStorageCount(t, catalog.SQL, `SELECT count(*) FROM share_links WHERE asset_ids = ?`, 1, assetIDs)
	assertStorageCount(t, catalog.SQL, `SELECT count(*) FROM agent_pins WHERE asset_ids = ?`, 1, assetIDs)
	assertStorageCount(t, catalog.SQL, `
		SELECT count(*) FROM media_items
		WHERE media_item_id = ? AND repository_id = ?
	`, 1, mediaItemID, survivor.RepoID)
	assertStorageCount(t, catalog.SQL, `
		SELECT count(*) FROM asset_stacks
		WHERE stack_id = ? AND repository_id = ?
	`, 1, stackID, survivor.RepoID)
}

func seedRepositoryAssetOccurrence(
	t *testing.T,
	catalog *catalog.DB,
	repositoryID uuid.UUID,
	assetID uuid.UUID,
	contentID uuid.UUID,
	ownerID int32,
	filename string,
	fileSize int64,
	createAsset bool,
) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	if createAsset {
		if _, err := catalog.SQL.ExecContext(ctx, `
			INSERT INTO content_objects (
				content_id, hash_algorithm, full_hash, file_size, created_at
			) VALUES (?, 'blake3-v1', ?, ?, 1)
		`, contentID, strings.Repeat("a", 64), fileSize); err != nil {
			t.Fatal(err)
		}
		if _, err := catalog.SQL.ExecContext(ctx, `
			INSERT INTO assets (
				asset_id, owner_id, content_id, type, original_filename,
				mime_type, upload_time, updated_at
			) VALUES (?, ?, ?, 'PHOTO', ?, 'image/jpeg', 1, 1)
		`, assetID, ownerID, contentID, filename); err != nil {
			t.Fatal(err)
		}
	}
	entryID := uuid.New()
	if _, err := catalog.SQL.ExecContext(ctx, `
		INSERT INTO repository_entries (
			entry_id, repository_id, path, path_key, parent_key, kind, size, mtime_ns,
			stat_checked_ns, state, content_id, asset_id, revision, updated_at
		) VALUES (?, ?, ?, lower(?), '', 'file', ?, 1, 1, 'present', ?, ?, 1, 1)
	`, entryID, repositoryID, filename, filename, fileSize, contentID, assetID); err != nil {
		t.Fatal(err)
	}
	return entryID
}

func assertStorageCount(t *testing.T, database *sql.DB, query string, want int, args ...any) {
	t.Helper()
	var got int
	if err := database.QueryRow(query, args...).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("count for %q = %d, want %d", query, got, want)
	}
}

func TestRemoveRepositoryHonorsContextWhileWaitingForLifecycleLeases(t *testing.T) {
	_, manager := newCatalogRepositoryManager(t)
	ctx := context.Background()
	initializeDefaultStorageForTest(t, manager, filepath.Join(t.TempDir(), "default"))
	storageLocation, err := manager.queries.GetDefaultStorageLocation(ctx)
	if err != nil {
		t.Fatal(err)
	}
	created, err := manager.CreateRepository(ctx, CreateRepositorySpec{
		RequestID: "remove-context-create", Actor: "test", Name: "Context Archive",
		DirectoryName: "context-archive", Role: storagestate.RepoRoleRegular, StorageLocationID: storageLocation.StorageLocationID.String(),
	})
	if err != nil {
		t.Fatal(err)
	}

	repositoryFS, err := manager.files.OpenContext(context.Background(), *created.Repository)
	if err != nil {
		t.Fatal(err)
	}
	cancelContext, cancel := context.WithCancel(ctx)
	cancel()
	_, err = manager.RemoveRepository(cancelContext, created.Repository.RepoID.String())
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("remove with cancelled context = %v, want context.Canceled", err)
	}
	if err := repositoryFS.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.queries.BeginRepositoryActivity(ctx, repo.BeginRepositoryActivityParams{
		RepoID: created.Repository.RepoID, Activity: storagestate.RepositoryActivityScanning,
		UpdatedAt: dbtypes.NewTimestamp(time.Now().UTC()),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.RemoveRepository(ctx, created.Repository.RepoID.String()); !errors.Is(err, ErrRepositoryBusy) {
		t.Fatalf("remove during running worker = %v, want ErrRepositoryBusy", err)
	}
	if _, err := manager.queries.FinishRepositoryActivity(ctx, repo.FinishRepositoryActivityParams{
		RepoID: created.Repository.RepoID, Activity: storagestate.RepositoryActivityScanning,
		UpdatedAt: dbtypes.NewTimestamp(time.Now().UTC()),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.queries.GetRepository(ctx, created.Repository.RepoID); err != nil {
		t.Fatalf("repository changed after cancelled removal: %v", err)
	}

	detachedDuringRootMutation, err := manager.CreateRepository(ctx, CreateRepositorySpec{
		RequestID: "remove-storageLocation-mutation-create", Actor: "test", Name: "Root Mutation Archive",
		DirectoryName: "storageLocation-mutation-archive", Role: storagestate.RepoRoleRegular, StorageLocationID: storageLocation.StorageLocationID.String(),
	})
	if err != nil {
		t.Fatal(err)
	}
	rootRelease, err := manager.files.AccessCoordinator().AcquireStorageLocationLifecycleContext(ctx, storageLocation.StorageLocationID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := manager.RemoveRepository(ctx, detachedDuringRootMutation.Repository.RepoID.String(), LifecycleRequest{
		RequestID: "remove-during-storageLocation-mutation", Actor: "test",
	}); err != nil {
		rootRelease()
		t.Fatalf("detach blocked by Storage Location mutation lease: %v", err)
	}
	rootRelease()
	if _, err := manager.queries.GetRepository(ctx, detachedDuringRootMutation.Repository.RepoID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("repository still registered after detach during storageLocation mutation: %v", err)
	}
}
