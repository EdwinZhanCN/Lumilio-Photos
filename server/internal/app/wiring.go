package app

import (
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"sort"
	"strings"

	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/work"
)

// Wiring is what one unit contributes to a generation. A unit's
// internal/app/wire_<unit>.go calls Register from init, once, with its
// manifest batch (DESIGN 3.1): generations call Wire in batch order, so a
// unit can rely on what an earlier batch registered.
type Wiring struct {
	Unit  string
	Batch int
	// Wire runs once per generation, after the catalog is open and before
	// step 2. It registers what the unit adds through the methods of Gen;
	// nothing it registers runs before the step it names.
	Wire func(g *Gen) error
}

// The startup slots a unit may add to (DESIGN 8.2). Slots run in ascending
// value and never by build batch (amendment 453); step 1 (catalog), 8 (loops)
// and 9 (router) are internal/app's own, and there is no step 3. A part that
// must follow another unit's part has a slot of its own.
const (
	StepClaim     = 20 // 2: internal/app's ownership-start, then storage-svc's claims
	StepRecover   = 40 // 4: storage-svc: storage commands recovered, flags released, then the bootstrap
	StepTrash     = 51 // 5.1: trash-svc: trash journals, then restore journals
	StepWork      = 52 // 5.2: storage-svc: layout repair and work/ recovery (RecoverWork)
	StepSettle    = 60 // 6: every unit that settles what a dead process left active (order-free)
	StepReconcile = 71 // 7.1: storage-svc: reachability once
	StepStores    = 72 // 7.2: search-svc: the stores outside the catalog (the OCR index)
)

// slotName is the step number of a slot, as the startup log and failures name it.
func slotName(slot int) string {
	switch slot {
	case StepClaim:
		return "2"
	case StepRecover:
		return "4"
	case StepTrash:
		return "5.1"
	case StepWork:
		return "5.2"
	case StepSettle:
		return "6"
	case StepReconcile:
		return "7.1"
	case StepStores:
		return "7.2"
	}
	return fmt.Sprintf("?%d", slot)
}

// LoopNames is the closed list of step 8 (DESIGN 8.2). A loop that is not on
// it is refused at registration: the list is what "the periodic full scan
// runs" (INV-40) rests on.
var LoopNames = []string{
	"deriver", "dispatcher", "storage-reconciler", "capacity-monitor", "scan-periodic", "scan-watcher",
	"trash-maintenance", "upload-staging-sweep", "upload-manifest-writer", "lumen-discovery",
	"backup-periodic", "agent-janitor", "artifact-cleaner", "initial-scan-retry", "classifier-prototypes",
	"vector-index", "server-announcer", "meaning-maps",
}

var (
	registered    []Wiring
	registerError error
)

// Register adds a unit's wiring. It is called from init; a second wiring of
// one unit or a wiring with no Wire function is an error that Run returns
// before it starts anything.
func Register(w Wiring) {
	switch {
	case w.Unit == "" || w.Wire == nil:
		registerError = errors.Join(registerError, fmt.Errorf("app: wiring %q is incomplete", w.Unit))
	case slices.ContainsFunc(registered, func(o Wiring) bool { return o.Unit == w.Unit }):
		registerError = errors.Join(registerError, fmt.Errorf("app: unit %q is wired twice", w.Unit))
	default:
		registered = append(registered, w)
	}
}

func sortedWirings() []Wiring {
	out := slices.Clone(registered)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Batch != out[j].Batch {
			return out[i].Batch < out[j].Batch
		}
		return out[i].Unit < out[j].Unit
	})
	return out
}

type schemaEntry struct {
	batch int
	name  string
	sql   string
}

var schemaTable []schemaEntry

// RegisterSchema adds the schema.sql of a store (its package's Schema) at the
// batch of the build unit that made it; catalog.Open receives them in batch
// order, ties by name (DESIGN 4.2). The same name twice with the same text is
// one entry; with other text it is an error Run returns.
func RegisterSchema(batch int, name, sql string) {
	for _, e := range schemaTable {
		if e.name == name {
			if e.sql != sql {
				registerError = errors.Join(registerError, fmt.Errorf("app: schema %q registered with two texts", name))
			}
			return
		}
	}
	schemaTable = append(schemaTable, schemaEntry{batch, name, sql})
}

func orderedSchemas() []string {
	t := slices.Clone(schemaTable)
	sort.SliceStable(t, func(i, j int) bool {
		if t[i].batch != t[j].batch {
			return t[i].batch < t[j].batch
		}
		return t[i].name < t[j].name
	})
	out := make([]string, len(t))
	for i, e := range t {
		out[i] = e.sql
	}
	return out
}

type step struct {
	n    int
	name string
	fn   func(dl wait.Deadline) error
}

type loop struct {
	name string
	fn   func(stop wait.Deadline)
}

type front struct {
	name  string
	run   func(stop wait.Deadline, h http.Handler)
	ended *wait.Gate
}

type namedStop struct {
	name string
	fn   func(dl wait.Deadline) error
}

// Step adds a named startup step to a slot. Slots run in ascending value;
// entries of one slot run in the order they were added (batch order); the
// first failure ends startup. A value that is not one of the seven slots is
// refused.
func (g *Gen) Step(slot int, name string, fn func(dl wait.Deadline) error) error {
	switch slot {
	case StepClaim, StepRecover, StepTrash, StepWork, StepSettle, StepReconcile, StepStores:
	default:
		return fmt.Errorf("app: %s: there is no startup slot %d to add to", name, slot)
	}
	g.steps = append(g.steps, step{slot, name, fn})
	return nil
}

// Loop adds a step 8 loop by its name on LoopNames.
func (g *Gen) Loop(name string, fn func(stop wait.Deadline)) error {
	if !slices.Contains(LoopNames, name) {
		return fmt.Errorf("app: loop %q is not on the list of DESIGN 8.2", name)
	}
	if slices.ContainsFunc(g.loops, func(l loop) bool { return l.name == name }) {
		return fmt.Errorf("app: loop %q registered twice", name)
	}
	g.loops = append(g.loops, loop{name, fn})
	return nil
}

// Deliver registers the handler of a delivery kind with the dispatcher.
func (g *Gen) Deliver(r work.Registration) error { return g.Dispatcher.Register(r) }

// Source adds a unit's deriver source (DESIGN 7.3).
func (g *Gen) Source(s work.Source) { g.sources = append(g.sources, s) }

// Repair adds a deriver repair, applied at the start of every pass.
func (g *Gen) Repair(r work.Repair) { g.repairs = append(g.repairs, r) }

// registration is one unit's registration of its operations, with the
// unit whose wiring handed it over.
type registration struct {
	unit     string
	register httpapi.Registration
}

// coreUnit is the build unit of internal/app, whose health operations the
// generation registers itself (DESIGN 9.1).
const coreUnit = "app-core"

// Register hands the generation the registration of a unit's operations:
// its http package's Register with its values bound (DESIGN 9.1, 9.3).
// Step 9 runs it on the generation's API; a nil registration stops startup
// there with the unit's name.
func (g *Gen) Register(r httpapi.Registration) {
	g.registrations = append(g.registrations, registration{unit: g.wiring, register: r})
}

// HasHost reports whether the process that started the server manages it: it
// gave a token, so the host interface is served.
func (g *Gen) HasHost() bool { return g.hostToken != "" }

// RegisterHost adds a unit's routes to the host interface, which is served
// only when HasHost.
func (g *Gen) RegisterHost(routes ...httpapi.HostRoute) {
	g.hostRoutes = append(g.hostRoutes, routes...)
}

// bound is every registration step 9 hands httpapi.Bind: the health and
// identity operations of internal/app first, then the units' in wiring order.
func (g *Gen) bound() []registration {
	return append([]registration{
		{unit: coreUnit, register: g.registerHealth},
		{unit: coreUnit, register: g.registerIdentity},
	}, g.registrations...)
}

// Front adds another way into the generation's HTTP edge than the listener of
// the manifest: run serves h from step 9 on, when that listener answers, until
// stop ends, and returns once nothing is served anymore. Shutdown ends it
// before it quiesces anything.
func (g *Gen) Front(name string, run func(stop wait.Deadline, h http.Handler)) {
	g.fronts = append(g.fronts, front{name: name, run: run, ended: wait.NewGate()})
}

// Quiescer adds a command fence of DESIGN 8.3 (the backup journal, trash
// operations): fn refuses later commands and waits until none runs, within dl.
// Shutdown calls it again until it returns nil.
func (g *Gen) Quiescer(name string, fn func(dl wait.Deadline) error) {
	g.quiescers = append(g.quiescers, namedStop{name, fn})
}

// Closer adds a store outside the catalog (the OCR index): shutdown closes it
// after the loops are stopped and before the join.
func (g *Gen) Closer(name string, fn func(dl wait.Deadline) error) {
	g.closers = append(g.closers, namedStop{name, fn})
}

// SetOriginPolicy installs the origin policy: auth.Origin, auth.TrustedSessionOrigin
// and auth.OriginConfig with the manifest bound (DESIGN 9.2, amendment 432),
// which the auth wiring owns because app-core is not built after auth-core.
func (g *Gen) SetOriginPolicy(p httpapi.OriginPolicy) { g.origin = p }

// SetReady sets the bootstrap-phase read of the Initialized guard.
func (g *Gen) SetReady(fn func(dl wait.Deadline) (bool, error)) { g.gate.Ready = fn }

// SetAuthenticate sets the verification of a Bearer access token.
func (g *Gen) SetAuthenticate(fn func(dl wait.Deadline, token string) (httpapi.Principal, error)) {
	g.gate.Authenticate = fn
}

// SetAgentEnabled sets the read of the agent setting behind the AgentEnabled guard.
func (g *Gen) SetAgentEnabled(fn func(dl wait.Deadline) (bool, error)) { g.gate.AgentEnabled = fn }

// RequestRestart ends the generation without ending the process: the restore
// command calls it once its marker is durable, and Run then applies the
// restore and starts the next generation (DESIGN 8.1).
func (g *Gen) RequestRestart() {
	g.restart.Store(true)
	g.ended.Open()
}

func joinNames(ns []string) string { return strings.Join(ns, ", ") }

// Provide hands a value to the later wirings of this generation, keyed by its
// type (DESIGN 3.1, 8.2; amendment 454). A second Provide of one type in a
// generation is refused; the value dies with the Gen.
func Provide[T any](g *Gen, v T) error {
	t := reflect.TypeFor[T]()
	if _, ok := g.provided[t]; ok {
		return fmt.Errorf("app: %s is provided twice", t.String())
	}
	if g.provided == nil {
		g.provided = map[reflect.Type]any{}
	}
	g.provided[t] = v
	return nil
}

// Provided reads what an earlier wiring of this generation provided for T. A
// type nobody provided is refused: the wiring returns the error and the
// generation ends before step 2.
func Provided[T any](g *Gen) (T, error) {
	t := reflect.TypeFor[T]()
	v, ok := g.provided[t]
	if !ok {
		var zero T
		return zero, fmt.Errorf("app: nothing provides %s to this wiring", t.String())
	}
	tv, ok := v.(T)
	if !ok {
		var zero T
		return zero, fmt.Errorf("app: the value provided for %v has another type", t)
	}
	return tv, nil
}
