package app

import (
	"strings"
	"sync/atomic"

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
	var seen atomic.Pointer[certSource]
	svc := settingsops.New(settingsops.Config{
		Catalog:       settingsops.NewCatalog(g.Catalog.Reader, g.Foreground),
		Clock:         g.Clock,
		SecretKeyFile: g.Config.Auth.SecretKeyFile,
		Runtime:       runtimeInfo(g.Config),
		Certificate: transportCertificate(&g.ready, func() certSource {
			if g.transport == nil {
				return nil
			}
			return g.transport
		}, &seen),
		Log: g.Logs.Named("settings"),
	})
	if err := Provide(g, svc); err != nil {
		return err
	}
	g.Register(func(api *httpapi.API) { settingshttp.Register(api, svc, svc) })
	return nil
}

// certSource is what the report asks of the transport.
type certSource interface {
	CertificateStatus() httpapi.CertificateStatus
}

// transportCertificate reports the managed certificate of the transport. The
// transport is made after every wiring (step 9) and g.ready is stored after
// g.transport, so a read that sees ready sees the transport. Once seen ready it
// is latched: shutdown clears ready, and the old server never removed the
// certificate provider once set (legacy: api/system/settings.go:31-45,
// app/app.go:976-984), so the status stays the transport's. Until then the
// snapshot's own state stands.
func transportCertificate(ready *atomic.Bool, transport func() certSource, seen *atomic.Pointer[certSource]) func() (settingsdomain.Certificate, bool) {
	return func() (settingsdomain.Certificate, bool) {
		src := seen.Load()
		if src == nil && ready.Load() {
			if tr := transport(); tr != nil {
				src = &tr
				seen.Store(src)
			}
		}
		if src == nil {
			return settingsdomain.Certificate{}, false
		}
		c := (*src).CertificateStatus()
		return settingsdomain.Certificate{Hostname: c.Hostname, Status: c.Status, ExpiresAt: c.ExpiresAt, LastManagedAt: c.LastManagedAt}, true
	}
}

// runtimeInfo is the runtime-immutable configuration the runtime info reports
// (legacy: NewRuntimeInfoDTO). The certificate is "initializing" in acme mode
// and "not_applicable" otherwise until the transport reports.
func runtimeInfo(cfg config.Config) settingsdomain.RuntimeInfo {
	status := "not_applicable"
	if cfg.Server.TLS.Mode == config.TLSModeACME {
		status = "initializing"
	}
	return settingsdomain.RuntimeInfo{
		Environment:                   cfg.Environment,
		ServerListen:                  cfg.Server.Listen,
		TLSMode:                       strings.TrimSpace(string(cfg.Server.TLS.Mode)),
		PasskeyEnabled:                cfg.Auth.Passkey.Enabled,
		LogLevel:                      cfg.Logging.Level,
		StorageLocation:               cfg.Storage.Path,
		HardwareAccel:                 cfg.Transcode.HardwareAccel,
		RepositoryScanIntervalSeconds: cfg.RepositoryScan.IntervalSeconds,
		LumenDiscoveryEnabled:         cfg.Lumen.DiscoveryEnabled,
		Certificate:                   settingsdomain.Certificate{Status: status},
	}
}
