package setup

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine bootstrap-phase (DESIGN 5.3): the cells of
// migration/design/machines/bootstrap-phase.md, checked cell by cell by tabletest.Conform.

// BootstrapState is a state of bootstrap-phase; its text is the row label of the machine file.
type BootstrapState string

// BootstrapEvent is an event of bootstrap-phase; its text is the column of the machine file.
type BootstrapEvent string

// States of bootstrap-phase.
const (
	BootstrapFresh        BootstrapState = "fresh"
	BootstrapCatalogReady BootstrapState = "catalog_ready"
	BootstrapAdminCreated BootstrapState = "admin_created"
	BootstrapReady        BootstrapState = "ready"
)

// Events of bootstrap-phase.
const (
	BootstrapOnAdminRegistered                   BootstrapEvent = "AdminRegistered"
	BootstrapOnAdminRegisteredWithPrimaryPresent BootstrapEvent = "AdminRegisteredWithPrimaryPresent"
	BootstrapOnAdminLost                         BootstrapEvent = "AdminLost"
	BootstrapOnPrimaryCreated                    BootstrapEvent = "PrimaryCreated"
	BootstrapOnPrimaryCountNotOne                BootstrapEvent = "PrimaryCountNotOne"
	BootstrapOnStartupReconcile                  BootstrapEvent = "StartupReconcile"
	BootstrapOnCrashBetweenPhases                BootstrapEvent = "CrashBetweenPhases"
	BootstrapOnStorageRuntimeDegraded            BootstrapEvent = "StorageRuntimeDegraded"
	BootstrapOnBusinessRequest                   BootstrapEvent = "BusinessRequest"
	BootstrapOnBreakGlassReset                   BootstrapEvent = "BreakGlassReset"
)

var bootstrapTableStates = []BootstrapState{BootstrapFresh, BootstrapCatalogReady, BootstrapAdminCreated, BootstrapReady}
var bootstrapTableEvents = []BootstrapEvent{BootstrapOnAdminRegistered, BootstrapOnAdminRegisteredWithPrimaryPresent, BootstrapOnAdminLost, BootstrapOnPrimaryCreated, BootstrapOnPrimaryCountNotOne, BootstrapOnStartupReconcile, BootstrapOnCrashBetweenPhases, BootstrapOnStorageRuntimeDegraded, BootstrapOnBusinessRequest, BootstrapOnBreakGlassReset}

// BootstrapTable is migration/design/machines/bootstrap-phase.md.
var BootstrapTable = table.New("bootstrap-phase", bootstrapTableStates, bootstrapTableEvents,
	// fresh
	table.Go(BootstrapFresh, BootstrapOnAdminRegistered, BootstrapFresh),
	table.Go(BootstrapFresh, BootstrapOnAdminRegisteredWithPrimaryPresent, BootstrapFresh),
	table.Go(BootstrapFresh, BootstrapOnAdminLost, BootstrapFresh),
	table.Go(BootstrapFresh, BootstrapOnPrimaryCreated, BootstrapReady).OrRefuse("ErrPrimaryRepositoryExists: a Primary row is registered; ErrAdminRequired: no active administrator"),
	table.Go(BootstrapFresh, BootstrapOnPrimaryCountNotOne, BootstrapFresh),
	table.Go(BootstrapFresh, BootstrapOnStartupReconcile, BootstrapCatalogReady, BootstrapAdminCreated, BootstrapReady),
	table.Recompute[BootstrapState, BootstrapEvent](BootstrapFresh, BootstrapOnCrashBetweenPhases),
	table.Go(BootstrapFresh, BootstrapOnStorageRuntimeDegraded, BootstrapFresh),
	table.Go(BootstrapFresh, BootstrapOnBusinessRequest, BootstrapFresh).OrRefuse("409 app_not_initialized, setup_guards.go:45-52"),
	table.Go(BootstrapFresh, BootstrapOnBreakGlassReset, BootstrapFresh),
	// catalog_ready
	table.Go(BootstrapCatalogReady, BootstrapOnAdminRegistered, BootstrapCatalogReady),
	table.Go(BootstrapCatalogReady, BootstrapOnAdminRegisteredWithPrimaryPresent, BootstrapCatalogReady),
	table.Go(BootstrapCatalogReady, BootstrapOnAdminLost, BootstrapCatalogReady),
	table.Go(BootstrapCatalogReady, BootstrapOnPrimaryCreated, BootstrapReady).OrRefuse("ErrPrimaryRepositoryExists: a Primary row is registered; ErrAdminRequired: no active administrator"),
	table.Go(BootstrapCatalogReady, BootstrapOnPrimaryCountNotOne, BootstrapCatalogReady),
	table.Go(BootstrapCatalogReady, BootstrapOnStartupReconcile, BootstrapCatalogReady, BootstrapAdminCreated, BootstrapReady),
	table.Recompute[BootstrapState, BootstrapEvent](BootstrapCatalogReady, BootstrapOnCrashBetweenPhases),
	table.Go(BootstrapCatalogReady, BootstrapOnStorageRuntimeDegraded, BootstrapCatalogReady),
	table.Go(BootstrapCatalogReady, BootstrapOnBusinessRequest, BootstrapCatalogReady).OrRefuse("409 app_not_initialized, setup_guards.go:45-52"),
	table.Go(BootstrapCatalogReady, BootstrapOnBreakGlassReset, BootstrapCatalogReady),
	// admin_created
	table.Go(BootstrapAdminCreated, BootstrapOnAdminRegistered, BootstrapAdminCreated),
	table.Go(BootstrapAdminCreated, BootstrapOnAdminRegisteredWithPrimaryPresent, BootstrapAdminCreated),
	table.Go(BootstrapAdminCreated, BootstrapOnAdminLost, BootstrapAdminCreated),
	table.Go(BootstrapAdminCreated, BootstrapOnPrimaryCreated, BootstrapReady).OrRefuse("ErrPrimaryRepositoryExists: a Primary row is registered; ErrAdminRequired: no active administrator"),
	table.Go(BootstrapAdminCreated, BootstrapOnPrimaryCountNotOne, BootstrapAdminCreated),
	table.Go(BootstrapAdminCreated, BootstrapOnStartupReconcile, BootstrapCatalogReady, BootstrapAdminCreated, BootstrapReady),
	table.Recompute[BootstrapState, BootstrapEvent](BootstrapAdminCreated, BootstrapOnCrashBetweenPhases),
	table.Go(BootstrapAdminCreated, BootstrapOnStorageRuntimeDegraded, BootstrapAdminCreated),
	table.Go(BootstrapAdminCreated, BootstrapOnBusinessRequest, BootstrapAdminCreated).OrRefuse("409 app_not_initialized, setup_guards.go:45-52"),
	table.Go(BootstrapAdminCreated, BootstrapOnBreakGlassReset, BootstrapAdminCreated),
	// ready
	table.Go(BootstrapReady, BootstrapOnAdminRegistered, BootstrapReady),
	table.Go(BootstrapReady, BootstrapOnAdminRegisteredWithPrimaryPresent, BootstrapReady),
	table.Go(BootstrapReady, BootstrapOnAdminLost, BootstrapReady),
	table.Refuse[BootstrapState, BootstrapEvent](BootstrapReady, BootstrapOnPrimaryCreated, "409 ErrPrimaryRepositoryExists, storage/setup.go:53-60"),
	table.Go(BootstrapReady, BootstrapOnPrimaryCountNotOne, BootstrapReady),
	table.Go(BootstrapReady, BootstrapOnStartupReconcile, BootstrapReady),
	table.Go(BootstrapReady, BootstrapOnCrashBetweenPhases, BootstrapReady),
	table.Go(BootstrapReady, BootstrapOnStorageRuntimeDegraded, BootstrapReady),
	table.Go(BootstrapReady, BootstrapOnBusinessRequest, BootstrapReady),
	table.Go(BootstrapReady, BootstrapOnBreakGlassReset, BootstrapReady),
)
