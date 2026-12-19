package app

import (
	"lumilio.dev/server/internal/config"
	"lumilio.dev/server/internal/httpapi"
	settingsdomain "lumilio.dev/server/internal/settings"
	settingshttp "lumilio.dev/server/internal/settings/http"
	settingsops "lumilio.dev/server/internal/settings/ops"
	settingsstore "lumilio.dev/server/internal/settings/store"
)

// The settings unit (manifest batch 17) owns the system settings table, the
// four routes of the tag settings that are not backups, and the service the
// later units read the stored LLM, ML and backup values through. Its schema is
// the one table `settings` (a wiring registers its own schema, DESIGN 4.2); the
// geocoding block it patches is place's table, written through place/store.
// It adds no slot: the settings row is read on demand and an absent row reads
// as the baseline's seed (settings.Seed).
//
// The service is handed to the later wirings with Provide (amendment 454).
func init() {
	RegisterSchema(17, "settings", settingsstore.Schema)
	Register(Wiring{Unit: "settings", Batch: 17, Wire: wireSettings})
}

func wireSettings(g *Gen) error {
	svc := settingsops.New(settingsops.Config{
		Catalog:       settingsops.NewCatalog(g.Catalog.Reader, g.Foreground),
		Clock:         g.Clock,
		SecretKeyFile: g.Config.Auth.SecretKeyFile,
		Runtime:       runtimeInfo(g.Config),
		Log:           g.Logs.Named("settings"),
	})
	if err := Provide(g, svc); err != nil {
		return err
	}
	g.Register(func(api *httpapi.API) { settingshttp.Register(api, svc, svc) })
	return nil
}

// runtimeInfo is the runtime-immutable configuration the runtime info reports.
func runtimeInfo(cfg config.Config) settingsdomain.RuntimeInfo {
	return settingsdomain.RuntimeInfo{
		Environment:                   cfg.Environment,
		ServerListen:                  cfg.Server.Listen,
		PasskeyEnabled:                cfg.Auth.Passkey.Enabled,
		LogLevel:                      cfg.Logging.Level,
		StorageLocation:               cfg.Storage.Path,
		HardwareAccel:                 cfg.Transcode.HardwareAccel,
		RepositoryScanIntervalSeconds: cfg.RepositoryScan.IntervalSeconds,
		LumenDiscoveryEnabled:         cfg.Lumen.DiscoveryEnabled,
	}
}
