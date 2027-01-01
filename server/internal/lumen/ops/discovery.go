// Package ops runs the inference node integration: it is the one importer of
// the Lumen SDK (INV-76). Discovery wraps the Home Native client behind
// Client, and its Run is the `lumen-discovery` loop.
//
// legacy: server/internal/lumen/service.go.
package ops

import (
	"log/slog"
	"strings"

	lumenconfig "github.com/edwinzhancn/lumen-sdk/pkg/config"
	"github.com/edwinzhancn/lumen-sdk/pkg/discovery"
	"github.com/edwinzhancn/lumen-sdk/pkg/homenative"
	pb "github.com/edwinzhancn/lumen-sdk/proto/home_native/v2"

	"lumilio.dev/server/internal/config"
	"lumilio.dev/server/internal/kernel/cell"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/lumen"
)

// Config is what a Discovery is made from.
type Config struct {
	Lumen config.LumenConfig
	// ExternalURL is where an External is served, when the process that
	// started the server does the mDNS: the SDK then does none.
	ExternalURL string
	Clock       clock.Clock
	Log         *slog.Logger
}

// Discovery is the Client of a server. When the integration is off it
// holds no SDK client and answers as lumen.Disabled does (INV-74); when it is
// on, nothing waits for a node until Run, so no startup step does.
type Discovery struct {
	client   *homenative.Client // nil when disabled
	disabled Disabled
	external bool // the broker source is an External
	clock    clock.Clock
	log      *slog.Logger
	// meter counts what the nodes finish, for their rates.
	meter *cell.Cell[*lumen.Meter]
}

var _ Client = (*Discovery)(nil)

// New builds the client over the discovery sources the manifest enables. The
// SDK defaults and its environment loading are never used: every field is
// mapped from the manifest (legacy: buildLumenDiscoveryConfig). The SDK
// receives a zap logger over the lumen slog logger, so its own lines reach the
// process logs (DESIGN 12, amendment 460).
func New(cfg Config) (*Discovery, error) {
	log := cfg.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	d := &Discovery{
		disabled: Disabled{Clock: cfg.Clock}, external: cfg.ExternalURL != "", clock: cfg.Clock, log: log,
		meter: cell.New(lumen.NewMeter(cfg.Clock.Now())),
	}
	if !cfg.Lumen.DiscoveryEnabled {
		log.Info("lumen ML integration disabled by config; media management runs without external ML")
		return d, nil
	}
	sdk := sdkConfig(cfg.Lumen)
	if d.external {
		sdk.MDNSEnabled, sdk.BrokerURL = false, cfg.ExternalURL
	}
	c, err := homenative.NewClient(sdk, sdkLogger(log))
	if err != nil {
		return nil, wrapNew(err)
	}
	d.client = c
	return d, nil
}

func sdkConfig(l config.LumenConfig) lumenconfig.DiscoveryConfig {
	return lumenconfig.DiscoveryConfig{
		Enabled: l.DiscoveryEnabled, ServiceType: l.DiscoveryServiceType, Domain: l.DiscoveryDomain,
		DeploymentID: l.DeploymentID, ResolveTimeout: l.ResolveTimeout, ConnectTimeout: l.ConnectTimeout,
		ScanInterval: l.ScanInterval, MDNSEnabled: l.DiscoveryMDNSEnabled,
		BrokerURL: strings.TrimSpace(l.DiscoveryHubURL), StaticNodes: append([]string(nil), l.DiscoveryStaticNodes...),
	}
}

type newError struct{ err error }

func (e newError) Error() string { return "create lumen client: " + e.err.Error() }
func (e newError) Unwrap() error { return e.err }

func wrapNew(err error) error { return newError{err} }

// Enabled reports whether an SDK client backs this Discovery.
func (d *Discovery) Enabled() bool { return d.client != nil }

// Run is the `lumen-discovery` loop: it starts discovery, which returns when
// the first node lists an offering or the connect timeout passes (the one wait
// of the integration, in this goroutine and never in a startup step), keeps it
// running until stop, then closes the client. A disabled Discovery returns at
// once.
func (d *Discovery) Run(stop wait.Deadline) {
	if d.client == nil {
		return
	}
	ctx, cancel := stop.Context()
	defer cancel()
	if err := d.client.Start(ctx); err != nil && stop.Err() == nil {
		d.log.Warn("lumen discovery did not start", "error", err)
	}
	var never wait.Signal
	_ = never.Waiter().Wait(stop)
	if err := d.client.Close(); err != nil {
		d.log.Warn("failed to close lumen client", "error", err)
	}
}

// Available reports whether a usable node offers the task.
func (d *Discovery) Available(task string) bool {
	if d.client == nil {
		return false
	}
	sel, ok := lumen.TaskSelector(task)
	return ok && d.client.Available(sel.Contract, homenative.Selector{Attributes: sel.Attributes})
}

// Snapshot captures backends and nodes at one time.
func (d *Discovery) Snapshot() lumen.Snapshot {
	if d.client == nil {
		return d.disabled.Snapshot()
	}
	statuses := d.client.DiscoveryStatuses()
	snap := lumen.Snapshot{
		CapturedAt: d.clock.Now().UTC(),
		Backends:   make([]lumen.Backend, 0, len(statuses)),
	}
	states := make([]lumen.State, 0, len(statuses))
	for _, s := range statuses {
		states = append(states, lumen.State(s.State))
		b := backend(s)
		b.Source = d.source(b.Source)
		snap.Backends = append(snap.Backends, b)
	}
	snap.State = lumen.Fold(states)
	nodes := d.client.Nodes()
	snap.Nodes = make([]lumen.Node, 0, len(nodes))
	for _, n := range nodes {
		out := node(n)
		out.RatePerMinute = cell.Do(d.meter, func(m **lumen.Meter) *float64 { return (*m).Rate(out.ID, snap.CapturedAt) })
		for i, s := range out.Sources {
			out.Sources[i] = d.source(s)
		}
		snap.Nodes = append(snap.Nodes, out)
	}
	return snap
}

// finished counts one finished request on an image for the rate of the node that
// served it.
func (d *Discovery) finished(task string, model lumen.ModelRef) {
	nodes := d.client.Nodes()
	described := make([]lumen.Node, len(nodes))
	for i, n := range nodes {
		described[i] = node(n)
	}
	servers, now := lumen.Servers(described, task, model), d.clock.Now()
	cell.Do(d.meter, func(m **lumen.Meter) struct{} {
		(*m).Finished(servers, task, now)
		return struct{}{}
	})
}

// source is the name a source is shown by: nodes that came through an External
// were found with mDNS, whoever did it.
func (d *Discovery) source(name string) string {
	if d.external && name == sourceBroker {
		return sourceMDNS
	}
	return name
}

func backend(s discovery.ResolverStatus) lumen.Backend {
	return lumen.Backend{
		Source: s.Source, State: lumen.State(s.State),
		LastScanStartedAt: s.LastScanStartedAt, LastScanCompletedAt: s.LastScanCompletedAt,
		LastScanSucceededAt: s.LastScanSucceededAt, NextScanAt: s.NextScanAt,
		ConsecutiveFailures: s.ConsecutiveFailures, LastErrorCode: s.LastErrorCode,
		MatchedCount: s.MatchedCount, RejectedCount: s.RejectedCount, LastOutcome: string(s.LastOutcome),
	}
}

func node(n homenative.Node) lumen.Node {
	out := lumen.Node{
		ID: n.ID, Address: n.Address, Sources: append([]string(nil), n.Sources...), LastObserved: n.LastObserved,
		Described: n.Descriptor != nil, Version: n.Descriptor.GetNode().GetSoftware(),
		Problem: n.Problem, LastError: n.LastError,
	}
	for _, o := range n.Descriptor.GetOfferings() {
		out.Offerings = append(out.Offerings, offering(o))
	}
	return out
}

func offering(o *pb.Offering) lumen.Offering {
	attrs := make(map[string]string, len(o.GetAttributes()))
	for k, v := range o.GetAttributes() {
		attrs[k] = v
	}
	return lumen.Offering{Contract: o.GetContract(), Model: o.GetModel().GetId(), Attributes: attrs}
}
