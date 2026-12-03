package system

import (
	"server/internal/lumen"
	"server/internal/system"
	"server/internal/work/processing"

	"github.com/danielgtaylor/huma/v2"
)

// Deps are what the system operations call. They are used only when a
// request arrives, so the spec export registers with a zero Deps.
type Deps struct {
	Settings system.SettingsService
	Setup    *system.SetupService
	// Lumen is nil when the ML runtime is not wired; the capabilities then
	// report a disabled runtime.
	Lumen lumen.Service
	// NativeHost reports a Desktop host, whose Settings choose a fresh
	// Default Storage Location; without it the operator edits the manifest.
	NativeHost  bool
	RuntimeInfo *RuntimeInfo
	// Backups lists, takes, downloads, deletes, and restores the SQLite
	// snapshots.
	Backups system.BackupService
	// Processing reads the administrator Processing stages and River's
	// delivery diagnostics; ProcessingRetry re-requests a stage's failures
	// through the Catalog writer, and without it a retry is a 503.
	Processing      *processing.Reader
	ProcessingRetry *processing.Retrier
}

// Register adds the system operations to api.
func Register(api huma.API, deps Deps) {
	registerHealth(api)
	registerSetup(api, deps)
	registerSettings(api, deps)
	registerBackups(api, deps)
	registerProcessing(api, deps)
	registerCapabilities(api, deps)
}
