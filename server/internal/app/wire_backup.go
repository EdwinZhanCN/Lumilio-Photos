package app

import (
	"log/slog"

	backuphttp "lumilio.dev/server/internal/backup/http"
	backupops "lumilio.dev/server/internal/backup/ops"
	backupstore "lumilio.dev/server/internal/backup/store"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/wait"
	settingsops "lumilio.dev/server/internal/settings/ops"
)

// The backup unit (manifest batch 27) owns catalog_backup_requests, the
// delivery kind backup_catalog and its deriver source, the loop
// backup-periodic, the seven routes of the backups and the restore side of
// app.Run (DESIGN 8.1): the Restorer, registered from init because it runs
// between generations, on files no generation has open. It adds no startup
// slot. Its fence of DESIGN 8.3 is `Quiesce`: later Restore commands are
// refused and the one in flight is waited for.
//
// TODO(port): the Restorer has no generation and so no clock or logger of the
// run; it uses the system clock and the default logger.
func init() {
	RegisterSchema(27, "backup", backupstore.Schema)
	Register(Wiring{Unit: "backup", Batch: 27, Wire: wireBackup})
	RegisterRestorer(backupops.NewRestorer(clock.System(), slog.Default()))
}

func wireBackup(g *Gen) error {
	settings, err := Provided[*settingsops.Service](g)
	if err != nil {
		return err
	}
	reader := g.Catalog.Reader
	cfg := backupops.Config{
		Catalog:      backupops.NewCatalog(reader, g.Foreground, g.Background),
		DatabasePath: g.Config.Database.Path, BackupsPath: g.Config.Storage.BackupsPath,
		Clock: g.Clock, IDs: g.IDs, Version: g.Version, ConfigSchemaVersion: g.Config.SchemaVersion,
		Settings: func(dl wait.Deadline) (backupops.Policy, error) {
			b, err := settings.Backup(reader, dl)
			return backupops.Policy{Enabled: b.Enabled, IntervalHours: int(b.IntervalHours), KeepLast: int(b.KeepLast)}, err
		},
		Restart: g.RequestRestart,
		Log:     g.Logs.Named("backup"),
	}
	if g.Governor != nil {
		cfg.Admission = g.Governor
	}
	svc, err := backupops.New(cfg)
	if err != nil {
		return err
	}
	if err := g.Deliver(svc.Registration()); err != nil {
		return err
	}
	g.Source(svc.Source())
	if err := g.Loop("backup-periodic", svc.RunPeriodic); err != nil {
		return err
	}
	g.Quiescer("backup", svc.Quiesce)
	log := g.Logs.Named("backup")
	g.Register(func(api *httpapi.API) { backuphttp.Register(api, svc, log) })
	return nil
}
