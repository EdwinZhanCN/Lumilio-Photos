package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"reflect"
	"runtime"
	"sort"
	"sync/atomic"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/config"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/run"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/logging"
	"lumilio.dev/server/internal/native/ffmpeg"
	"lumilio.dev/server/internal/native/proc"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/webui"
	"lumilio.dev/server/internal/work"
	"lumilio.dev/server/internal/work/states"
)

// renderNode is the device "auto" hardware acceleration looks for (legacy:
// processors/video_helpers.go:140-152; ffmpeg.vaapiDevice).
const renderNode = "/dev/dri/renderD128"

// Gen is one run generation (DESIGN 8.1): everything a unit's wiring may
// use, made once per generation. A quiesced coordinator, a closed fence and a
// stopped group are never reused; the next generation makes new ones.
type Gen struct {
	Config  config.Config
	Clock   clock.Clock
	IDs     id.Source
	Log     *slog.Logger
	Logs    *logging.Runtime
	Version string
	// PostRestore is true when a restore was applied before this generation
	// or the one before it failed after one: the OCR index is then rebuilt
	// from the catalog (DESIGN 8.2 step 7).
	PostRestore bool

	Catalog *catalog.Catalog
	// Foreground is the writer of requests; Background is the lane of loops
	// and deliveries (DESIGN 6.1, amendment 413).
	Foreground *catalog.Writer
	Background *catalog.Writer

	Group       *run.Group
	Coordinator *access.Coordinator
	Fence       *repofs.Fence
	// FS holds the five capabilities that change a file; their only maker is
	// repofs.NewGeneration, called here (rule sole-caller).
	FS     *repofs.Generation
	Reads  repofs.Reads
	ScanFS repofs.ScanFS

	Programs   proc.Programs
	Accel      ffmpeg.Accel
	Ledger     *work.Ledger
	Governor   *work.Governor
	Dispatcher *work.Dispatcher

	origin httpapi.OriginPolicy
	gate   httpapi.GateDeps

	// provided is the generation's hand-off table, keyed by type (Provide);
	// nil until the first Provide.
	provided map[reflect.Type]any

	steps     []step
	loops     []loop
	sources   []work.Source
	repairs   []work.Repair
	quiescers []namedStop
	closers   []namedStop
	fronts    []front

	// registrations are the units' operations, each with the unit whose
	// wiring handed it over (Register); wiring is the unit whose Wire runs.
	registrations []registration
	wiring        string

	// hostToken is Options.HostToken; hostRoutes are the units' routes of the
	// host interface (RegisterHost).
	hostToken  string
	hostRoutes []httpapi.HostRoute
	// externalMDNS is Options.ExternalMDNS.
	externalMDNS bool

	// queue is the process's queue-database, which the generation steps
	// (E8, E9, E10, E14; amendment 489).
	queue *queueDatabase

	// stopCtx ends every event stream when shutdown begins (DESIGN 9.5).
	stopCtx    context.Context
	stopStream context.CancelFunc

	transport *httpapi.Transport
	// frontStop ends the fronts; nil until they run.
	frontStop *wait.Stop
	ready     atomic.Bool
	restart   atomic.Bool
	failed    atomic.Pointer[error]
	// restoreCompleted is set once restorer.Complete succeeded (E3).
	restoreCompleted atomic.Bool
	ended            *wait.Gate
}

// Info is what a generation publishes once it serves, for a host or a test.
type Info struct {
	// Addr is the bound listener address.
	Addr string
}

func (p *process) newGen(ctx context.Context, postRestore bool) *Gen {
	stopCtx, stop := context.WithCancel(ctx)
	g := &Gen{
		Config: p.cfg, Clock: p.clk, IDs: p.ids, Log: p.log, Logs: p.logs, Version: p.version,
		PostRestore: postRestore,
		Group:       run.NewGroup(p.clk),
		Programs:    p.programs,
		origin:      p.origin,
		queue:       p.queue,
		stopCtx:     stopCtx, stopStream: stop,
		ended: wait.NewGate(),
	}
	// A cancelled process ends the generation.
	context.AfterFunc(ctx, g.ended.Open)
	return g
}

// start is startup steps 1 to 9 (DESIGN 8.2). It stops at the first failure;
// shutdown still runs for what was made.
func (g *Gen) start(opts Options) error {
	cfg := g.Config

	// Step 1: the catalog. Its writer runs when Open returns.
	cat, err := catalog.Open(wait.WriteBackground.Start(g.Clock), catalog.Config{
		Path: cfg.Database.Path, Schemas: orderedSchemas(), Clock: g.Clock, IDs: g.IDs,
	})
	if err != nil {
		return fmt.Errorf("open SQLite database: %w", err)
	}
	g.Catalog, g.Foreground, g.Background = cat, cat.Writer, cat.Writer.Background()

	g.Accel = ffmpeg.ResolveAccel(cfg.Transcode.HardwareAccel, runtime.GOOS, hasRenderNode())
	budget := work.BudgetFromConfig(cfg.Execution, string(g.Accel))
	changed := cat.Writer.Changed()
	if g.Governor, err = work.NewGovernor(g.Clock, budget, changed); err != nil {
		return err
	}
	g.Ledger = work.NewLedger(g.Clock)
	g.Dispatcher = work.NewDispatcher(work.DispatcherConfig{
		Clock: g.Clock, Ledger: g.Ledger, Workers: budget.MacroWorkers, Settled: changed,
		Log: g.Logs.Named("work"),
	})

	g.Coordinator = access.New(g.Clock)
	g.Fence = repofs.NewFence()
	env := repofs.Env{Admit: g.Coordinator, IDs: g.IDs}
	g.FS = repofs.NewGeneration(g.Fence, env)
	g.Reads = repofs.NewReads(env)
	g.ScanFS = repofs.NewScanFS(env)

	// Step 2 begins with ownership turned on; the claims are the storage
	// unit's own step 2.
	g.steps = append(g.steps, step{StepClaim, "ownership-start", func(wait.Deadline) error {
		return g.Coordinator.StartOwnership()
	}})

	for _, w := range sortedWirings() {
		g.wiring = w.Unit
		err := w.Wire(g)
		g.wiring = ""
		if err != nil {
			return fmt.Errorf("wire %s: %w", w.Unit, err)
		}
	}
	if err := g.runSteps(); err != nil {
		return err
	}
	if err := g.startLoops(); err != nil {
		return err
	}
	return g.serve(opts)
}

func hasRenderNode() bool {
	_, err := os.Stat(renderNode)
	return err == nil
}

// runSteps runs the slots of steps 2 to 7 in ascending order, each entry
// finishing before the next begins.
func (g *Gen) runSteps() error {
	sort.SliceStable(g.steps, func(i, j int) bool { return g.steps[i].n < g.steps[j].n })
	for _, s := range g.steps {
		g.Log.Info("startup step", "step", slotName(s.n), "name", s.name)
		// TODO(port): the design bounds no startup step; the largest budget
		// that is not a delivery's keeps one hung volume from hanging start.
		if err := s.fn(wait.Quiesce.Start(g.Clock)); err != nil {
			return fmt.Errorf("startup step %s (%s): %w", slotName(s.n), s.name, err)
		}
	}
	return nil
}

// startLoops is step 8: the deriver, the dispatcher and the units' loops, each
// a named goroutine of the generation's group.
func (g *Gen) startLoops() error {
	// The deriver and the dispatcher start: queue-database E8 (amendment
	// 489), stepped before the change it names.
	if err := g.queue.step(states.GenE8StartDispatch); err != nil {
		return err
	}
	deriver := work.NewDeriver(work.DeriverConfig{
		Clock: g.Clock, Ledger: g.Ledger,
		Viewer:    work.CatalogViewer(g.Catalog.Reader),
		Submitter: work.CatalogSubmitter(g.Background),
		Wake:      g.Catalog.Writer.Changed(),
		Sources:   g.sources, Repairs: g.repairs,
		Log: g.Logs.Named("deriver"),
	})
	g.Group.Go("deriver", deriver.Run)
	g.Dispatcher.Start(g.Group)
	for _, l := range g.loops {
		g.Group.Go(l.name, l.fn)
	}
	g.Log.Info("loops started", "loops", joinNames(g.StartedLoops()))
	return nil
}

// StartedLoops names the loops this generation started, in the list's order.
func (g *Gen) StartedLoops() []string {
	have := map[string]bool{"deriver": true, "dispatcher": true}
	for _, l := range g.loops {
		have[l.name] = true
	}
	var out []string
	for _, n := range LoopNames {
		if have[n] {
			out = append(out, n)
		}
	}
	return out
}

// serve is step 9: bind the router and listen; readiness follows.
func (g *Gen) serve(opts Options) error {
	regs := g.bound()
	if opts.bound != nil {
		opts.bound(regs)
	}
	handlers := make([]httpapi.Registration, len(regs))
	for i, r := range regs {
		if r.register == nil {
			return fmt.Errorf("app: unit %s handed over a nil registration", r.unit)
		}
		handlers[i] = r.register
	}
	handler, err := httpapi.Bind(httpapi.Config{
		Registrations: handlers,
		Deps:          g.gate, Origin: g.origin,
		Reader: g.Catalog.Reader, Reads: g.Reads, Clock: g.Clock, IDs: g.IDs,
		Log: g.Logs.Named("http"), Stop: g.stopCtx, Web: webui.FS(),
		Host: httpapi.HostInterface{Token: g.hostToken, Routes: g.hostRoutes},
	})
	if err != nil {
		return err
	}
	tr, err := httpapi.StartTransport(g.Group, g.Config.Server.Listen, handler, g.Clock)
	if err != nil {
		return err
	}
	g.transport = tr
	// A serving error ends the generation; the watcher belongs to the group.
	g.Group.Go("transport-watch", func(stop wait.Deadline) {
		if err := tr.Wait(stop); err != nil && !errors.Is(err, wait.ErrCancelled) {
			g.Log.Error("HTTP transport failed", "err", err)
			g.fail(err)
		}
	})
	g.frontStop = wait.NewStop(g.Clock)
	for _, f := range g.fronts {
		g.Group.Go(f.name, func(wait.Deadline) {
			defer f.ended.Open()
			f.run(g.frontStop.Deadline(), handler)
		})
	}
	g.ready.Store(true)
	info := Info{Addr: tr.Addr().String()}
	g.Log.Info("server is ready", "addr", info.Addr, "version", g.Version)
	if opts.Ready != nil {
		opts.Ready(info)
	}
	return nil
}

// fail records why a generation ended on its own and ends it.
func (g *Gen) fail(err error) {
	g.failed.Store(&err)
	g.ended.Open()
}
