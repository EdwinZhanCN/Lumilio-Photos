package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"net/http"
	_ "net/http/pprof"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"server/config"
	"server/docs" // Import docs for swaggo
	"server/internal/agent/core"
	"server/internal/agent/pins"
	"server/internal/agent/ref"
	"server/internal/agent/tools"
	"server/internal/api"
	"server/internal/api/assetbrowse"
	"server/internal/api/assetmedia"
	assetsapi "server/internal/api/assets"
	authapi "server/internal/api/auth"
	"server/internal/api/handler"
	"server/internal/api/httporigin"
	peopleapi "server/internal/api/people"
	searchapi "server/internal/api/search"
	"server/internal/api/servertransport"
	sharingapi "server/internal/api/sharing"
	stacksapi "server/internal/api/stacks"
	systemapi "server/internal/api/system"
	uploadsapi "server/internal/api/uploads"
	"server/internal/assets"
	"server/internal/assets/albums"
	"server/internal/assets/stats"
	"server/internal/auth"
	"server/internal/catalog"
	dbbackup "server/internal/catalog/backup"
	"server/internal/catalog/catalogtx"
	"server/internal/catalog/dbtypes"
	"server/internal/catalog/repo"
	"server/internal/duplicates"
	"server/internal/event"
	"server/internal/foundation/logging"
	"server/internal/foundation/settings"
	"server/internal/foundation/version"
	"server/internal/ingest/cloud"
	"server/internal/ingest/commit"
	"server/internal/ingest/processors"
	"server/internal/ingest/queue"
	"server/internal/ingest/sourcing"
	"server/internal/ingest/upload"
	"server/internal/lumen"
	"server/internal/media/imaging"
	"server/internal/music"
	"server/internal/people"
	"server/internal/places"
	"server/internal/search/bleveocr"
	"server/internal/search/indexing"
	"server/internal/sharing"
	"server/internal/species"
	"server/internal/stacks"
	"server/internal/storage"
	"server/internal/storage/access"
	"server/internal/storage/artifact"
	"server/internal/storage/assetsidecar"
	"server/internal/storage/layout"
	"server/internal/storage/locations"
	"server/internal/storage/recovery"
	"server/internal/storage/scan"
	"server/internal/storage/trash"
	"server/internal/system"
	"server/internal/work/execution"

	"github.com/google/uuid"
	"github.com/riverqueue/river"
	swaggerFiles "github.com/swaggo/files"
	ginSwagger "github.com/swaggo/gin-swagger"
	"go.uber.org/zap"
)

// Each subsystem owns an independent shutdown budget. In particular, time used
// by HTTP draining never reduces River's opportunity to relinquish SQLite.
const (
	shutdownTimeout  = 10 * time.Second
	queueStopTimeout = 10 * time.Second
	queueKillTimeout = 10 * time.Second
)

var errSQLiteOwnershipRetained = errors.New("SQLite ownership was not relinquished")

// OperatorControls are explicit, single-run host controls. They do not modify
// AppConfig and are never read from the environment inside the application.
type OperatorControls struct {
	PprofAddr                    string
	AgentAuditLogPath            string
	AgentRefUserHotBudgetBytes   int64
	AgentRefGlobalHotBudgetBytes int64
	BreakGlass                   bool
	BreakGlassUsername           string
	// RepositoryManagerReady exposes the in-process repository control plane to
	// the Desktop host. Standalone leaves it nil; no HTTP path or secret is
	// created by this hook.
	RepositoryManagerReady func(RepositoryControl)
	// RuntimeReady is called once, after the listener, migrations, and core
	// workers are available. Desktop uses this typed handoff instead of probing
	// its own loopback listener to establish generation ownership.
	RuntimeReady func(RuntimeInfo)
	// ChangeWatchBackend supplies the recursive filesystem hints the scan
	// watcher turns into scan requests. Nil uses the native syncthing/notify
	// watcher. A host or test without a usable native watcher installs its
	// own; hints only shorten latency, and the periodic full scan stays the
	// authority whatever backend is installed.
	ChangeWatchBackend scan.ChangeWatchBackend
	// catalogOpened hands the opened catalog to an in-package test; hosts
	// cannot set it.
	catalogOpened func(*catalog.DB)
}

// RuntimeInfo describes the listener published by one server generation. It
// intentionally contains no mutable server handles; RepositoryManagerReady is
// the separate handoff for the in-process storage control plane.
type RuntimeInfo struct {
	Listen     string
	ProductURL string
}

// Run boots the API server from an already-resolved configuration and blocks
// until ctx is cancelled (e.g. SIGINT/SIGTERM for the CLI, or the desktop
// supervisor cancelling on app quit), then performs a graceful shutdown. It
// returns a non-nil error only on a fatal startup failure or an unexpected
// server error; a clean shutdown returns nil.
func Run(ctx context.Context, appConfig config.AppConfig, controls OperatorControls) error {
	if !appConfig.LoadedFromManifest() {
		return errors.New("app config was not produced by the strict manifest loader")
	}
	dbConfig := appConfig.DatabaseConfig
	originPolicy, err := httporigin.New(appConfig.ServerConfig, appConfig.Auth.Passkey)
	if err != nil {
		return fmt.Errorf("initialize origin policy: %w", err)
	}

	pprofHost, err := startPprofHost(strings.TrimSpace(controls.PprofAddr))
	if err != nil {
		return err
	}
	if pprofHost != nil {
		defer func() {
			shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
			defer cancel()
			_ = pprofHost.shutdown(shutdownCtx)
		}()
	}

	// govips owns process-global libvips state and cannot be restarted after a
	// shutdown. Keep it alive across in-process SQLite restore generations and
	// repeated embedded Run calls; process exit releases the native runtime.
	if err := imaging.StartVips(); err != nil {
		return fmt.Errorf("initialize libvips: %w", err)
	}

	forceOCRRebuild := false
	for {
		if _, err := dbbackup.ApplyPendingRestore(context.WithoutCancel(ctx), dbConfig.Path, nil); err != nil {
			_ = dbbackup.FailPendingRestoreOperation(
				dbConfig.Path,
				"restore_install_failed",
				"Restore could not be installed. Review server logs and restart to retry.",
			)
			return fmt.Errorf("apply pending SQLite restore: %w", err)
		}
		appliedRestore := dbbackup.HasAppliedRestore(dbConfig.Path)

		generationCtx, cancelGeneration := context.WithCancel(ctx)
		var restartRequested atomic.Bool
		requestRestart := func() {
			restartRequested.Store(true)
			cancelGeneration()
		}
		err := run(
			generationCtx,
			appConfig,
			dbConfig,
			originPolicy,
			controls,
			requestRestart,
			appliedRestore || forceOCRRebuild,
		)
		forceOCRRebuild = false
		cancelGeneration()
		if err != nil {
			if dbbackup.HasAppliedRestore(dbConfig.Path) && !errors.Is(err, errSQLiteOwnershipRetained) {
				rollbackCtx, rollbackCancel := context.WithTimeout(context.Background(), shutdownTimeout)
				rollbackErr := dbbackup.RollbackPendingRestoreWithCause(
					rollbackCtx,
					dbConfig.Path,
					nil,
					"restore_runtime_failed",
					"The restored database did not pass runtime verification. The previous database was restored.",
				)
				rollbackCancel()
				if rollbackErr != nil {
					_ = dbbackup.FailPendingRestoreOperation(
						dbConfig.Path,
						"restore_rollback_failed",
						"Restore failed and automatic rollback could not be completed. Review server logs before restarting.",
					)
					return errors.Join(err, fmt.Errorf("rollback failed SQLite restore: %w", rollbackErr))
				}
				if ctx.Err() == nil {
					forceOCRRebuild = true
					continue
				}
			}
			return err
		}
		if restartRequested.Load() && ctx.Err() == nil {
			continue
		}
		return nil
	}
}

func run(
	ctx context.Context,
	appConfig config.AppConfig,
	dbConfig config.DatabaseConfig,
	originPolicy *httporigin.Policy,
	controls OperatorControls,
	requestRestart func(),
	forceOCRRebuild bool,
) (runErr error) {
	agentRefUserBudget := controls.AgentRefUserHotBudgetBytes
	if agentRefUserBudget <= 0 {
		agentRefUserBudget = ref.DefaultUserHotBudget
	}
	agentRefGlobalBudget := controls.AgentRefGlobalHotBudgetBytes
	if agentRefGlobalBudget <= 0 {
		agentRefGlobalBudget = ref.DefaultGlobalHotBudget
	}
	if agentRefGlobalBudget < agentRefUserBudget {
		return errors.New("global Agent ref hot-memory budget must be greater than or equal to the per-user budget")
	}

	logRuntime, err := logging.NewLogger(logging.Config{
		Level:         appConfig.LoggingConfig.Level,
		LogDir:        appConfig.LoggingConfig.LogDir,
		ConsoleFormat: appConfig.LoggingConfig.ConsoleFormat,
		FileFormat:    appConfig.LoggingConfig.FileFormat,
		Development:   strings.EqualFold(appConfig.Environment, "development"),
	})
	if err != nil {
		return fmt.Errorf("initialize logger: %w", err)
	}
	defer logRuntime.Close()
	restoreStdLog := logging.RedirectStandardLog(logRuntime.Named("stdlib"))
	defer restoreStdLog()

	appLogger := logRuntime.Named("app")
	securityLogger := logRuntime.Security()
	lumenLogger := logRuntime.Named("lumen")
	repositoryLogger := logRuntime.Named("repository")
	processorLogger := logRuntime.Named("processor")
	indexingLogger := logRuntime.Named("indexing")
	observationLogger := logRuntime.Named("repository_observation")
	repoAuditProvider := logging.NewRepositoryAuditProvider(logRuntime.Named("repo_audit"), layout.LogsDir().String(), appConfig.LoggingConfig.RepositoryAuditVerbose)
	defer func() {
		if err := repoAuditProvider.Close(); err != nil {
			appLogger.Warn("failed to close repository audit logs", zap.Error(err))
		}
	}()

	appLogger.Info("starting Lumilio Photos API",
		zap.String("operation", "server.start"),
		zap.String("db_path", dbConfig.Path),
		zap.String("config_path", appConfig.ManifestPath),
		zap.Int("config_schema_version", appConfig.SchemaVersion),
		zap.String("config_sha256", appConfig.ManifestSHA256),
	)

	// Derive a cancelable context from the caller's so shutdown can be triggered
	// both externally (ctx cancelled) and internally (defer cancel on return).
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	// Ensure the default media storageLocation and explicitly separate private cloud/backup
	// directories exist before any service reads them.
	if err := storage.EnsureRootLayout(appConfig.StorageConfig); err != nil {
		return fmt.Errorf("ensure storage layout: %w", err)
	}

	catalogScheduleWake := queue.NewSchedulerWake()
	database, err := catalog.Open(ctx, dbConfig, catalog.WithTransactionObserver(catalogScheduleWake))
	if err != nil {
		return fmt.Errorf("open SQLite database: %w", err)
	}
	if controls.catalogOpened != nil {
		controls.catalogOpened(database)
	}
	databaseCloseAllowed := true
	defer func() {
		if !databaseCloseAllowed {
			runErr = errors.Join(
				runErr,
				fmt.Errorf("%w: database left open and restore swap blocked", errSQLiteOwnershipRetained),
			)
			return
		}
		closeCtx, closeCancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer closeCancel()
		if err := database.Close(closeCtx); err != nil {
			appLogger.Warn("SQLite close maintenance failed", zap.Error(err))
			runErr = errors.Join(
				runErr,
				fmt.Errorf("%w: close SQLite database: %v", errSQLiteOwnershipRetained, err),
			)
		}
	}()

	// An empty catalog gets the baseline and every forward step. An older
	// catalog (including one just installed by a restore) is snapshotted into
	// a protected pre-upgrade backup first; pre-release and newer catalogs were
	// already rejected by db.Open.
	preUpgradeBackup := func(ctx context.Context, source *catalogtx.Reader, from, to int) (string, error) {
		snapshot, err := dbbackup.CreateSnapshot(
			ctx,
			source,
			appConfig.StorageConfig.BackupsDir(),
			dbbackup.PreUpgradePrefix,
			dbbackup.SnapshotMetadata{AppVersion: version.Version, ConfigSchemaVersion: appConfig.SchemaVersion},
			appLogger.Named("db_backup").Sugar().Infof,
		)
		return snapshot.Path, err
	}
	if err := database.MigrateCatalog(ctx, preUpgradeBackup); err != nil {
		appLogger.Error("failed to run migrations automatically",
			zap.String("operation", "database.migrate"),
			zap.Error(err),
		)
		return fmt.Errorf("run database migrations: %w", err)
	}
	queueDatabase, quarantinedQueuePath, err := catalog.OpenQueueWithRecovery(ctx, dbConfig)
	if err != nil {
		return fmt.Errorf("open SQLite queue database: %w", err)
	}
	if quarantinedQueuePath != "" {
		appLogger.Warn("rebuilt corrupt SQLite queue database", zap.String("quarantined_path", quarantinedQueuePath))
	}
	queueDatabaseCloseAllowed := true
	// The ownership lock is released only after the queue closes: while a
	// River drain failed and workers may still run, it stays held, so a
	// restart in this process cannot requeue their jobs.
	releaseQueueOwnership := func() {}
	defer func() {
		if !queueDatabaseCloseAllowed {
			return
		}
		defer releaseQueueOwnership()
		closeCtx, closeCancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer closeCancel()
		if err := queueDatabase.Close(closeCtx); err != nil {
			appLogger.Warn("SQLite queue close maintenance failed", zap.Error(err))
			runErr = errors.Join(runErr, fmt.Errorf("close SQLite queue database: %w", err))
		}
	}()
	// The ownership lock makes the startup requeue safe: no other process
	// can be running the jobs it finds running.
	release, queueOwned, err := claimQueueOwnership(ctx, queueDatabase, appLogger)
	if err != nil {
		return err
	}
	releaseQueueOwnership = release
	if err := queueDatabase.Migrate(ctx); err != nil {
		return fmt.Errorf("run SQLite queue migrations: %w", err)
	}
	if queueOwned {
		if err := requeueOrphanedJobs(ctx, queueDatabase, appLogger); err != nil {
			return fmt.Errorf("requeue orphaned River jobs: %w", err)
		}
	}
	queries := database.Queries
	ocrIndex, err := bleveocr.Open(
		ctx,
		database.Path,
		queries,
		forceOCRRebuild,
		appLogger.Named("ocr_index"),
	)
	if err != nil {
		return fmt.Errorf("initialize OCR Bleve index: %w", err)
	}
	defer func() {
		if err := ocrIndex.Close(); err != nil {
			runErr = errors.Join(runErr, err)
		}
	}()
	ocrIndexWriter := bleveocr.NewWriter(database.Writer, queries, ocrIndex)

	// Execution budget, macro workers lane width, and process-global tool session
	// derived strictly from the runtime manifest.
	budget := execution.Budget{
		CPU:          int64(appConfig.Execution.CPU),
		DiskIO:       int64(appConfig.Execution.DiskIO),
		ImageCodec:   int64(appConfig.Execution.ImageCodec),
		VideoCodec:   int64(appConfig.Execution.VideoCodec),
		Inference:    int64(appConfig.Execution.Inference),
		MemoryBytes:  appConfig.Execution.MemoryMiB << 20,
		MacroWorkers: appConfig.Execution.MacroWorkers,
		MaxWaiting:   appConfig.Execution.MaxWaiting,
		ToolSession: execution.ToolSession{
			Threads:        appConfig.Execution.FFmpegThreads,
			SoftwarePreset: appConfig.Execution.FFmpegSoftwarePreset,
			HardwareAccel:  appConfig.Transcode.HardwareAccel,
		},
	}
	resolvedAccel := processors.ResolveHardwareAccel(budget.ToolSession.HardwareAccel)
	budget.ToolSession.HardwareAccel = resolvedAccel
	appLogger.Info("resolved execution tool session", zap.String("hardware_accel", resolvedAccel), zap.Int("ffmpeg_threads", budget.ToolSession.Threads))

	// Construct the closed River worker set and QueueDB adapter early. Catalog
	// desired state remains recoverable while the domain services and commit
	// capabilities are assembled below.
	workers := river.NewWorkers()
	queueClient, err := queue.New(queueDatabase.RiverDriver(), workers, logRuntime.RiverLogger(), budget.DerivedMacroWorkers(), catalogScheduleWake.Notify)
	if err != nil {
		return fmt.Errorf("initialize queue: %w", err)
	}
	settingsService := system.NewSettingsService(
		queries,
		settings.Default(appConfig.Environment),
		appConfig.Auth.SecretKeyFile,
		database.Writer,
	)
	if err := settingsService.EnsureInitialized(ctx); err != nil {
		return fmt.Errorf("initialize system settings: %w", err)
	}

	// Single source of truth for first-run bootstrap progress. Reconcile at boot
	// so the cached phase reflects the current gates.
	bootstrapService := system.NewBootstrapServiceWithReader(queries, database.ReaderQueries)
	if phase, err := bootstrapService.Reconcile(ctx); err != nil {
		appLogger.Warn("failed to reconcile bootstrap phase", zap.Error(err))
	} else {
		appLogger.Info("bootstrap phase", zap.String("operation", "bootstrap.reconcile"), zap.String("phase", phase))
	}

	currentMLConfig, err := settingsService.GetMLConfig(ctx)
	if err != nil {
		return fmt.Errorf("load ML settings: %w", err)
	}
	if currentMLConfig.HasRuntimeDemand() {
		appLogger.Info("ML task processing enabled",
			zap.String("operation", "settings.ml"),
			zap.Bool("semantic_enabled", currentMLConfig.SemanticEnabled),
			zap.Bool("video_semantic_enabled", currentMLConfig.VideoSemanticEnabled),
			zap.Bool("bioclip_enabled", currentMLConfig.BioCLIPEnabled),
			zap.Bool("ocr_enabled", currentMLConfig.OCREnabled),
			zap.Bool("face_enabled", currentMLConfig.FaceEnabled),
		)
	}

	// Initialize new repository-based storage system
	repositoryAccess := access.NewRepositoryAccessCoordinator()
	repositoryFiles := storage.NewRepositoryFSFactory(repositoryAccess, queries)
	repoManager, err := storage.NewRepositoryManager(database.Writer, database.Reader, queries, database.ReaderQueries, repositoryLogger, repoAuditProvider, repositoryFiles)
	if err != nil {
		return fmt.Errorf("initialize repository manager: %w", err)
	}
	// Claim every currently reachable portable identity before lifecycle/host
	// recovery or reconciliation can inspect and mutate its filesystem state.
	releaseStorageOwnership, err := repoManager.AcquireRuntimeStorageOwnership(ctx)
	if err != nil {
		return fmt.Errorf("claim portable storage ownership: %w", err)
	}
	defer releaseStorageOwnership()
	if err := repoManager.RecoverLifecycleOperations(ctx); err != nil {
		return fmt.Errorf("recover storage lifecycle operations: %w", err)
	}
	if err := repoManager.RecoverHostActions(ctx); err != nil {
		return fmt.Errorf("recover native host actions: %w", err)
	}
	defaultStorage, err := ensureDefaultStorageForRuntime(ctx, repoManager, appConfig.StorageConfig.Path)
	if err != nil {
		return err
	}
	if defaultStorage.Degraded {
		// Restricted recovery runtime: the catalog is usable, HTTP starts, and
		// the authenticated setup or Storage journey names the way out. No
		// marker is provisioned or replaced here.
		appLogger.Warn("default Storage Location requires recovery; continuing in degraded mode",
			zap.String("operation", "storage_location.recovery_required"),
			zap.String("reason", defaultStorage.Reason),
			zap.Bool("registered", defaultStorage.Location != nil),
			zap.String("path", appConfig.StorageConfig.Path))
	} else {
		appLogger.Info("default storage location initialized",
			zap.String("operation", "storage_location.init"),
			zap.String("path", defaultStorage.Location.Path),
		)
	}
	stagingManager := storage.NewStagingManager(repositoryFiles)
	appLogger.Info("repository storage system initialized", zap.String("operation", "repository.init"))

	// Drives get unplugged, remounted, and replaced while the server is down.
	// Re-check every repository's recorded path before anything schedules work
	// against it. Unreachable repositories become offline rather than failing
	// mid-scan.
	if err := repoManager.ReconcileStorageLocations(ctx); err != nil {
		appLogger.Warn("failed to reconcile Storage Locations", zap.Error(err))
	}
	if err := repoManager.ReconcileAll(ctx); err != nil {
		appLogger.Warn("failed to reconcile repositories", zap.Error(err))
	}
	startStorageReconciler(ctx, repoManager, time.Minute, appLogger)
	if err := repoManager.ReconcileRepositoryCapacity(ctx); err != nil {
		appLogger.Warn("failed to reconcile repository capacity", zap.Error(err))
	}
	go monitorRepositoryCapacity(ctx, repoManager, appLogger.Named("storage_capacity"))
	eventService := event.NewService(database.Writer, database.Reader)
	faceService := people.New(queries, repositoryFiles, database.Writer)

	lumenService, embeddingService, classifierService, err := initMLServices(ctx, appConfig, database.Writer, database.Reader, queries, appLogger, lumenLogger)
	if err != nil {
		return fmt.Errorf("initialize ML services: %w", err)
	}

	defer func() {
		if lumenService != nil {
			if err := lumenService.Close(); err != nil {
				lumenLogger.Warn("failed to close lumen service", zap.String("operation", "lumen.close"), zap.Error(err))
			}
		}
	}()

	assetService, err := assets.New(
		queries,
		database.Writer,
		database.ReaderQueries,
		database.Reader,
		lumenService,
		embeddingService,
		ocrIndex,
		appLogger.Named("asset_service"),
	)
	if err != nil {
		return fmt.Errorf("initialize asset service: %w", err)
	}
	locationService := places.New(queries, database.Writer, database.Reader)
	speciesReferenceService := species.NewReferenceService()
	indexingService := indexing.New(queries, settingsService, lumenService, database.Writer, database.Reader, indexingLogger, repoAuditProvider, repositoryFiles)
	stackService := stacks.New(queries, database.Writer, database.Reader, appLogger.Named("stack"), repoAuditProvider)
	duplicateService := duplicates.New(queries, database.Writer, appLogger.Named("duplicate"), assetService)
	authService, err := auth.New(
		queries,
		database.ReaderQueries,
		database.Writer,
		appConfig.Auth,
		appLogger.Named("auth"),
		securityLogger,
	)
	if err != nil {
		return fmt.Errorf("initialize auth service: %w", err)
	}
	authRateLimiter, err := authapi.NewRateLimiter(appConfig.Auth.RateLimit, securityLogger)
	if err != nil {
		return fmt.Errorf("initialize auth rate limiter: %w", err)
	}
	musicService := music.New(queries, database.ReaderQueries, database.Writer)
	go func() {
		if err := musicService.BackfillAll(ctx, 500); err != nil {
			appLogger.Warn("music catalog backfill failed", zap.String("operation", "music.backfill"), zap.Error(err))
		}
	}()
	userService := auth.NewUserService(queries, database.Writer)

	// Break-glass recovery is an explicit single-run host control, separate from
	// immutable AppConfig.
	runBreakGlassIfRequested(ctx, userService, controls.BreakGlass, controls.BreakGlassUsername, securityLogger)

	// Initialize Agent Service. The ref store is shared between the agent
	// tool chain and the hydration API handler; its janitor bounds memory
	// for abandoned sessions.
	authorizedLibraries := core.NewAuthorizedLibraryFactory(queries, assetService, database.Reader)
	refStore := ref.NewPersistentStore(
		queries,
		authorizedLibraries,
		ref.DefaultTTL,
		ref.DefaultMaxRefsPerScope,
		agentRefUserBudget,
		agentRefGlobalBudget,
	)
	go refStore.RunJanitor(ctx, 10*time.Minute)
	conversations := core.NewConversationStore(core.DefaultConversationTTL)
	go conversations.RunJanitor(ctx, 10*time.Minute)
	agentService := core.NewAgentService(queries, database.Writer, settingsService, refStore, authorizedLibraries, conversations, controls.AgentAuditLogPath, musicService)
	agentPins := pins.NewService(queries, refStore, authorizedLibraries)
	appLogger.Info("agent service initialized", zap.String("operation", "agent.init"))

	// Share links reuse the same asset-set-source query path pins use
	// (resolveSourceAssetIDs -> assets.Service.QueryAssets / agentPins.AssetIDs),
	// so it's constructed here once both dependencies exist.
	shareLinkService, err := sharing.New(queries, assetService, agentPins, appConfig.Auth.SecretKeyFile)
	if err != nil {
		return fmt.Errorf("initialize share link service: %w", err)
	}

	// Register agent tools
	tools.RegisterAll()
	appLogger.Info("agent tools registered", zap.String("operation", "agent.tools"))

	artifactCleaner, err := artifact.NewCleaner(database, repositoryFiles, 24*time.Hour)
	if err != nil {
		return fmt.Errorf("initialize artifact cleaner: %w", err)
	}
	go artifactCleaner.Run(ctx, 6*time.Hour, func(err error) {
		appLogger.Warn("artifact cleanup failed", zap.Error(err))
	})

	governor, err := budget.Governor()
	if err != nil {
		return fmt.Errorf("initialize execution governor: %w", err)
	}
	executionEngine := execution.NewEngine(governor)
	commitCoordinator, err := commit.New(database.Writer, commit.Config{Capacity: 256, MaxBatch: 32, OldestWait: 10 * time.Millisecond}, commit.CatalogDependencies{
		Face: faceService, Event: eventService, Location: locationService,
		Indexing: indexingService,
	})
	if err != nil {
		return fmt.Errorf("initialize commit coordinator: %w", err)
	}
	commitCoordinator.Start()
	go monitorSQLiteWriter(
		ctx,
		database,
		queueDatabase,
		commitCoordinator,
		governor,
		appConfig.LoggingConfig.LogDir,
		appLogger.Named("runtime_diagnostics"),
	)
	sourceMaterializer := sourcing.NewSourceMaterializer(
		database.ReaderQueries,
		sourcing.NewCoordinatorStagingJournal(commitCoordinator),
		stagingManager,
		processorLogger,
		repoAuditProvider,
		repositoryFiles,
	)
	sourceMaterializer.SetCapacityGuard(repoManager)
	assetProcessor := processors.NewAssetProcessor(
		database.ReaderQueries,
		database.Reader.Statements(),
		sourceMaterializer,
		settingsService,
		lumenService,
		appConfig.Transcode,
		appConfig.Tools,
		budget.ToolSession,
		processorLogger,
		repoAuditProvider,
		repositoryFiles,
	)
	defer func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		if err := commitCoordinator.Stop(stopCtx); err != nil {
			runErr = errors.Join(runErr, err)
		}
	}()
	// Upload/cloud staging and filesystem scans converge on the same scan
	// index binding, written through the commit coordinator.
	repositoryScanner, err := scan.New(database.ReaderQueries, commitCoordinator.ScanWriter(), repositoryFiles, scan.Config{
		Settle: time.Duration(appConfig.RepositoryScan.SettleSeconds) * time.Second,
		Activate: func(ctx context.Context, tx *sql.Tx, queries *repo.Queries, repositoryID, entryID, assetID, contentID uuid.UUID) error {
			return assets.ApplyAssetActivationTx(ctx, tx, queries, repositoryID, entryID, assetID, contentID)
		},
		Logger: appLogger.Named("scan"),
	})
	if err != nil {
		return fmt.Errorf("initialize repository scanner: %w", err)
	}
	sourceMaterializer.SetActivation(repositoryScanner.BindKnownContent)
	// Delete and Restore move files through the repository trash and commit
	// through the scanner. A move a crash interrupted is reconciled before
	// users act; one whose repository is offline waits for the next start.
	assetTrash, err := trash.New(database.ReaderQueries, commitCoordinator.ScanWriter(), repositoryFiles, repositoryScanner, appLogger.Named("trash"))
	if err != nil {
		return fmt.Errorf("initialize repository trash: %w", err)
	}
	if err := assetTrash.Recover(ctx); err != nil {
		appLogger.Warn("interrupted trash operations wait for their repositories", zap.Error(err))
	}
	// Private recovery adopts the inherited Trash (held) and reassociates
	// proven Studio records after a Repository is opened, copied, or adopted;
	// it runs with every Trash maintenance pass and after a scan completes.
	privateRecovery, err := recovery.New(database.ReaderQueries, commitCoordinator.ScanWriter(), repositoryFiles, repositoryScanner, assetTrash, appLogger.Named("recovery"))
	if err != nil {
		return fmt.Errorf("initialize private recovery: %w", err)
	}
	// Before anything writes to a repository again: repair missing layout
	// directories and quarantine what the last run left in work/.
	if err := privateRecovery.PrepareRepositories(ctx); err != nil {
		appLogger.Warn("some repositories wait for the next start to be prepared", zap.Error(err))
	}
	go runTrashMaintenanceLoop(ctx, assetTrash, privateRecovery,
		time.Duration(appConfig.RepositoryTrash.RetentionDays)*24*time.Hour, appLogger.Named("trash"))
	if err := assets.BindAssetTrash(assetService, assetTrash); err != nil {
		return err
	}
	assetLocationResolver := locations.NewResolver(database.ReaderQueries, repositoryFiles)
	assetProcessor.SetLocationResolver(assetLocationResolver)
	repoManager.SetInitialScanEnqueuer(func(ctx context.Context, repositoryID string) error {
		_, err := repositoryScanner.RequestScan(ctx, repositoryID, scan.TriggerManual, "storage_lifecycle")
		return err
	})
	if err := repoManager.RetryPendingInitialRepositoryScans(ctx); err != nil {
		return fmt.Errorf("resume pending initial repository scans: %w", err)
	}
	go runRepositoryVerifierLoop(ctx,
		jitteredTicks(ctx, time.Duration(appConfig.RepositoryScan.IntervalSeconds)*time.Second),
		repositoryScanner.RequestAllPeriodic, observationLogger)
	// Filesystem events only shorten latency; the periodic full scan above is
	// the authority when events are lost.
	go scan.NewWatcher(database.ReaderQueries, repositoryScanner, observationLogger,
		scan.WatchConfig{Backend: controls.ChangeWatchBackend}).Run(ctx)
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if retryErr := repoManager.RetryPendingInitialRepositoryScans(ctx); retryErr != nil {
					appLogger.Warn("failed to retry pending initial repository scans", zap.Error(retryErr))
				}
			}
		}
	}()
	if controls.RepositoryManagerReady != nil {
		controls.RepositoryManagerReady(newRepositoryControl(repoManager))
		defer controls.RepositoryManagerReady(nil)
	}
	// River carries only closed macro commands. Catalog desired/applied state and
	// the commit coordinator own product progress; each bounded runtime step
	// declares its own process-wide execution resources.
	macroRuntime := &pipelineRuntime{
		logger:         appLogger.Named("pipeline"),
		pipelineReader: database.Reader.Statements(),
		engine:         executionEngine, demand: budget.DemandCatalog(), commits: commitCoordinator, processor: assetProcessor,
		scanner:         repositoryScanner,
		recovery:        privateRecovery,
		eventProjection: eventService, locationProjection: locationService,
		ocrProjection: ocrIndexWriter, reindexProjection: indexingService,
		sidecarProjection: assetsidecar.NewDrainer(database.ReaderQueries, repositoryFiles, appLogger.Named("asset_sidecars")),
		enrichmentReader:  database.ReaderQueries, settings: settingsService,
		lumen: lumenService, classifier: classifierService, files: repositoryFiles,
	}
	if err := macroRuntime.register(workers); err != nil {
		return fmt.Errorf("register pipeline runtime: %w", err)
	}
	// Automatic database backups use their explicit private destination rather
	// than following any removable Storage Location. Policy
	// (enabled/interval/retention) is read from runtime settings on every tick,
	// so the periodic job below can stay a fixed hourly heartbeat.
	backupLogger := appLogger.Named("db_backup").Sugar()
	catalogInfo, err := catalog.InspectCatalog(ctx, database.Path)
	if err != nil {
		return fmt.Errorf("inspect SQLite catalog for backup runtime: %w", err)
	}
	snapshotMetadata := dbbackup.SnapshotMetadata{
		AppVersion:          version.Version,
		ConfigSchemaVersion: appConfig.SchemaVersion,
	}
	snapshotCompatibility := dbbackup.Compatibility{
		LibraryID:           catalogInfo.LibraryID,
		ConfigSchemaVersion: appConfig.SchemaVersion,
		SchemaVersion:       catalogInfo.SchemaVersion,
		MaxRiverMigration:   catalogInfo.RiverMigration,
	}
	backupScheduler := &dbbackup.Scheduler{
		// Online Backup holds one source connection while it copies the
		// catalog page-by-page. In WAL mode that work belongs on the
		// query-only reader pool; using the single writer connection here
		// would stall every application and River write for the duration of
		// a large backup.
		Source:   database.Reader,
		Dir:      appConfig.StorageConfig.BackupsDir(),
		Metadata: snapshotMetadata,
		Ready:    bootstrapService.IsReady,
		Settings: settingsService.GetBackupConfig,
		Logf:     func(format string, args ...any) { backupLogger.Infof(format, args...) },
	}
	backupRequestScheduler, err := queue.NewBackupScheduler(database.Writer, time.Hour)
	if err != nil {
		return fmt.Errorf("initialize catalog backup scheduler: %w", err)
	}
	if err := macroRuntime.registerBackup(workers, backupScheduler.Run); err != nil {
		return fmt.Errorf("register backup pipeline runtime: %w", err)
	}

	// Admin backup surface (list/trigger/download/delete/restore). Restore only
	// stages a validated snapshot here; the generation loop drains and closes
	// this runtime before replacing the active database.
	backupService := system.NewBackupService(system.BackupRuntime{
		ActivePath:     database.Path,
		Dir:            appConfig.StorageConfig.BackupsDir(),
		Metadata:       snapshotMetadata,
		Compatibility:  snapshotCompatibility,
		RequestRestart: requestRestart,
		Logf:           backupScheduler.Logf,
	}, database.Writer)

	// River's Start runs the client in a background goroutine until Stop is
	// called; it returns once startup completes. context.Background is used (not
	// the run context) so a shutdown signal triggers a graceful drain via Stop
	// rather than an abrupt cancellation of in-flight jobs.
	if err := queueClient.Start(context.Background()); err != nil {
		return fmt.Errorf("start queue client: %w", err)
	}
	catalogScheduler, err := queue.NewScheduler(database.Reader, database.Writer, database.ReaderQueries, queueClient, catalogScheduleWake.Signals(), 256, 30*time.Second)
	if err != nil {
		return fmt.Errorf("initialize catalog scheduler: %w", err)
	}
	if _, err := catalogScheduler.ScheduleOnce(ctx); err != nil {
		return fmt.Errorf("schedule catalog desired work: %w", err)
	}
	go catalogScheduler.Run(ctx)
	go func() {
		if err := backupRequestScheduler.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
			appLogger.Error("catalog backup scheduler stopped", zap.Error(err))
		}
	}()
	queueStopped := false
	defer func() {
		if queueStopped {
			return
		}
		if err := stopRiverQueue(queueClient, queueStopTimeout, queueKillTimeout); err != nil {
			// A failed River drain leaves workers potentially using the queue
			// database. Do not close that handle underneath them; preserving it
			// is the same ownership safety rule used for the catalog database.
			queueDatabaseCloseAllowed = false
			databaseCloseAllowed = false
			appLogger.Warn("queue client cleanup failed", zap.Error(err))
			runErr = errors.Join(runErr, fmt.Errorf("stop River during cleanup: %w", err))
			return
		}
		queueStopped = true
		databaseCloseAllowed = true
	}()
	appLogger.Info("queues initialized successfully", zap.String("operation", "queue.init"))
	if _, err := eventService.InitializeBackfill(ctx); err != nil {
		return fmt.Errorf("initialize Event backfill: %w", err)
	}

	// Initialize controllers with new storage system
	uploadService := upload.NewService(queries, database.ReaderQueries, database.Writer, repoManager, stagingManager, repositoryFiles)
	uploadService.StartCleanupTasks(ctx)
	authGuards := api.NewAuthGuards(authService)
	queueController := handler.NewQueueHandler(queueDatabase.Reader, database.Reader)
	queueController.SetRetryWriter(database.Writer)
	agentController := handler.NewAgentHandler(agentService, refStore, authorizedLibraries, agentPins, assetService)
	settingsController := handler.NewSettingsHandler(backupService)
	runtimeInfo := systemapi.NewRuntimeInfo(appConfig)
	// Initialize Cloud Sync service and handler
	cloudSyncService := cloud.NewCloudSyncService(queries, sourceMaterializer, stagingManager, repoManager, appConfig.Auth.SecretKeyFile, appConfig.StorageConfig.CloudDir(), appLogger.Named("cloud_sync"))
	// Reconcile import runs left "running"/"queued" by a previous crash/restart
	// so repositories are not stuck with an import that never finishes.
	if err := cloudSyncService.RecoverInterruptedRuns(ctx); err != nil {
		appLogger.Warn("failed to recover interrupted cloud import runs", zap.Error(err))
	}
	cloudController := handler.NewCloudHandler(cloudSyncService)
	repositoryScanController := handler.NewRepositoryScanHandler(repositoryScanner, repoManager)
	repositoryScanController.SetBootstrapService(bootstrapService)
	storageController := handler.NewStorageHandler(repoManager, database.ReaderQueries, repositoryScanner)
	storageController.SetRecovery(privateRecovery)
	hostActionController := handler.NewHostActionHandler(repoManager, controls.RepositoryManagerReady != nil)
	eventController := handler.NewEventHandler(eventService, database.Writer, database.Reader, shareLinkService)

	// Initialize Swagger docs
	docs.SwaggerInfo.Title = "Lumilio-Photos API"
	docs.SwaggerInfo.Description = "Photo management system API with asset upload, processing, and organization features"
	docs.SwaggerInfo.Version = "1.0"
	docs.SwaggerInfo.Host = ""
	docs.SwaggerInfo.BasePath = "/api/v1"

	// Set up the router: the remaining gin handlers and the Huma operations
	router := api.NewRouter(
		authGuards,
		queueController,
		agentController,
		settingsController,
		storageController,
		repositoryScanController,
		hostActionController,
		eventController,
		cloudController,
		handler.RequireLLMAgentEnabled(settingsService),
		handler.RequireAppInitialized(bootstrapService),
		originPolicy,
		appLogger.Named("http"),
		api.Operations{
			Auth: authapi.Deps{
				Service:         authService,
				Users:           userService,
				RateLimiter:     authRateLimiter,
				RefreshTokenTTL: appConfig.Auth.RefreshTokenTTL,
				OriginPolicy:    originPolicy,
				SecurityLog:     securityLogger,
			},
			System: systemapi.Deps{
				Settings:    settingsService,
				Setup:       system.NewSetupService(bootstrapService, repoManager, appConfig.StorageConfig.Path),
				Lumen:       lumenService,
				NativeHost:  controls.RepositoryManagerReady != nil,
				RuntimeInfo: runtimeInfo,
			},
			Places:  locationService,
			Species: speciesReferenceService,
			Music:   musicService,
			Sharing: sharingapi.Deps{
				Shares: shareLinkService,
				Assets: assetService,
				Files:  assetLocationResolver,
			},
			People: peopleapi.Deps{
				People:      faceService,
				Assets:      assetService,
				MediaTokens: authService,
				Files:       assetLocationResolver,
			},
			Stacks: stacksapi.Deps{
				Stacks: stackService,
				Assets: assetService,
			},
			Duplicates: duplicateService,
			Search: searchapi.Deps{
				Indexing:   indexingService,
				Classifier: classifierService,
			},
			Uploads: uploadsapi.Deps{Uploads: uploadService},
			Browse:  assetbrowse.Deps{Assets: assetService},
			Media: assetmedia.Deps{
				Assets:      assetService,
				MediaTokens: authService,
				Files:       assetLocationResolver,
			},
			Assets: assetsapi.Deps{
				Assets:             assetService,
				Albums:             albums.New(queries, database.Writer, settingsService, lumenService),
				Stats:              stats.New(queries),
				Reprocessor:        assets.NewReprocessor(database.Writer, assetLocationResolver, repoManager),
				Locations:          assetLocationResolver,
				Sidecars:           repoManager,
				TrashRetentionDays: appConfig.RepositoryTrash.RetentionDays,
			},
		},
	)

	// Add Swagger documentation endpoint
	router.GET("/swagger/*any", ginSwagger.WrapHandler(swaggerFiles.Handler))

	// Optionally serve the SPA bundle (desktop sets server.web_root; docker/web
	// leave it empty and serve the bundle from a separate static server).
	api.RegisterSPA(router, appConfig.ServerConfig.WebRoot)

	transport, err := servertransport.Start(
		ctx,
		appConfig.ServerConfig,
		router,
		appLogger.Named("transport"),
	)
	if err != nil {
		return fmt.Errorf("start server transport: %w", err)
	}
	runtimeInfo.SetCertificateProvider(func() systemapi.CertificateRuntimeInfo {
		status := transport.CertificateStatus()
		return systemapi.CertificateRuntimeInfo{
			Hostname:      status.Hostname,
			Status:        status.Status,
			ExpiresAt:     status.ExpiresAt,
			LastManagedAt: status.LastManagedAt,
		}
	})
	shutdownTransport := func() error {
		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer shutdownCancel()
		return transport.Shutdown(shutdownCtx)
	}

	if dbbackup.HasAppliedRestore(database.Path) {
		if _, err := settingsService.GetSystemSettings(ctx); err != nil {
			return errors.Join(
				fmt.Errorf("settings unreadable after SQLite restore: %w", err),
				shutdownTransport(),
			)
		}
		var users int
		if err := database.Reader.Statements().QueryRowContext(ctx, "SELECT COUNT(*) FROM users").Scan(&users); err != nil {
			return errors.Join(
				fmt.Errorf("users table unreadable after SQLite restore: %w", err),
				shutdownTransport(),
			)
		}
		if users == 0 {
			return errors.Join(errors.New("no users present after SQLite restore"), shutdownTransport())
		}
		if err := dbbackup.CompletePendingRestore(ctx, database.Path); err != nil {
			return errors.Join(
				fmt.Errorf("complete SQLite restore: %w", err),
				shutdownTransport(),
			)
		}
		appLogger.Info("restored SQLite runtime generation is healthy", zap.String("operation", "database.restore"))
	}
	if controls.RuntimeReady != nil {
		controls.RuntimeReady(RuntimeInfo{
			Listen:     appConfig.ServerConfig.Listen,
			ProductURL: productURL(appConfig.ServerConfig.Listen),
		})
	}

	appLogger.Info("server starting",
		zap.String("operation", "server.listen"),
		zap.String("listen", appConfig.ServerConfig.Listen),
		zap.String("origin_policy", "request-derived"),
		zap.String("tls_mode", string(appConfig.ServerConfig.TLS.Mode)),
		zap.Int("trusted_proxy_cidr_count", len(appConfig.ServerConfig.Proxy.TrustedCIDRs)),
		zap.String("acme_hostname", appConfig.ServerConfig.TLS.Hostname),
		zap.String("acme_storage_path", appConfig.ServerConfig.TLS.StoragePath),
	)

	// Serve in a goroutine so this function can block on ctx and drive a
	// graceful shutdown when it is cancelled.
	transportErr := make(chan error, 1)
	go func() {
		transportErr <- transport.Wait()
	}()

	select {
	case err := <-transportErr:
		if err != nil {
			return errors.Join(fmt.Errorf("server transport: %w", err), shutdownTransport())
		}
		return errors.Join(errors.New("server transport stopped unexpectedly"), shutdownTransport())
	case <-ctx.Done():
		appLogger.Info("shutdown signal received, draining", zap.String("operation", "server.shutdown"))
	}

	// HTTP and River have independent budgets. A subsystem that cannot prove it
	// has stopped blocks SQLite close and therefore blocks an in-process restore
	// swap; the process host may still choose to terminate normally.
	httpErr := shutdownTransport()
	if httpErr != nil {
		databaseCloseAllowed = false
		appLogger.Warn("http server shutdown error", zap.String("operation", "server.shutdown"), zap.Error(httpErr))
	}
	queueErr := stopRiverQueue(queueClient, queueStopTimeout, queueKillTimeout)
	if queueErr != nil {
		queueDatabaseCloseAllowed = false
		databaseCloseAllowed = false
		appLogger.Warn("queue client shutdown error", zap.String("operation", "queue.shutdown"), zap.Error(queueErr))
	} else {
		queueStopped = true
		queueDatabaseCloseAllowed = true
	}
	if httpErr != nil || queueErr != nil {
		return errors.Join(
			wrapOptionalError("drain HTTP server", httpErr),
			wrapOptionalError("stop River queue", queueErr),
		)
	}
	appLogger.Info("shutdown complete", zap.String("operation", "server.shutdown"))
	return nil
}

type defaultStorageRuntimeManager interface {
	EnsureDefaultStorageLocation(context.Context, string, ...storage.LifecycleRequest) (*repo.StorageLocation, error)
	ListStorageLocations(context.Context) ([]repo.StorageLocation, error)
}

// defaultStorageStartup is what startup learned about the Default Storage
// Location. Degraded means the runtime serves in restricted recovery mode:
// Location is the registered default when one exists (offline or with an
// invalid marker at its unchanged path) and nil when a fresh catalog found
// an unusable marker at storage.path and registered nothing.
type defaultStorageStartup struct {
	Location *repo.StorageLocation
	Degraded bool
	Reason   string
}

const (
	defaultStorageReasonOffline       = "default_storage_offline"
	defaultStorageReasonMarkerInvalid = "default_storage_marker_invalid"
)

// ensureDefaultStorageForRuntime splits the catalog-first startup: a usable
// catalog whose configured Default Storage Location cannot be used right now
// still serves, so setup or the Storage page can diagnose it or choose
// elsewhere; only a first run that cannot create its default at all, or a
// configured path that claims to be a move of an established default
// without proving its identity, stops the Server.
func ensureDefaultStorageForRuntime(ctx context.Context, manager defaultStorageRuntimeManager, path string) (defaultStorageStartup, error) {
	hostInstanceID, _ := os.Hostname()
	storageLocation, err := manager.EnsureDefaultStorageLocation(ctx, path, storage.LifecycleRequest{
		Actor: "server:config", HostInstanceID: hostInstanceID, ConfirmationType: "portable_identity_match",
	})
	if err == nil {
		return defaultStorageStartup{Location: storageLocation}, nil
	}
	offline := errors.Is(err, storage.ErrStorageLocationOffline)
	invalid := errors.Is(err, storage.ErrStorageLocationInvalid)
	if !offline && !invalid {
		return defaultStorageStartup{}, fmt.Errorf("%w: initialize default storage location: %v", ErrDefaultStorageUnavailable, err)
	}
	reason := defaultStorageReasonMarkerInvalid
	if offline {
		reason = defaultStorageReasonOffline
	}
	storageLocations, listErr := manager.ListStorageLocations(ctx)
	if listErr != nil {
		return defaultStorageStartup{}, fmt.Errorf("verify degraded default Storage Location: %w", listErr)
	}
	for i := range storageLocations {
		if storageLocations[i].Kind != dbtypes.StorageLocationKindDefault {
			continue
		}
		// A registered default failing at its unchanged configured path is a
		// recoverable offline/invalid-marker condition. A different configured
		// path is a migration attempt; failure to prove its portable identity
		// must fail startup so Desktop rolls the runtime intent back.
		registeredPath, registeredPathErr := storage.CanonicalizeRepositoryPath(storageLocations[i].Path)
		configuredPath, configuredPathErr := storage.CanonicalizeRepositoryPath(path)
		if registeredPathErr != nil || configuredPathErr != nil || registeredPath != configuredPath {
			return defaultStorageStartup{}, fmt.Errorf("%w: validate default storage location migration: %v", ErrDefaultStorageMigrationRejected, err)
		}
		return defaultStorageStartup{Location: &storageLocations[i], Degraded: true, Reason: reason}, nil
	}
	if invalid {
		// First run against a folder that already carries a marker this
		// build cannot adopt (corrupt, newer, or a Repository). Nothing is
		// provisioned over it; the catalog serves so setup can say so.
		return defaultStorageStartup{Degraded: true, Reason: reason}, nil
	}
	return defaultStorageStartup{}, fmt.Errorf("%w: initialize default storage location: %v", ErrDefaultStorageUnavailable, err)
}

func monitorRepositoryCapacity(ctx context.Context, manager *storage.DefaultRepositoryManager, logger *zap.Logger) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := manager.ReconcileRepositoryCapacity(ctx); err != nil && !errors.Is(err, context.Canceled) {
				logger.Warn("repository capacity monitor failed", zap.Error(err))
			}
		}
	}
}

const (
	sqliteCheckpointInterval  = 30 * time.Second
	sqliteTelemetryInterval   = 5 * time.Second
	sqliteCheckpointThreshold = int64(4 << 20)
	sqliteCheckpointTimeout   = 10 * time.Second
)

// monitorSQLiteWriter keeps checkpoint work off arbitrary foreground commits
// and reports database/sql queueing deltas for the process's single writer.
// It does no SQLite work while the WAL is below the threshold.
func monitorSQLiteWriter(
	ctx context.Context,
	database *catalog.DB,
	queueDatabase *catalog.QueueDB,
	commitCoordinator *commit.Coordinator,
	governor *execution.Governor,
	logDir string,
	logger *zap.Logger,
) {
	telemetryTicker := time.NewTicker(sqliteTelemetryInterval)
	defer telemetryTicker.Stop()
	checkpointTicker := time.NewTicker(sqliteCheckpointInterval)
	defer checkpointTicker.Stop()
	previous := database.WriterStats()
	previousQueue := queueDatabase.WriterStats()
	var checkpointedWAL catalog.WALState
	hasCheckpointedWAL := false
	var checkpointedQueueWAL catalog.WALState
	hasCheckpointedQueueWAL := false
	var lastCheckpoint *sqliteCheckpointObservation
	var lastQueueCheckpoint *sqliteCheckpointObservation
	started := time.Now()
	intervalStartedAt := started.UTC()

	publish := func() {
		intervalEndedAt := time.Now().UTC()
		interval, intervalErr := database.TransactionIntervalReport()
		diagnosticCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		catalogPipeline, catalogPipelineErr := readCatalogPipelineObservation(diagnosticCtx, database.Reader, intervalStartedAt, intervalEndedAt)
		var macroQueue macroQueueObservation
		var macroQueueErr error
		if queueDatabase != nil {
			macroQueue, macroQueueErr = readMacroQueueObservation(diagnosticCtx, queueDatabase.Reader, intervalStartedAt, intervalEndedAt)
		}
		cancel()
		current := database.WriterStats()
		waitCount := current.WaitCount - previous.WaitCount
		waitDuration := current.WaitDuration - previous.WaitDuration
		previous = current
		walState, walErr := database.InspectWAL()
		var queueStats sql.DBStats
		var queueTelemetry catalog.QueueTelemetrySnapshot
		var queueWAL catalog.WALState
		var queueWALErr error
		if queueDatabase != nil {
			queueTelemetry = queueDatabase.TelemetrySnapshot()
			queueStats = queueDatabase.WriterStats()
			queueWAL, queueWALErr = queueDatabase.InspectWAL()
		}
		queueWaitCount := queueStats.WaitCount - previousQueue.WaitCount
		queueWaitDuration := queueStats.WaitDuration - previousQueue.WaitDuration
		previousQueue = queueStats
		observation := sqliteRuntimeObservation{
			ObservedAt:              intervalEndedAt,
			RuntimeElapsed:          time.Since(started),
			Telemetry:               database.TelemetrySnapshot(),
			QueueTelemetry:          queueTelemetry,
			TelemetryInterval:       interval,
			IntervalStartedAt:       intervalStartedAt,
			WAL:                     walState,
			QueueWAL:                queueWAL,
			WriterWaitCount:         waitCount,
			WriterWaitDuration:      waitDuration,
			QueueWriterWaitCount:    queueWaitCount,
			QueueWriterWaitDuration: queueWaitDuration,
			LastCheckpoint:          lastCheckpoint,
			LastQueueCheckpoint:     lastQueueCheckpoint,
			CatalogPipeline:         catalogPipeline,
			MacroQueue:              macroQueue,
		}
		if commitCoordinator != nil {
			observation.CommitCoordinator = commitCoordinator.Snapshot()
		}
		if governor != nil {
			observation.ExecutionGovernor = governor.Snapshot()
		}
		if intervalErr == nil {
			intervalStartedAt = intervalEndedAt
		} else {
			observation.IntervalError = boundedDiagnosticError(intervalErr)
			logger.Warn("encode SQLite telemetry interval", zap.Error(intervalErr))
		}
		if walErr != nil {
			observation.WALError = boundedDiagnosticError(walErr)
		}
		if queueWALErr != nil {
			observation.QueueWALError = boundedDiagnosticError(queueWALErr)
		}
		if catalogPipelineErr != nil {
			observation.CatalogPipelineError = boundedDiagnosticError(catalogPipelineErr)
		}
		if macroQueueErr != nil {
			observation.MacroQueueError = boundedDiagnosticError(macroQueueErr)
		}
		if err := writeSQLiteRuntimeObservation(logDir, observation); err != nil {
			logger.Warn("publish SQLite runtime diagnostics", zap.Error(err))
		}
		if waitCount > 0 {
			logger.Warn("SQLite writer queueing observed",
				zap.Int64("wait_count_delta", waitCount),
				zap.Duration("wait_duration_delta", waitDuration),
				zap.Int64("wal_bytes", walState.SizeBytes),
			)
		}
		if queueWaitCount > 0 {
			logger.Warn("SQLite queue writer queueing observed",
				zap.Int64("wait_count_delta", queueWaitCount),
				zap.Duration("wait_duration_delta", queueWaitDuration),
				zap.Int64("wal_bytes", queueWAL.SizeBytes),
			)
		}
	}
	checkpointWAL := func(
		name string,
		inspect func() (catalog.WALState, error),
		passiveCheckpoint func(context.Context) (catalog.CheckpointResult, error),
		checkpointed *catalog.WALState,
		hasCheckpointed *bool,
		lastCheckpoint **sqliteCheckpointObservation,
	) {
		walState, err := inspect()
		if err != nil {
			logger.Warn("inspect SQLite writer runtime", zap.String("database", name), zap.Error(err))
			return
		}
		if walState.SizeBytes < sqliteCheckpointThreshold ||
			walStateAlreadyCheckpointed(walState, *checkpointed, *hasCheckpointed) {
			return
		}

		checkpointStarted := time.Now()
		checkpointCtx, cancel := context.WithTimeout(ctx, sqliteCheckpointTimeout)
		result, checkpointErr := passiveCheckpoint(checkpointCtx)
		cancel()
		*lastCheckpoint = &sqliteCheckpointObservation{
			ObservedAt: time.Now().UTC(),
			WALBefore:  walState,
			Result:     result,
			Duration:   time.Since(checkpointStarted),
		}
		if checkpointErr != nil {
			(*lastCheckpoint).Error = boundedDiagnosticError(checkpointErr)
			if !errors.Is(checkpointErr, context.Canceled) {
				logger.Warn("SQLite passive checkpoint failed",
					zap.String("database", name),
					zap.Int64("wal_bytes", walState.SizeBytes),
					zap.Error(checkpointErr),
				)
			}
			return
		}
		if result.Busy == 0 && result.Checkpointed == result.LogPages {
			// Record the pre-checkpoint file version. A writer that committed
			// before the checkpoint is included; one that commits afterwards
			// changes the WAL version and re-arms maintenance.
			*checkpointed = walState
			*hasCheckpointed = true
		}
		logger.Info("SQLite passive checkpoint complete",
			zap.String("database", name),
			zap.Int64("wal_bytes_before", walState.SizeBytes),
			zap.Int("busy", result.Busy),
			zap.Int("log_pages", result.LogPages),
			zap.Int("checkpointed_pages", result.Checkpointed),
			zap.Duration("duration", result.Duration),
		)
	}
	checkpoint := func() {
		checkpointWAL("catalog", database.InspectWAL, database.PassiveCheckpoint, &checkpointedWAL, &hasCheckpointedWAL, &lastCheckpoint)
		if queueDatabase != nil {
			checkpointWAL("queue", queueDatabase.InspectWAL, queueDatabase.PassiveCheckpoint, &checkpointedQueueWAL, &hasCheckpointedQueueWAL, &lastQueueCheckpoint)
		}
	}
	runSQLiteWriterMonitor(ctx, telemetryTicker.C, checkpointTicker.C, publish, checkpoint)
}

func runSQLiteWriterMonitor(
	ctx context.Context,
	telemetry <-chan time.Time,
	checkpoints <-chan time.Time,
	publish func(),
	checkpoint func(),
) {
	publish()
	for {
		select {
		case <-ctx.Done():
			return
		case <-telemetry:
			publish()
		case <-checkpoints:
			checkpoint()
			// The runtime file is latest-only. Publishing here can land within
			// milliseconds of the five-second telemetry turn and overwrite an
			// entire interval before an external sampler observes it. Keep one
			// publisher cadence; the next telemetry turn includes lastCheckpoint.
		}
	}
}

func walStateAlreadyCheckpointed(current, checkpointed catalog.WALState, hasCheckpointed bool) bool {
	return hasCheckpointed &&
		current.SizeBytes == checkpointed.SizeBytes &&
		current.ModifiedAt.Equal(checkpointed.ModifiedAt)
}

func productURL(listen string) string {
	listen = strings.TrimSpace(listen)
	if strings.HasPrefix(listen, ":") {
		listen = "127.0.0.1" + listen
	}
	if strings.HasPrefix(listen, "0.0.0.0:") {
		listen = "127.0.0.1:" + strings.TrimPrefix(listen, "0.0.0.0:")
	}
	return "http://" + listen
}

type riverStopper interface {
	Stop(context.Context) error
	StopAndCancel(context.Context) error
	Stopped() <-chan struct{}
}

func stopRiverQueue(client riverStopper, gracefulBudget, forcedBudget time.Duration) error {
	stopped := client.Stopped()
	gracefulCtx, gracefulCancel := context.WithTimeout(context.Background(), gracefulBudget)
	gracefulErr := client.Stop(gracefulCtx)
	if gracefulErr == nil {
		select {
		case <-stopped:
		case <-gracefulCtx.Done():
			gracefulErr = gracefulCtx.Err()
		}
	}
	gracefulCancel()
	if channelClosed(stopped) {
		return nil
	}
	if gracefulErr == nil {
		gracefulErr = errors.New("River Stop returned without closing Stopped")
	}

	forcedCtx, forcedCancel := context.WithTimeout(context.Background(), forcedBudget)
	forcedErr := client.StopAndCancel(forcedCtx)
	if forcedErr == nil {
		select {
		case <-stopped:
		case <-forcedCtx.Done():
			forcedErr = forcedCtx.Err()
		}
	}
	forcedCancel()
	if channelClosed(stopped) {
		return nil
	}
	if forcedErr == nil {
		forcedErr = errors.New("River StopAndCancel returned without closing Stopped")
	}
	return errors.Join(
		fmt.Errorf("graceful River drain: %w", gracefulErr),
		fmt.Errorf("forced River cancellation: %w", forcedErr),
	)
}

func channelClosed(channel <-chan struct{}) bool {
	select {
	case <-channel:
		return true
	default:
		return false
	}
}

func wrapOptionalError(operation string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s: %w", operation, err)
}

type pprofServerHost struct {
	server *http.Server
	done   chan error
}

func startPprofHost(addr string) (*pprofServerHost, error) {
	if addr == "" {
		return nil, nil
	}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("listen for pprof on %s: %w", addr, err)
	}
	server := &http.Server{
		Addr:              listener.Addr().String(),
		Handler:           http.DefaultServeMux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	host := &pprofServerHost{
		server: server,
		done:   make(chan error, 1),
	}
	go func() {
		host.done <- server.Serve(listener)
	}()
	return host, nil
}

func (host *pprofServerHost) shutdown(ctx context.Context) error {
	if host == nil {
		return nil
	}
	shutdownErr := host.server.Shutdown(ctx)
	if shutdownErr != nil {
		shutdownErr = errors.Join(shutdownErr, host.server.Close())
	}
	select {
	case serveErr := <-host.done:
		if errors.Is(serveErr, http.ErrServerClosed) {
			serveErr = nil
		}
		return errors.Join(shutdownErr, serveErr)
	case <-ctx.Done():
		return errors.Join(shutdownErr, ctx.Err())
	}
}

func initMLServices(
	ctx context.Context,
	appConfig config.AppConfig,
	writer *catalogtx.Writer,
	reader *catalogtx.Reader,
	queries *repo.Queries,
	appLogger *zap.Logger,
	lumenLogger *zap.Logger,
) (lumen.Service, indexing.EmbeddingService, indexing.ClassifierService, error) {
	appLogger.Info("initializing ML services", zap.String("operation", "ml.init"))

	lumenService, err := lumen.NewFromAppConfig(appConfig.Lumen, lumenLogger)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("configure lumen service: %w", err)
	}

	err = lumenService.Start(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	appLogger.Info("lumen service initialized",
		zap.String("operation", "ml.init"),
		zap.Bool("enabled", appConfig.Lumen.Enabled()),
	)

	embeddingService := indexing.NewEmbeddingService(queries, writer, reader)
	aiTagService := indexing.NewAIGeneratedTagService(queries)
	classifierService := indexing.NewClassifierService(reader, writer, lumenService, embeddingService, appLogger.Named("classifier"))
	_ = aiTagService

	// Build classifier prototypes in the background once the semantic text-embed
	// task is reachable, so startup never blocks on ML node availability. With
	// the Lumen integration disabled the task can never appear, so skip the wait
	// entirely.
	if appConfig.Lumen.Enabled() {
		go buildClassifierPrototypes(lumenService, classifierService, appLogger.Named("classifier"))
	}

	appLogger.Info("ML services initialization complete", zap.String("operation", "ml.init"))
	return lumenService, embeddingService, classifierService, nil
}

// buildClassifierPrototypes waits (bounded) for the semantic text-embed task and
// its capability contract to become available, then builds/refreshes classifier
// prototypes. Task availability can become visible just before the full
// capability snapshot, so failed builds are retried within the startup window.
func buildClassifierPrototypes(lumenService lumen.Service, classifierService indexing.ClassifierService, logger *zap.Logger) {
	buildCtx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()

	for {
		if lumenService != nil && lumenService.IsTaskAvailable("semantic_text_embed") {
			if err := classifierService.EnsurePrototypes(buildCtx); err == nil {
				return
			} else {
				logger.Warn("failed to build classifier prototypes; retrying", zap.Error(err))
			}
		}

		select {
		case <-buildCtx.Done():
			logger.Warn("timed out building classifier prototypes", zap.Error(buildCtx.Err()))
			return
		case <-ticker.C:
		}
	}
}
