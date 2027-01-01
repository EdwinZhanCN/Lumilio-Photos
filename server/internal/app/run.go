// Package app wires the server: it makes one run generation after another,
// each opening the catalog, building the capabilities the units are handed,
// running the startup order of DESIGN 8.2, serving, and shutting down as
// DESIGN 8.3 says. The units register themselves from internal/app/wire_*.go.
package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/netip"
	"path/filepath"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/config"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/logging"
	"lumilio.dev/server/internal/native/proc"
	"lumilio.dev/server/internal/native/vips"
	"lumilio.dev/server/internal/statefs"
	"lumilio.dev/server/internal/work/states"
)

// Version is the build's version, stamped with
// -ldflags "-X lumilio.dev/server/internal/app.Version=...". A build without a
// stamp reports "dev" (DESIGN 4.1).
var Version = "dev"

// Options is what a host gives Run. The zero value serves for real.
type Options struct {
	// Console receives the console log; nil discards it.
	Console io.Writer
	// Clock and IDs are the process's sources; nil is the system clock and
	// random identifiers. A test passes its own.
	Clock clock.Clock
	IDs   id.Source
	// HostToken is the token of the process that started the server, which
	// presents it on the host interface (httpapi.HostInterface); empty when no
	// such process manages the server, and then there is no such interface.
	HostToken string
	// ExternalMDNS leaves mDNS to the process that gave HostToken: the server
	// sends and answers none, and that process reports the Lumi nodes it finds
	// (lumenhttp.HostRoutes).
	ExternalMDNS bool
	// Ready is called after every generation's step 9, with where it listens.
	Ready func(Info)

	// bound, when set, receives the registrations each generation hands
	// httpapi.Bind, its own health operations first (TestRegisteredIsTheContract).
	bound func([]registration)
	// stepped, when set, sees every step of queue-database (a test's).
	stepped func(from states.GenState, ev states.GenEvent, to states.GenState)
	// lockProcess, when set, takes the process lock in place of
	// catalog.AcquireProcessLock (a test's, for a filesystem without locks).
	lockProcess func(dl wait.Deadline, databasePath string, warn func(string)) (*catalog.ProcessLock, error)
}

// Restorer is the catalog-restore side of a run (DESIGN 8.1, restore-journal),
// registered by the backup unit's wiring. It works on files while no catalog
// is open.
type Restorer interface {
	// Apply settles a restore receipt that is not terminal while no marker
	// exists as failed, then applies a pending restore (E2). applied says the
	// restored catalog is now the active one.
	Apply(dl wait.Deadline, databasePath string) (applied bool, err error)
	// Complete runs after the new generation serves and its catalog is
	// readable (E3); an error is a runtime failure of the restore.
	Complete(dl wait.Deadline, databasePath string, r *catalog.Reader) error
	// Rollback restores the previous catalog after a failed applied restore (E4).
	Rollback(dl wait.Deadline, databasePath string, cause error) error
	// InstallFailed records that the restore could not be installed.
	InstallFailed(databasePath string)
	// RollbackFailed records restore_rollback_failed after Rollback itself
	// failed (restore-operation E11 rollback_error; legacy app.go:203-209).
	RollbackFailed(databasePath string, cause error)
}

var restorer Restorer

// RegisterRestorer is called from init by the unit that applies restores.
func RegisterRestorer(r Restorer) {
	if restorer != nil {
		registerError = errors.Join(registerError, errors.New("app: two restorers"))
		return
	}
	restorer = r
}

// process is what lives across generations.
type process struct {
	cfg      config.Config
	opts     Options
	clk      clock.Clock
	ids      id.Source
	logs     *logging.Runtime
	log      *slog.Logger
	version  string
	programs proc.Programs
	origin   httpapi.OriginPolicy
	queue    *queueDatabase
}

// Run serves until ctx ends and returns nil after a clean shutdown. It
// returns an error on a fatal startup failure or an unexpected server error;
// an error wrapping ErrOwnershipRetained means nothing was released and the
// process must exit (DESIGN 8.1, 8.3).
func Run(ctx context.Context, cfg config.Config, opts Options) (runErr error) {
	if registerError != nil {
		return registerError
	}
	if cfg.ManifestSHA256 == "" {
		return errors.New("app: the configuration was not produced by config.Load")
	}
	p := &process{cfg: cfg, opts: opts, clk: opts.Clock, ids: opts.IDs, version: Version}
	if p.clk == nil {
		p.clk = clock.System()
	}
	if p.ids == nil {
		p.ids = id.Random()
	}
	// The catalog's directory is private (DESIGN 4.2) and the log directory
	// may lie inside it, so the directories come before the first log file.
	if err := p.prepareStateDirectories(); err != nil {
		return err
	}
	var err error
	if p.logs, err = logging.Open(cfg.Logging, opts.Console); err != nil {
		return fmt.Errorf("initialize logger: %w", err)
	}
	defer func() { _ = p.logs.Close() }()
	p.log = p.logs.Named("app")
	p.queue = newQueueDatabase(p.log, opts.stepped)
	defer logging.RedirectStandardLog(p.logs.Named("stdlib"))()

	p.log.Info("starting Lumilio Photos API", "operation", "server.start",
		"db_path", cfg.Database.Path, "config_path", cfg.ManifestPath,
		"config_schema_version", cfg.SchemaVersion, "config_sha256", cfg.ManifestSHA256)

	p.origin = placeholderOrigin()
	if p.programs, err = proc.NewPrograms(proc.Commands{
		Exiftool: cfg.Tools.ExifToolPath, FFmpeg: cfg.Tools.FFmpegPath, FFprobe: cfg.Tools.FFprobePath,
	}); err != nil {
		return fmt.Errorf("tools: %w", err)
	}
	// libvips cannot be restarted, so it starts once, before the first
	// generation; its failure ends the process (INV-73).
	vlog := p.logs.Named("vips")
	if err := vips.Start(func(level vips.Level, domain, msg string) {
		vlog.Log(ctx, vipsLevel(level), msg, "domain", domain)
	}); err != nil {
		return fmt.Errorf("initialize libvips: %w", err)
	}

	// The process lock is taken once and released after the last generation
	// closed cleanly; after an incomplete one the exit drops it (DESIGN 4.3).
	// Its answer is queue-database's E3, E5 or E4 (amendment 489); the
	// machine logs a filesystem without locks' warning at every start.
	lockProcess := catalog.AcquireProcessLock
	if opts.lockProcess != nil {
		lockProcess = opts.lockProcess
	}
	warning := ""
	lock, err := lockProcess(wait.ProcessLock.Start(p.clk), cfg.Database.Path,
		func(msg string) { warning = msg })
	if err != nil {
		return p.queue.claimed(fmt.Errorf("claim the catalog: %w", err), warning)
	}
	defer func() {
		if errors.Is(runErr, ErrOwnershipRetained) {
			return
		}
		if err := lock.Release(); err != nil {
			p.log.Warn("releasing the process lock failed", "err", err)
		}
	}()
	if err := p.queue.claimed(nil, warning); err != nil {
		return err
	}

	return p.generations(ctx)
}

// prepareStateDirectories makes the private directories the manifest names
// beside the catalog before anything reads them (legacy: storage layout).
func (p *process) prepareStateDirectories() error {
	for _, dir := range []string{filepath.Dir(p.cfg.Database.Path), p.cfg.Storage.BackupsPath, p.cfg.Storage.CloudStatePath} {
		if err := statefs.PrivateDir(dir); err != nil {
			return fmt.Errorf("ensure state layout: %w", err)
		}
	}
	return nil
}

// generations is the loop of DESIGN 8.1.
func (p *process) generations(ctx context.Context) error {
	forceRebuild := false
	for first := true; ; first = false {
		// A generation after the first starts from closed (queue-database
		// E12, 8.1): the process keeps its lock, or its lack of one.
		if !first {
			if err := p.queue.step(states.GenE12NextGeneration); err != nil {
				return err
			}
		}
		applied := false
		if restorer != nil {
			var err error
			applied, err = restorer.Apply(wait.Quiesce.Start(p.clk), p.cfg.Database.Path)
			if err != nil {
				restorer.InstallFailed(p.cfg.Database.Path)
				return fmt.Errorf("apply pending SQLite restore: %w", err)
			}
		}
		restart, completed, err := p.generation(ctx, applied || forceRebuild, applied)
		forceRebuild = false
		if err != nil {
			// E4 only while the restore is still pending: once Complete
			// succeeded a later failure is nothing to roll back (restore-journal
			// rows 47/52; legacy app.go:193 re-checks HasAppliedRestore).
			if applied && !completed && !errors.Is(err, ErrOwnershipRetained) {
				// E4: the restored catalog did not pass runtime verification.
				if rerr := restorer.Rollback(wait.Quiesce.Start(p.clk), p.cfg.Database.Path, err); rerr != nil {
					restorer.RollbackFailed(p.cfg.Database.Path, rerr)
					return errors.Join(err, fmt.Errorf("roll back failed SQLite restore: %w", rerr))
				}
				if ctx.Err() == nil {
					forceRebuild = true
					continue
				}
			}
			return err
		}
		if restart && ctx.Err() == nil {
			continue
		}
		return nil
	}
}

// generation runs one generation to its end. restart says a restore asked for
// the next one.
func (p *process) generation(ctx context.Context, postRestore, applied bool) (restart, completed bool, err error) {
	g := p.newGen(ctx, postRestore)
	g.hostToken, g.externalMDNS = p.opts.HostToken, p.opts.ExternalMDNS
	startErr := g.start(p.opts)
	var serveErr error
	if startErr == nil {
		serveErr = g.await(applied)
		if f := g.failed.Load(); serveErr == nil && f != nil {
			serveErr = *f
		}
	}
	shutErr := g.shutdown()
	return g.restart.Load(), g.restoreCompleted.Load(), errors.Join(startErr, serveErr, shutErr)
}

// await waits until the generation is ended: the process was cancelled, a
// restore asked for a restart, or serving failed. A restore applied before
// this generation is completed once it serves (restore-journal E3).
func (g *Gen) await(applied bool) error {
	if applied && restorer != nil {
		if err := restorer.Complete(wait.Quiesce.Start(g.Clock), g.Config.Database.Path, g.Catalog.Reader); err != nil {
			return fmt.Errorf("restored catalog failed runtime verification: %w", err)
		}
		g.restoreCompleted.Store(true)
	}
	for g.ended.Wait(wait.Quiesce.Start(g.Clock)) != nil {
	}
	return nil
}

func vipsLevel(l vips.Level) slog.Level {
	switch l {
	case vips.LevelError:
		return slog.LevelError
	case vips.LevelWarning:
		return slog.LevelWarn
	case vips.LevelDebug:
		return slog.LevelDebug
	default:
		return slog.LevelDebug
	}
}

// placeholderOrigin is the origin policy until the auth wiring installs
// auth.Origin (Gen.SetOriginPolicy, DESIGN 9.2): app-core is not built after
// auth-core, so it cannot import it. It resolves only what a health probe
// needs, believes no forwarded header, trusts no session origin and allows no
// credentialed CORS origin.
// TODO(port): replaced by wire_auth.go; until then B21's rules are not applied.
func placeholderOrigin() httpapi.OriginPolicy {
	return httpapi.OriginPolicy{
		Resolve: func(f httpapi.Facts) (httpapi.Origin, error) {
			peer, err := netip.ParseAddrPort(f.RemoteAddr)
			if err != nil {
				return httpapi.Origin{}, fmt.Errorf("invalid peer address %q: %w", f.RemoteAddr, err)
			}
			return httpapi.Origin{PeerIP: peer.Addr().Unmap(), ClientIP: peer.Addr().Unmap()}, nil
		},
		Trusted:     func(httpapi.Facts, *httpapi.Origin) error { return errors.New("no origin policy is wired") },
		Normalize:   func(raw string) (string, error) { n, _, err := config.NormalizeOrigin(raw); return n, err },
		CORSAllowed: func(string) bool { return false },
	}
}
