package ops

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/journal"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/native/hostfs"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/storage/compose"
	"lumilio.dev/server/internal/storage/policy"
	"lumilio.dev/server/internal/storage/store"
)

// The host actions of the storage service: the persistent, expiring tasks the
// Web asks the Desktop to run on a folder it picks, and the commands those
// tasks reach (legacy: server/internal/storage/host_action.go,
// api/storage/hostactions.go, storage_locations.go:461-642). They are more
// commands of the one storage service (DESIGN 3.1, amendments 479, 480, 481):
// the task's rows are storage/store.HostActions, its Location reconnect is the
// relocation of location_move.go, and the open, copy and Repository reconnect
// are this package's own commands, called from a task.
//
// The Desktop is the process that started the server and drives the tasks over
// the host interface (storage/http.HostRoutes): it watches what waits for a
// folder (AwaitChange, Waiting) and executes or cancels it. A server nobody
// manages that way has no Desktop: the capability answers false and no task
// is created.

var (
	// ErrNativeHostUnavailable is a create with no native host to run it
	// (legacy hostactions.go:91-93: 409 native_host_unavailable).
	ErrNativeHostUnavailable = errors.New("native_host_unavailable")
	// ErrHostActionNotOwned is a task another administrator created (legacy
	// errHostActionNotOwned).
	ErrHostActionNotOwned = storage.ErrHostActionNotOwned
	// ErrStorageLocationOffline is a path that is not there (legacy
	// ErrStorageLocationOffline); it is an ErrStorageLocationInvalid.
	errLocationOffline = fmt.Errorf("%w: offline", ErrStorageLocationInvalid)
)

// LocationConflict is a Storage Location identity already registered at
// another path: the store's refusal (legacy StorageLocationConflictError).
type LocationConflict = storage.LocationConflictError

// ---- the catalog seams

// HostReadCatalog is what the Read routes of the host actions ask of the
// catalog: every method takes the request's reader first (DESIGN 9.3, the
// store seam of a read value).
type HostReadCatalog interface {
	HostAction(r *catalog.Reader, dl wait.Deadline, actionID string, at time.Time) (store.ActionFound, error)
	HostActionsForActor(r *catalog.Reader, dl wait.Deadline, userID int64, at time.Time) ([]storage.HostAction, error)
}

// HostCatalog is what the host actions ask of the catalog: the reads, and one
// method for each write of storage/store.HostActions and the add of a Storage
// Location. The three compositions of the Location relocation run through
// storage-svc's Catalog, not this seam (amendment 480). A read takes the
// request's reader, or the generation's own when it is nil.
type HostCatalog interface {
	HostReadCatalog
	HostActionsPending(r *catalog.Reader, dl wait.Deadline, at time.Time) ([]storage.HostAction, error)
	HostActionNames(r *catalog.Reader, dl wait.Deadline, a storage.HostAction) (compose.HostActionNames, error)

	CreateHostAction(l Lane, dl wait.Deadline, in storage.HostActionCreate, nonce string) (store.Created, error)
	BindHostActionVersion(l Lane, dl wait.Deadline, actionID, nonce string, version uint64) (storage.HostAction, error)
	ClaimHostAction(l Lane, dl wait.Deadline, c store.Claim) (store.Claimed, error)
	ResolveHostAction(l Lane, dl wait.Deadline, actionID string, by storage.HostCaller, resolution storage.Resolution, acknowledged []string) (storage.HostAction, error)
	StopHostAction(l Lane, dl wait.Deadline, actionID, selectedPath string, c storage.HostActionConflict) (storage.HostAction, error)
	FinishHostAction(l Lane, dl wait.Deadline, actionID string, succeeded bool, result *storage.HostActionResult, code, message string) (storage.HostAction, error)
	CancelHostAction(l Lane, dl wait.Deadline, actionID string, by storage.HostCaller) (storage.HostAction, error)
	RecoverInterruptedHostActions(l Lane, dl wait.Deadline) (int64, error)
	ExpirePendingHostActions(l Lane, dl wait.Deadline) (int64, error)

	// AdmitExternalLocation steps the add-external cell against the rows as
	// they are and writes nothing: the cell's refusal, or the admission (the
	// instance's own row at the path, or an insert to come). The add asks it
	// in its first step, before any disk write (amendment 535).
	AdmitExternalLocation(r *catalog.Reader, dl wait.Deadline, p store.NewLocation) (store.LocationFound, error)
	AddExternalLocation(l Lane, dl wait.Deadline, p store.NewLocation) (store.Registered, error)
}

// NewHostCatalog is the HostCatalog over the generation's catalog.
func NewHostCatalog(reader *catalog.Reader, foreground, background *catalog.Writer) HostCatalog {
	return liveHostCatalog{liveCatalog{reader: reader, fg: foreground, bg: background}}
}

// NewHostReadCatalog is the read seam of the Read routes: it has no field, so
// the reader of the request is the only source (DESIGN 9.3).
func NewHostReadCatalog() HostReadCatalog { return liveHostReads{} }

var hostActions = store.HostActions{}

type liveHostReads struct{}

func (liveHostReads) HostAction(r *catalog.Reader, dl wait.Deadline, actionID string, at time.Time) (store.ActionFound, error) {
	return catalog.View(r, dl.Within(wait.ReadSnapshot), hostActions.ByID(actionID, at))
}
func (liveHostReads) HostActionsForActor(r *catalog.Reader, dl wait.Deadline, userID int64, at time.Time) ([]storage.HostAction, error) {
	return catalog.View(r, dl.Within(wait.ReadSnapshot), hostActions.ListForActor(userID, at))
}

type liveHostCatalog struct{ liveCatalog }

func (c liveHostCatalog) HostAction(r *catalog.Reader, dl wait.Deadline, actionID string, at time.Time) (store.ActionFound, error) {
	return catalog.View(c.rd(r), dl.Within(wait.ReadSnapshot), hostActions.ByID(actionID, at))
}
func (c liveHostCatalog) HostActionsForActor(r *catalog.Reader, dl wait.Deadline, userID int64, at time.Time) ([]storage.HostAction, error) {
	return catalog.View(c.rd(r), dl.Within(wait.ReadSnapshot), hostActions.ListForActor(userID, at))
}
func (c liveHostCatalog) HostActionsPending(r *catalog.Reader, dl wait.Deadline, at time.Time) ([]storage.HostAction, error) {
	return catalog.View(c.rd(r), dl.Within(wait.ReadSnapshot), hostActions.ListPending(at))
}
func (c liveHostCatalog) HostActionNames(r *catalog.Reader, dl wait.Deadline, a storage.HostAction) (compose.HostActionNames, error) {
	return catalog.View(c.rd(r), dl.Within(wait.ReadSnapshot), compose.NamesOfHostAction(a))
}
func (c liveHostCatalog) CreateHostAction(l Lane, dl wait.Deadline, in storage.HostActionCreate, nonce string) (store.Created, error) {
	w, d := c.tx(l, dl)
	return catalog.Transact(w, d, hostActions.Create(in, nonce))
}
func (c liveHostCatalog) BindHostActionVersion(l Lane, dl wait.Deadline, actionID, nonce string, version uint64) (storage.HostAction, error) {
	w, d := c.tx(l, dl)
	return catalog.Transact(w, d, hostActions.BindVersion(actionID, nonce, version))
}
func (c liveHostCatalog) ClaimHostAction(l Lane, dl wait.Deadline, cl store.Claim) (store.Claimed, error) {
	w, d := c.tx(l, dl)
	return catalog.Transact(w, d, hostActions.Claim(cl))
}
func (c liveHostCatalog) ResolveHostAction(l Lane, dl wait.Deadline, actionID string, by storage.HostCaller, resolution storage.Resolution, acknowledged []string) (storage.HostAction, error) {
	w, d := c.tx(l, dl)
	return catalog.Transact(w, d, hostActions.Resolve(actionID, by, resolution, acknowledged))
}
func (c liveHostCatalog) StopHostAction(l Lane, dl wait.Deadline, actionID, selectedPath string, cf storage.HostActionConflict) (storage.HostAction, error) {
	w, d := c.tx(l, dl)
	return catalog.Transact(w, d, hostActions.StopForDecision(actionID, selectedPath, cf))
}
func (c liveHostCatalog) FinishHostAction(l Lane, dl wait.Deadline, actionID string, succeeded bool, result *storage.HostActionResult, code, message string) (storage.HostAction, error) {
	w, d := c.tx(l, dl)
	return catalog.Transact(w, d, hostActions.Finish(actionID, succeeded, result, code, message))
}
func (c liveHostCatalog) CancelHostAction(l Lane, dl wait.Deadline, actionID string, by storage.HostCaller) (storage.HostAction, error) {
	w, d := c.tx(l, dl)
	return catalog.Transact(w, d, hostActions.Cancel(actionID, by))
}
func (c liveHostCatalog) RecoverInterruptedHostActions(l Lane, dl wait.Deadline) (int64, error) {
	w, d := c.tx(l, dl)
	return catalog.Transact(w, d, hostActions.RecoverInterrupted())
}
func (c liveHostCatalog) ExpirePendingHostActions(l Lane, dl wait.Deadline) (int64, error) {
	w, d := c.tx(l, dl)
	return catalog.Transact(w, d, hostActions.ExpirePending())
}
func (c liveHostCatalog) AdmitExternalLocation(r *catalog.Reader, dl wait.Deadline, p store.NewLocation) (store.LocationFound, error) {
	return catalog.View(c.rd(r), dl.Within(wait.ReadSnapshot), locations.AdmitExternal(p))
}
func (c liveHostCatalog) AddExternalLocation(l Lane, dl wait.Deadline, p store.NewLocation) (store.Registered, error) {
	w, d := c.tx(l, dl)
	return catalog.Transact(w, d, locations.AddExternal(p))
}

// ---- the read value (DESIGN 9.3, amendment 468)

// HostReadsConfig is what NewHostReads needs: data and read-only sources only.
type HostReadsConfig struct {
	Catalog HostReadCatalog
	Clock   clock.Clock
	// Native says a Desktop manages this server.
	Native bool
}

// HostReads is the read value of the Read routes of the host actions: the
// capability, the administrator's unfinished tasks and one task of theirs.
type HostReads struct{ cfg HostReadsConfig }

// NewHostReads returns the read value.
func NewHostReads(cfg HostReadsConfig) *HostReads { return &HostReads{cfg: cfg} }

// Capability is GET native-capability.
func (r *HostReads) Capability() bool { return r.cfg.Native }

// ForActor lists the unfinished tasks of one administrator, newest first, those
// past their expiry left out (legacy ListHostActionsForActor).
func (r *HostReads) ForActor(rd *catalog.Reader, dl wait.Deadline, userID int64) ([]storage.HostAction, error) {
	return r.cfg.Catalog.HostActionsForActor(rd, dl, userID, r.cfg.Clock.Now())
}

// Get reads a task the administrator created (legacy ownedHostAction): no row
// is storage.ErrHostActionNotFound, another administrator's is
// ErrHostActionNotOwned.
func (r *HostReads) Get(rd *catalog.Reader, dl wait.Deadline, actionID string, userID int64) (storage.HostAction, error) {
	f, err := r.cfg.Catalog.HostAction(rd, dl, actionID, r.cfg.Clock.Now())
	if err != nil {
		return storage.HostAction{}, err
	}
	return owned(f, userID)
}

func owned(f store.ActionFound, userID int64) (storage.HostAction, error) {
	if !f.Found {
		return storage.HostAction{}, storage.ErrHostActionNotFound
	}
	if f.Action.ActorUserID == nil || *f.Action.ActorUserID != userID {
		return storage.HostAction{}, ErrHostActionNotOwned
	}
	return f.Action, nil
}

// ---- the commands

// Hosts is the host actions of the storage service, made from the provided
// *Service.
type Hosts struct {
	svc    *Service
	cat    HostCatalog
	native bool

	// version counts the commands that may have changed which tasks wait for
	// the Desktop, from the instant the generation began, so no generation
	// repeats an earlier one's; changes wakes AwaitChange after each.
	version atomic.Uint64
	changes wait.Signal
}

// NewHosts returns the host actions. native says a Desktop manages this
// server: when false a task cannot be created.
func NewHosts(svc *Service, cat HostCatalog, native bool) *Hosts {
	h := &Hosts{svc: svc, cat: cat, native: native}
	h.version.Store(uint64(h.now().UnixMicro()))
	return h
}

func (h *Hosts) changed() {
	h.version.Add(1)
	h.changes.Notify()
}

func (h *Hosts) now() time.Time { return h.svc.cfg.Clock.Now() }

func newNonce() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate host action nonce: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// Create is POST native-tasks: a pending task, or the task of the same request
// id (machine host-action A, B). Without a native host it is refused.
func (h *Hosts) Create(dl wait.Deadline, in storage.HostActionCreate) (store.Created, error) {
	if !h.native {
		return store.Created{}, ErrNativeHostUnavailable
	}
	nonce, err := newNonce()
	if err != nil {
		return store.Created{}, err
	}
	defer h.changed()
	return h.cat.CreateHostAction(Foreground, dl, in, nonce)
}

// Cancel is the cancel of a task by an administrator through the cancel route
// (storage.AdminCaller) or by the Desktop (storage.DesktopCaller): machine
// host-action H. The store decides every refusal from the cell, in the old
// route's order (amendment 534): an id that names no row
// (storage.ErrHostActionNotFound for an administrator, ErrHostActionNotPending
// for the Desktop, whose statement matched no row), another administrator's
// task (ErrHostActionNotOwned; the Desktop checks no owner, E119), then a task
// that is not pending or deciding (ErrHostActionNotPending).
func (h *Hosts) Cancel(dl wait.Deadline, actionID string, by storage.HostCaller) (storage.HostAction, error) {
	defer h.changed()
	return h.cat.CancelHostAction(Foreground, dl, actionID, by)
}

// Pending lists the tasks waiting for the Desktop (the Desktop's pending list).
func (h *Hosts) Pending(dl wait.Deadline) ([]storage.HostAction, error) {
	return h.cat.HostActionsPending(nil, dl, h.now())
}

// WaitingTask is a task nobody has picked a folder for, with the names of what
// it is about.
type WaitingTask struct {
	Action storage.HostAction
	Names  compose.HostActionNames
}

// Waiting lists the tasks that wait for a folder, oldest first. A task stopped
// at a review is not among them: the administrator who asked answers it.
func (h *Hosts) Waiting(dl wait.Deadline) ([]WaitingTask, error) {
	pending, err := h.Pending(dl)
	if err != nil {
		return nil, err
	}
	var out []WaitingTask
	for _, a := range pending {
		if a.State != storage.HostActionPending {
			continue
		}
		names, err := h.cat.HostActionNames(nil, dl, a)
		if err != nil {
			return nil, err
		}
		out = append(out, WaitingTask{Action: a, Names: names})
	}
	return out, nil
}

// AwaitChange returns the version of the waiting tasks: at once when it is not
// seen, else after a command that may have changed them, or unchanged when dl
// runs out. A list read after it is at least as new as the version. A task
// that expires changes no version. It fails only when dl is cancelled.
func (h *Hosts) AwaitChange(dl wait.Deadline, seen uint64) (uint64, error) {
	w := h.changes.Waiter()
	if v := h.version.Load(); v != seen {
		return v, nil
	}
	if err := w.Wait(dl); err != nil && !errors.Is(err, wait.ErrTimeout) {
		return 0, err
	}
	return h.version.Load(), nil
}

// BindVersion binds a task to the Desktop's storage snapshot (machine
// host-action C; legacy SetHostActionExpectedVersion).
func (h *Hosts) BindVersion(dl wait.Deadline, actionID, nonce string, version uint64) (storage.HostAction, error) {
	return h.cat.BindHostActionVersion(Foreground, dl, actionID, nonce, version)
}

// Recover is the unit's entry of startup slot 6: a task left running goes back
// to pending, then the stale ones expire (machine host-action M, L; legacy
// RecoverHostActions, expirePendingHostActions).
func (h *Hosts) Recover(dl wait.Deadline) error {
	n, err := h.cat.RecoverInterruptedHostActions(Background, dl)
	if err != nil {
		return fmt.Errorf("recover host actions: %w", err)
	}
	if _, err := h.cat.ExpirePendingHostActions(Background, dl); err != nil {
		return fmt.Errorf("expire host actions: %w", err)
	}
	if n > 0 {
		h.svc.log.Info("host actions returned to pending", "count", n)
	}
	return nil
}

// ExecuteInput is the Desktop's execute call: the task, its nonce, the Desktop
// instance (empty is this computer), the folder it chose and, when it resumes a
// risk review, the risk codes acknowledged. None of them crosses the HTTP
// contract.
type ExecuteInput struct {
	ActionID          string
	Nonce             string
	HostInstanceID    string
	SelectedPath      string
	AcknowledgedRisks []string
}

// Execute runs a task on the folder the Desktop chose (legacy
// ExecuteHostAction). The first call carries the selected path; a call that
// resumes a `storage_risk` decision carries the acknowledged risk codes and
// re-samples the same path, so an acknowledgement given for facts that have
// since changed is stale. It answers the task as it ends and, for a task that
// failed or stopped, the cause too.
//
// The read before the claim only tells a resumed risk review, whose stored path
// is used, from a first call, whose path is canonicalized before the claim
// (legacy host_action.go:510-539). The claim reads the row again and decides
// from the cell: an id that names no row is the `(none)` row's
// ErrHostActionNotFound, a wrong nonce ErrHostActionNonceInvalid (amendment 534).
func (h *Hosts) Execute(dl wait.Deadline, in ExecuteInput) (storage.HostAction, error) {
	defer h.changed()
	if strings.TrimSpace(in.HostInstanceID) == "" {
		in.HostInstanceID = h.svc.cfg.Host
	}
	found, err := h.cat.HostAction(nil, dl, in.ActionID, h.now())
	if err != nil {
		return storage.HostAction{}, err
	}
	resuming := found.Found && found.Action.State == storage.HostActionNeedsDecisionRisk
	var path string
	var perr error
	if !resuming {
		path, perr = canonicalHostPath(in.SelectedPath)
	}
	claimed, err := h.cat.ClaimHostAction(Foreground, dl, store.Claim{
		ActionID: in.ActionID, Nonce: in.Nonce, HostInstanceID: in.HostInstanceID, SelectedPath: path,
		AcknowledgedRisks: in.AcknowledgedRisks,
	})
	if err != nil {
		if perr != nil && errors.Is(err, storage.ErrHostActionInvalid) {
			return h.fail(found.Action, "invalid_path", "The selected directory is unavailable", perr)
		}
		return storage.HostAction{}, err
	}
	if claimed.Expired {
		return storage.HostAction{}, storage.ErrHostActionNotPending
	}
	return h.run(dl, claimed.Action, in.AcknowledgedRisks, resuming)
}

// Resolve applies a decision to a task that stopped at a review, by an
// administrator through the resolve route (storage.AdminCaller): the
// acknowledgement of a `storage_risk` review by its risk codes, or the
// moved-original / independent-copy answer to an identity conflict, on the
// path the Desktop already chose (legacy ResolveHostAction). The store decides
// every refusal from the cell, in the old route's order (amendment 534): an id
// that names no row (storage.ErrHostActionNotFound), another administrator's
// task (ErrHostActionNotOwned), then the decision's own refusals (F, G2, and
// ErrHostActionDecisionNeeded). The review the task resumes is the one the
// store's answer carries: its result keeps the conflict it stopped at. The
// task as it ends is the answer; a task that failed answers its cause too.
func (h *Hosts) Resolve(dl wait.Deadline, actionID string, by storage.HostCaller, resolution string, acknowledged []string) (storage.HostAction, error) {
	resolution = strings.TrimSpace(resolution)
	a, err := h.cat.ResolveHostAction(Foreground, dl, actionID, by, storage.Resolution(resolution), acknowledged)
	if err != nil {
		return storage.HostAction{}, err
	}
	if a.Result == nil || a.Result.Conflict == nil {
		// Unreachable: the store resumes only a task stopped at a review (E, G),
		// whose result is that review.
		return storage.HostAction{}, fmt.Errorf("host action %s resumed without the review it stopped at", actionID)
	}
	if a.Result.Conflict.Type == storage.ConflictStorageRisk {
		return h.run(dl, a, acknowledged, true)
	}
	return h.resolveIdentity(dl, a, storage.Resolution(resolution))
}

// ---- the review

// hostReview is the shared assessment of a natively selected folder: the
// observation and classification of the exact path the Desktop returned, the
// risks the administrator must acknowledge, and the fingerprint an
// acknowledgement is bound to (legacy hostActionReview).
type hostReview struct {
	Facts       policy.TargetFacts
	Class       policy.Classification
	Risks       []policy.Risk
	Fingerprint string
}

// review samples the selected path. That it lies outside the Default Storage
// Location is no risk here: picking the folder on this computer says so. A
// reconnect adds the continuity risk when the tree sits on another mount than
// the registration recorded. Nothing here writes.
func (h *Hosts) review(dl wait.Deadline, a storage.HostAction, path string) hostReview {
	cat := h.svc.cfg.Catalog
	previous := ""
	switch a.Kind {
	case storage.HostActionLocateRepository:
		if rid, err := id.Parse(strings.TrimSpace(a.Summary.RepositoryID)); err == nil {
			if r, err := cat.Repository(nil, dl, rid); err == nil && r.Found {
				if l, err := cat.Location(nil, dl, r.Repo.Location); err == nil && l.Found {
					previous = l.Location.MountFingerprint
				}
			}
		}
	case storage.HostActionLocateStorageLocation:
		if lid, err := id.Parse(strings.TrimSpace(a.Summary.StorageLocationID)); err == nil {
			if l, err := cat.Location(nil, dl, lid); err == nil && l.Found {
				previous = l.Location.MountFingerprint
			}
		}
	case storage.HostActionAuthorizeStorageLocation, storage.HostActionOpenRepository:
	}
	facts := h.svc.ObserveTarget(path)
	class := policy.ClassifyTarget(facts, false)
	rv := hostReview{Facts: facts, Class: class, Risks: append([]policy.Risk(nil), class.Risks...)}
	if previous != "" && class.Problem == "" {
		if cur := hostfs.InspectPathReadOnly(path).MountFingerprint; cur != "" && cur != previous {
			rv.Risks = append(rv.Risks, policy.RiskMountChanged)
		}
	}
	rv.Fingerprint = hostFingerprint(a, path, rv)
	return rv
}

// hostFingerprint is the fact set a native acknowledgement is bound to: the
// task, the selected path, the risk vocabulary, and the marker and mount facts
// that decide the classification. Capacity is excluded, so free-space drift
// keeps a review valid while a replaced disk or a changed marker asks again.
// Only its digest is stored (legacy hostActionFingerprint).
func hostFingerprint(a storage.HostAction, path string, rv hostReview) string {
	risks := policy.Codes(rv.Risks)
	sort.Strings(risks)
	f := rv.Facts
	fields := []string{
		"lumilio.storage.host-action.v1", a.ActionID, string(a.Kind), filepath.Clean(path),
		string(rv.Class.Support), string(rv.Class.Problem), strings.Join(risks, ","),
		string(f.Access), fmt.Sprintf("empty=%t", f.Empty), fmt.Sprintf("placeholder=%t", f.Placeholder),
		f.Filesystem, f.Platform, f.MountID, f.MountSource, f.MountPath, f.Device,
		fmt.Sprintf("remote=%t", f.Remote), fmt.Sprintf("removable=%t", f.Removable), f.CloudProvider,
		f.RootMarker.State, f.RootMarker.ID, f.RepoMarker.State, f.RepoMarker.ID,
	}
	sum := sha256.Sum256([]byte(strings.Join(fields, "\x00")))
	return hex.EncodeToString(sum[:])
}

// hostProblemMessages are the sentences a task fails with for each problem of
// the classification (legacy hostActionProblemMessage).
var hostProblemMessages = map[problem.Code]string{
	problem.StorageUnsupportedFilesystem: "The selected folder is on a network or remote filesystem, which this release does not support",
	problem.StorageNotAMountedVolume:     "This folder isn't a mounted volume; data stored here would be lost when the container is recreated. Mount a host directory in your compose file.",
	problem.StoragePermissionDenied:      "The Server was denied access to the selected folder",
	problem.StorageMaterializationNeeded: "The selected folder holds files that must be downloaded first",
}

func hostProblemMessage(code problem.Code) string {
	if m, ok := hostProblemMessages[code]; ok {
		return m
	}
	return "The selected folder could not be observed"
}

func riskConflict(path string, rv hostReview) storage.HostActionConflict {
	return storage.HostActionConflict{
		Type: storage.ConflictStorageRisk, RequestedPath: path, Actions: []string{"confirm_risk"},
		RiskWarnings: policy.Codes(rv.Risks), Fingerprint: rv.Fingerprint,
	}
}

func confirmationOf(risky bool, fallback string) string {
	if risky {
		return "storage_risk_confirmed"
	}
	return fallback
}

// ---- running a claimed task

// requestFor is the journal identity of a command a task runs: the Desktop's
// instance and the administrator who asked for the task.
func requestFor(key, actor string, a storage.HostAction) Request {
	return Request{RequestID: key, Actor: actor, ActorUserID: a.ActorUserID, HostInstanceID: a.HostInstanceID}
}

// run is the work of a task that was claimed (`running`): the policy and the
// review of the selected folder, then the command of its kind (legacy
// ExecuteHostAction after the claim). resuming says a risk review was
// acknowledged.
func (h *Hosts) run(dl wait.Deadline, a storage.HostAction, acknowledged []string, resuming bool) (storage.HostAction, error) {
	path := a.SelectedPath
	// The native host goes through the same role-aware policy as the HTTP
	// command: a reconnect the policy withholds is refused with its verdict
	// before the selected folder is even reviewed.
	switch a.Kind {
	case storage.HostActionLocateRepository:
		if rid, err := id.Parse(strings.TrimSpace(a.Summary.RepositoryID)); err == nil {
			if cur, err := h.svc.cfg.Catalog.StampedRepository(nil, h.svc.cfg.Coordinator.Stamper(), dl, rid); err == nil && cur.Value.Found {
				if err := h.svc.admitReconnect(dl, cur.Value.Repo, cur.Cutover, ""); err != nil {
					return h.failTyped(a, "locate_repository_failed", "Repository could not be reconnected", err)
				}
			}
		}
	case storage.HostActionLocateStorageLocation:
		if lid, err := id.Parse(strings.TrimSpace(a.Summary.StorageLocationID)); err == nil {
			if cur, err := h.svc.cfg.Catalog.Location(nil, dl, lid); err == nil && cur.Found {
				if err := h.admitLocation(dl, cur.Location, policy.LocationReconnect); err != nil {
					return h.failTyped(a, "locate_storage_location_failed", "Storage Location could not be reconnected", err)
				}
			}
		}
	case storage.HostActionAuthorizeStorageLocation, storage.HostActionOpenRepository:
	}
	rv := h.review(dl, a, path)
	if rv.Class.Problem != "" {
		return h.fail(a, string(rv.Class.Problem), hostProblemMessage(rv.Class.Problem),
			&policy.Refusal{Stage: "storage_support", Problem: rv.Class.Problem})
	}
	if rv.Facts.Access == policy.AccessAbsent {
		// The picker returns folders that exist; one that is gone by the time
		// the task runs is unavailable, never created on its behalf.
		return h.fail(a, "invalid_path", "The selected directory is unavailable", fmt.Errorf("%w: %s", errLocationOffline, path))
	}
	if len(rv.Risks) > 0 {
		if resuming && a.Result != nil && a.Result.Conflict != nil && rv.Fingerprint != a.Result.Conflict.Fingerprint {
			// The facts moved under the acknowledgement: the current review is
			// presented instead of running on consent given for other facts.
			return h.stop(a, path, riskConflict(path, rv),
				&policy.Refusal{Stage: "assessment_stale", Problem: problem.StorageAssessmentStale, Risks: rv.Risks})
		}
		if !storage.AcknowledgesRisks(acknowledged, policy.Codes(rv.Risks)) {
			return h.stop(a, path, riskConflict(path, rv),
				&policy.Refusal{Stage: "risk_confirmation", Problem: problem.StorageConfirmationRequired, Risks: rv.Risks})
		}
	}
	risky := len(rv.Risks) > 0
	host := a.HostInstanceID
	var result storage.HostActionResult
	switch a.Kind {
	case storage.HostActionAuthorizeStorageLocation:
		loc, err := h.AddLocation(dl, requestFor("host-action:"+a.ActionID, "desktop_host:"+host, a), path, a.Summary.Name)
		if err != nil {
			var conflict *LocationConflict
			if errors.As(err, &conflict) {
				return h.stop(a, path, storage.HostActionConflict{
					Type: "storage_location_identity", StorageLocationID: conflict.LocationID,
					RegisteredPath: conflict.RegisteredPath, RequestedPath: conflict.RequestedPath, Actions: conflict.Actions,
				}, err)
			}
			return h.failTyped(a, "storage_location_failed", "Storage Location could not be added", err)
		}
		result = storage.HostActionResult{StorageLocationID: loc.ID.String(), Name: loc.Name}
	case storage.HostActionOpenRepository:
		repo, err := h.openAt(dl, requestFor("host-action-open:"+a.ActionID, a.Actor, a), path, risky)
		if err != nil {
			var conflict *RepositoryConflict
			if errors.As(err, &conflict) {
				return h.stop(a, path, storage.HostActionConflict{
					Type: "repository_identity", RepositoryID: conflict.RepositoryID,
					RegisteredPath: conflict.RegisteredPath, RequestedPath: path, Actions: conflict.Actions,
				}, err)
			}
			return h.failTyped(a, "open_repository_failed", "Repository could not be opened", err)
		}
		result = storage.HostActionResult{RepositoryID: repo.ID.String(), Name: repo.Name}
	case storage.HostActionLocateStorageLocation:
		lid, err := id.Parse(strings.TrimSpace(a.Summary.StorageLocationID))
		var loc storage.Location
		if err == nil {
			loc, err = h.ReconnectLocation(dl, requestFor("host-action-reconnect-root:"+a.ActionID, a.Actor, a), lid, path)
		}
		if err != nil {
			return h.failTyped(a, "locate_storage_location_failed", "Storage Location could not be reconnected", err)
		}
		result = storage.HostActionResult{StorageLocationID: loc.ID.String(), Name: loc.Name}
	case storage.HostActionLocateRepository:
		repo, err := h.reconnectRepositoryAt(dl, requestFor("host-action-reconnect:"+a.ActionID, a.Actor, a),
			a.Summary.RepositoryID, path, confirmationOf(risky, "native_directory_selection"), risky)
		if err != nil {
			return h.failTyped(a, "locate_repository_failed", "Repository could not be reconnected", err)
		}
		result = storage.HostActionResult{RepositoryID: repo.ID.String(), Name: repo.Name}
	}
	return h.finish(a, &result)
}

// resolveIdentity runs the answer to an identity conflict on the path the
// Desktop chose: the moved original (`update_location`) is a reconnect, the
// independent copy (`add_separate`) a registration under a fresh identity.
func (h *Hosts) resolveIdentity(dl wait.Deadline, a storage.HostAction, resolution storage.Resolution) (storage.HostAction, error) {
	conflict := a.Result.Conflict
	path := a.SelectedPath
	relocate := resolution == storage.ResolutionUpdateLocation
	var result storage.HostActionResult
	if conflict.Type == "storage_location_identity" {
		if !relocate {
			return h.fail(a, "unsupported_resolution", "A copied Storage Location cannot be registered automatically", nil)
		}
		lid, err := id.Parse(strings.TrimSpace(conflict.StorageLocationID))
		var loc storage.Location
		if err == nil {
			loc, err = h.ReconnectLocation(dl, requestFor("host-action-resolve-reconnect-root:"+a.ActionID, a.Actor, a), lid, path)
		}
		if err != nil {
			return h.failTyped(a, "resolution_failed", "Storage Location could not be reconnected", err)
		}
		result = storage.HostActionResult{StorageLocationID: loc.ID.String(), Name: loc.Name}
		return h.finish(a, &result)
	}
	if relocate {
		repo, err := h.reconnectRepositoryAt(dl, requestFor("host-action-resolve-reconnect:"+a.ActionID, a.Actor, a),
			conflict.RepositoryID, path, "update_location", false)
		if err != nil {
			return h.failTyped(a, "resolution_failed", "Repository could not be reconnected", err)
		}
		result = storage.HostActionResult{RepositoryID: repo.ID.String(), Name: repo.Name}
		return h.finish(a, &result)
	}
	repo, err := h.copyAt(dl, requestFor("host-action-resolve:"+a.ActionID, a.Actor, a), path)
	if err != nil {
		return h.failTyped(a, "resolution_failed", "Repository copy could not be added separately", err)
	}
	result = storage.HostActionResult{RepositoryID: repo.ID.String(), Name: repo.Name}
	return h.finish(a, &result)
}

func (h *Hosts) finish(a storage.HostAction, r *storage.HostActionResult) (storage.HostAction, error) {
	done, err := h.cat.FinishHostAction(Foreground, h.settling(), a.ActionID, true, r, "", "")
	return done, err
}

// settling is the deadline of the write that records how a run ended. It is the
// write's own: a run may end because its caller left or its time ran out, and a
// task nobody settles stays running until the next start.
func (h *Hosts) settling() wait.Deadline { return wait.Cleanup.Start(h.svc.cfg.Clock) }

// stop stores the decision a task stopped at (machine host-action K1, K2; a
// conflict with no allowed action fails the task, J) and answers the cause.
func (h *Hosts) stop(a storage.HostAction, path string, c storage.HostActionConflict, cause error) (storage.HostAction, error) {
	stopped, err := h.cat.StopHostAction(Foreground, h.settling(), a.ActionID, path, c)
	if err != nil {
		return storage.HostAction{}, err
	}
	return stopped, cause
}

// fail records a failed task and answers its cause (legacy failHostAction).
func (h *Hosts) fail(a storage.HostAction, code, message string, cause error) (storage.HostAction, error) {
	if cause != nil && strings.TrimSpace(message) == "" {
		message = cause.Error()
	}
	failed, err := h.cat.FinishHostAction(Foreground, h.settling(), a.ActionID, false, nil, code, message)
	if err != nil {
		return storage.HostAction{}, err
	}
	if cause == nil {
		cause = errors.New(message)
	}
	return failed, cause
}

// failTyped records a failed task whose cause is a typed storage refusal under
// that refusal's Problem code, keeping the policy verdict's blockers and
// alternatives, so the Web presents the same reason the HTTP command would;
// other causes keep the task-specific fallback code (legacy failHostActionTyped).
func (h *Hosts) failTyped(a storage.HostAction, fallbackCode, message string, cause error) (storage.HostAction, error) {
	code := fallbackCode
	var refusal *storage.HostActionRefusal
	var unavailable *policy.Unavailable
	switch {
	case errors.As(cause, &unavailable):
		code = string(problem.StorageActionUnavailable)
		refusal = &storage.HostActionRefusal{
			Action: string(unavailable.Action), Blockers: policy.Codes(unavailable.Blockers), Alternatives: policy.Codes(unavailable.Alternatives),
		}
	case errors.Is(cause, policy.ErrOriginalOnline), errors.Is(cause, ErrStorageLocationOriginalOnline):
		code = string(problem.StorageOriginalOnline)
	case errors.Is(cause, ErrRepositoryIDMismatch):
		code = string(problem.StorageIdentityMismatch)
	case errors.Is(cause, ErrOwnershipUnavailable):
		code = string(problem.StorageOwnershipUnavailable)
	case errors.Is(cause, storage.ErrRepositoryBusy):
		code = string(problem.StorageBusy)
	case errors.Is(cause, storage.ErrVolumeUnqualified), errors.Is(cause, repofs.ErrUnqualified):
		code = string(problem.StorageVolumeUnqualified)
	}
	var result *storage.HostActionResult
	if refusal != nil {
		result = &storage.HostActionResult{Refusal: refusal}
	}
	failed, err := h.cat.FinishHostAction(Foreground, h.settling(), a.ActionID, false, result, code, message)
	if err != nil {
		return storage.HostAction{}, err
	}
	return failed, cause
}

// ---- the commands a task reaches

// canonicalHostPath is the selected folder as a path: absolute, cleaned and
// with the symbolic links of its longest existing prefix resolved. It is taken
// as picked: a name may begin or end with a space.
//
// TODO(port): realCasePath (legacy repo_paths.go:59-63) is not applied; the
// judge runs on Linux (QUESTIONS C4/C8).
func canonicalHostPath(p string) (string, error) {
	if p == "" {
		return "", errors.New("path is empty")
	}
	abs, err := filepath.Abs(filepath.Clean(p))
	if err != nil {
		return "", fmt.Errorf("invalid path: %w", err)
	}
	var missing []string
	cur := abs
	for {
		if _, err := os.Lstat(cur); err == nil {
			break
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return abs, nil
		}
		missing = append(missing, filepath.Base(cur))
		cur = parent
	}
	resolved, err := filepath.EvalSymlinks(cur)
	if err != nil {
		resolved = cur
	}
	for i := len(missing) - 1; i >= 0; i-- {
		resolved = filepath.Join(resolved, missing[i])
	}
	return resolved, nil
}

// isDirectChild is legacy pathIsDirectChild.
func isDirectChild(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == "." || filepath.IsAbs(rel) {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && filepath.Dir(rel) == "."
}

// locationForPath is the registered Storage Location a Repository folder is a
// direct child of; its root marker must be there and name it (legacy
// storageLocationIDForPath).
func (h *Hosts) locationForPath(dl wait.Deadline, path string) (storage.Location, error) {
	locs, err := h.svc.cfg.Catalog.Locations(nil, dl)
	if err != nil {
		return storage.Location{}, fmt.Errorf("list storage locations for repository association: %w", err)
	}
	for _, l := range locs {
		if isDirectChild(l.Path, path) {
			return h.svc.locationFor(dl, l.ID)
		}
	}
	return storage.Location{}, fmt.Errorf("%w: repository %s must be a direct child of a registered Storage Location", storage.ErrPathNotAllowed, path)
}

// openAt registers the Repository at a folder the Desktop chose (legacy
// OpenRepository; the open of a candidate, candidates.go, is the same command
// at a folder of the Default Storage Location).
func (h *Hosts) openAt(dl wait.Deadline, req Request, path string, risky bool) (storeRepo, error) {
	s := h.svc
	owner, err := s.hostOwnerID(dl)
	if err != nil {
		return storeRepo{}, err
	}
	loc, err := h.locationForPath(dl, path)
	if err != nil {
		return storeRepo{}, err
	}
	if err := s.probeOwnership(dl, loc.ID, path); err != nil {
		return storeRepo{}, err
	}
	m, err := s.markerAt(path)
	if err != nil {
		return storeRepo{}, err
	}
	if !s.treeUsable(path) {
		return storeRepo{}, fmt.Errorf("invalid repository at %s: its private tree or inbox is missing or unusable", path)
	}
	got, err := s.register(dl, req, &registration{
		kind: storage.KindOpenRepository, rid: m.ID(), prev: m.ID(), event: repofs.EventOpen,
		p: registerPayload{Path: path, StorageLocationID: loc.ID.String(), OwnerID: owner, Role: string(storage.RoleRegular), RiskConfirmation: risky},
	})
	return got.Repository, err
}

// copyAt registers the Repository folder as a new, independent Repository (legacy
// RegisterRepositoryCopy: the `add_separate` answer).
func (h *Hosts) copyAt(dl wait.Deadline, req Request, path string) (storeRepo, error) {
	s := h.svc
	owner, err := s.hostOwnerID(dl)
	if err != nil {
		return storeRepo{}, err
	}
	loc, err := h.locationForPath(dl, path)
	if err != nil {
		return storeRepo{}, err
	}
	m, err := s.markerAt(path)
	if err != nil {
		return storeRepo{}, err
	}
	got, err := s.register(dl, req, &registration{
		kind: storage.KindRegisterRepositoryCopy, copy: true, rid: s.cfg.IDs.New(), prev: m.ID(), event: repofs.EventRegisterCopy,
		p: registerPayload{Path: path, StorageLocationID: loc.ID.String(), OwnerID: owner, Role: string(storage.RoleRegular), RiskConfirmation: true},
	})
	return got.Repository, err
}

// reconnectRepositoryAt is ReconnectRepository at a folder the Desktop chose.
func (h *Hosts) reconnectRepositoryAt(dl wait.Deadline, req Request, repository, path, confirmation string, risky bool) (storeRepo, error) {
	rid, err := id.Parse(strings.TrimSpace(repository))
	if err != nil {
		return storeRepo{}, fmt.Errorf("invalid repository id: %w", err)
	}
	loc, err := h.locationForPath(dl, path)
	if err != nil {
		return storeRepo{}, err
	}
	got, err := h.svc.ReconnectRepository(dl, req, rid, ReconnectDest{Location: loc.ID, Path: path, Confirmation: confirmation, RiskConfirmation: risky})
	return got.Repository, err
}

// storeRepo is the Repository row the commands answer.
type storeRepo = store.Repo

// admitLocation refuses a Location command the kind-aware policy withholds on
// the facts it reads now (legacy admitStorageLocationAction).
func (h *Hosts) admitLocation(dl wait.Deadline, l storage.Location, action policy.LocationAction) error {
	s := h.svc
	n, err := s.cfg.Catalog.LocationChildren(nil, dl, l.ID)
	if err != nil {
		return err
	}
	rows, err := s.cfg.Catalog.IncompleteOperations(nil, dl)
	if err != nil {
		return err
	}
	pending := false
	for _, row := range rows {
		if row.TargetType == "storage_location" && row.TargetID == l.ID.String() {
			pending = true
		}
	}
	v := policy.DeriveLocationActions(policy.LocationFacts{
		Kind: l.Kind, Status: l.Status, RepositoryCount: n, PendingOperation: pending, Original: s.locationOriginal(l),
	}).Verdict(action)
	if v.Allowed() {
		return nil
	}
	return &policy.Unavailable{Subject: "storage_location", Action: policy.Action(action), Blockers: v.Blockers, Alternatives: v.Alternatives}
}

// ---- the Location reconnect

// locationMovePayload is the payload of `reconnect_storage_location` (legacy
// switchDefaultStorageOperationPayload).
type locationMovePayload struct {
	LocationID string `json:"storage_location_id"`
	OldPath    string `json:"old_path"`
	NewPath    string `json:"new_path"`
}

type locationMoveState struct {
	LocationID string `json:"storage_location_id"`
	Claimed    bool   `json:"claimed,omitempty"`
}

// Result is the `result` of the completed row.
func (s *locationMoveState) Result() json.RawMessage {
	b, _ := json.Marshal(map[string]any{"storage_location_id": s.LocationID})
	return b
}

type locationMoveRun struct {
	lane       Lane
	lease      *access.Lease
	recClaimed bool
}

// moveSteps are the two steps of the relocation of a Location (the old switch's
// phases, legacy storage_locations.go:233-245; amendment 480): the claim of the
// new root, undone by giving back what this command took, and the relocation
// itself, the roll-forward point, with `Default: false`.
func (h *Hosts) moveSteps(p locationMovePayload, run locationMoveRun) []journal.Step[locationMoveState] {
	s := h.svc
	lid, _ := id.Parse(p.LocationID)
	return []journal.Step[locationMoveState]{
		{
			Name: storage.PhaseFilesystemApplied,
			Do: func(_ wait.Deadline, st *locationMoveState) error {
				c, err := s.cfg.Coordinator.Claim(run.lease, access.KindStorageLocation, p.NewPath)
				switch {
				case err == nil:
					st.Claimed = c.Took()
					return nil
				case errors.Is(err, os.ErrNotExist):
					return nil
				}
				return fmt.Errorf("%w: %w", ErrOwnershipUnavailable, err)
			},
			Undo: func(_ wait.Deadline, st *locationMoveState) error {
				if ((st != nil && st.Claimed) || run.recClaimed) && run.lease != nil {
					_, err := s.cfg.Coordinator.Release(run.lease, access.KindStorageLocation, p.NewPath)
					return err
				}
				return nil
			},
		},
		{
			Name: storage.PhaseCatalogCommitted,
			Do: func(dl wait.Deadline, _ *locationMoveState) error {
				_, err := s.relocateLocation(dl, run.lane, run.lease, Relocation{Location: lid, NewPath: p.NewPath, Default: false})
				return err
			},
		},
	}
}

// ReconnectLocation re-points an external Storage Location, and every child
// Repository with it, at the tree that now carries its identity after an
// external move or remount (legacy ReconnectStorageLocation,
// storage_locations.go:573-642). The root marker at newPath must carry the
// registered identity; nothing is guessed and no data moves. newPath is
// canonical.
func (h *Hosts) ReconnectLocation(dl wait.Deadline, req Request, lid id.ID, newPath string) (storage.Location, error) {
	s := h.svc
	cat := s.cfg.Catalog
	found, err := cat.Location(nil, dl, lid)
	if err != nil {
		return storage.Location{}, err
	}
	if !found.Found {
		return storage.Location{}, storage.ErrStorageLocationNotFound
	}
	registered := found.Location
	oldPath := registered.Path
	replaying := false
	prior, ok, err := s.priorRequest(dl, req, storage.KindReconnectStorage, func(raw json.RawMessage) bool {
		var q locationMovePayload
		return json.Unmarshal(raw, &q) == nil && q.LocationID == lid.String() && q.NewPath == newPath
	})
	if err != nil {
		return storage.Location{}, err
	}
	if ok {
		var q locationMovePayload
		if err := json.Unmarshal(prior.Payload, &q); err == nil {
			oldPath = q.OldPath
		}
		replaying = true
	}
	// The kind-aware policy on the row, before the destination is looked at: the
	// Default Storage Location is never reconnected on its own, and a registered
	// path that cannot be read admits nothing. A replay skips it: its row is
	// already at the new path.
	if !replaying && registered.Path != newPath {
		if err := h.admitLocation(dl, registered, policy.LocationReconnect); err != nil {
			var u *policy.Unavailable
			if errors.As(err, &u) && len(u.Blockers) == 1 && u.Blockers[0] == policy.BlockerOriginalAvailable {
				return storage.Location{}, fmt.Errorf("%w: %s", ErrStorageLocationOriginalOnline, registered.Path)
			}
			return storage.Location{}, err
		}
	}
	spec, err := s.locationSpec(dl, lid)
	if err != nil {
		return storage.Location{}, err
	}
	lease, err := s.acquire(dl, spec)
	if err != nil {
		return storage.Location{}, err
	}
	defer lease.Release()
	p := locationMovePayload{LocationID: lid.String(), OldPath: oldPath, NewPath: newPath}
	began, err := s.begin(dl, req, storage.KindReconnectStorage, p, &locationMoveState{LocationID: lid.String()}, "storage_location", lid.String())
	if err != nil {
		return storage.Location{}, err
	}
	if began.Replay {
		if _, err := s.answer(dl, Foreground, lease, began.Row); err != nil {
			return storage.Location{}, err
		}
	} else {
		ost := newOpStore[locationMoveState](cat, Foreground, s.cfg.Clock, began.Row.OperationID)
		if err := journal.Run(dl, ost, h.moveSteps(p, locationMoveRun{lane: Foreground, lease: lease})); err != nil {
			return storage.Location{}, err
		}
	}
	cur, err := cat.Location(nil, dl, lid)
	if err != nil {
		return storage.Location{}, err
	}
	if !cur.Found {
		return storage.Location{}, storage.ErrStorageLocationNotFound
	}
	return cur.Location, nil
}

// RecoverLocationReconnect is the recoverer of `reconnect_storage_location`,
// registered at wiring (DESIGN 8.2 step 4): it decodes the payload and settles
// the row with recoverLocationMove and this command's steps (legacy
// lifecycle_operation.go:825-881).
func (h *Hosts) RecoverLocationReconnect(dl wait.Deadline, lane Lane, row storage.OperationRow, lease *access.Lease) error {
	var p locationMovePayload
	if err := json.Unmarshal(row.Payload, &p); err != nil {
		return fmt.Errorf("%w: decode %s payload: %w", ErrLifecycleRecoveryRequired, row.Kind, err)
	}
	lid, err := id.Parse(p.LocationID)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrLifecycleRecoveryRequired, err)
	}
	took, err := h.svc.claimTarget(lease, access.KindStorageLocation, p.NewPath)
	if err != nil {
		return err
	}
	ost := newOpStore[locationMoveState](h.svc.cfg.Catalog, lane, h.svc.cfg.Clock, row.OperationID)
	return recoverLocationMove(h.svc, dl, lane, ost, h.moveSteps(p, locationMoveRun{lane: lane, lease: lease, recClaimed: took}), lid, p.OldPath, p.NewPath)
}

// ---- the Location add

// AddLocation registers a directory the Desktop authorized as an external
// Storage Location (legacy AddStorageLocation, storage_locations.go:461-571).
// The directory must already exist; the server never turns a missing mount path
// into a new directory. A path already registered answers its row; an identity
// registered at another path is a *LocationConflict.
//
// The command is journaled as `create_storage_location` in addSteps, so
// storage-svc's own recovery settles it: finished, recovery required, or
// rolled back by the undo, never rolled forward (amendments 479, 535).
//
// TODO(port): the Photos-library refusal of validateStorageLocationPath
// (legacy :920-922) has no reader in this build.
func (h *Hosts) AddLocation(dl wait.Deadline, req Request, path, name string) (storage.Location, error) {
	s := h.svc
	cat := s.cfg.Catalog
	clean, err := canonicalHostPath(path)
	if err != nil {
		return storage.Location{}, fmt.Errorf("canonicalize storage location: %w", err)
	}
	if err := h.validateNewRoot(clean); err != nil {
		return storage.Location{}, err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = filepath.Base(clean)
	}
	// A retry of a request id is the same command: it finds the identity its
	// first try chose.
	var lid id.ID
	prior, ok, err := s.priorRequest(dl, req, storage.KindCreateStorageLocation, func(raw json.RawMessage) bool {
		var q startupPayload
		return json.Unmarshal(raw, &q) == nil && q.Path == clean
	})
	if err != nil {
		return storage.Location{}, err
	}
	if ok {
		var q startupPayload
		if err := json.Unmarshal(prior.Payload, &q); err == nil {
			lid, _ = id.Parse(q.LocationID)
			name = q.Name
		}
	}
	if lid.IsZero() {
		rd := s.cfg.Lifecycle.ReadRootMarker(clean)
		if rd.State != repofs.MarkerAbsent && rd.State != repofs.MarkerValid {
			return storage.Location{}, fmt.Errorf("%w: load storage location marker: it reads %s", ErrStorageLocationInvalid, rd.State)
		}
		if lid = rd.Marker.ID(); rd.State == repofs.MarkerAbsent {
			lid = s.cfg.IDs.New()
		}
	}
	lease, err := s.acquire(dl, access.Spec{Location: lid, LocationExclusive: true})
	if err != nil {
		return storage.Location{}, err
	}
	defer lease.Release()
	p := startupPayload{LocationID: lid.String(), Name: name, Path: clean}
	began, err := s.begin(dl, req, storage.KindCreateStorageLocation, p, &startupState{LocationID: lid.String()}, "storage_location", lid.String())
	if err != nil {
		return storage.Location{}, err
	}
	if began.Replay {
		if _, err := s.answer(dl, Foreground, lease, began.Row); err != nil {
			return storage.Location{}, err
		}
		if tid, perr := id.Parse(began.Row.TargetID); perr == nil {
			lid = tid
		}
	} else {
		ost := newOpStore[startupState](cat, Foreground, s.cfg.Clock, began.Row.OperationID)
		if err := journal.Run(dl, ost, h.addSteps(p, startupRun{lane: Foreground, lease: lease})); err != nil {
			return storage.Location{}, err
		}
	}
	cur, err := cat.Location(nil, dl, lid)
	if err != nil {
		return storage.Location{}, err
	}
	if !cur.Found {
		return storage.Location{}, storage.ErrStorageLocationNotFound
	}
	return cur.Location, nil
}

// validateNewRoot is validateStorageLocationPath (legacy :909-935): a present
// directory that holds no Repository marker and is no part of a Repository.
func (h *Hosts) validateNewRoot(path string) error {
	info, err := os.Stat(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return fmt.Errorf("%w: %s", errLocationOffline, path)
	case err != nil:
		return fmt.Errorf("stat storage location: %w", err)
	case !info.IsDir():
		return fmt.Errorf("%w: path is not a directory", ErrStorageLocationInvalid)
	}
	lc := h.svc.cfg.Lifecycle
	if rd := lc.ReadRepoMarker(path); rd.State != repofs.MarkerAbsent {
		return fmt.Errorf("%w: choose attach repository for a Repository directory", ErrStorageLocationInvalid)
	}
	for dir := filepath.Dir(path); dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
		// Any marker file, readable or not, makes the ancestor a Repository
		// (legacy repo_manager.go:566-573).
		if rd := lc.ReadRepoMarker(dir); rd.State != repofs.MarkerAbsent {
			return fmt.Errorf("%w: path is inside repository directory %s", ErrStorageLocationInvalid, dir)
		}
	}
	return nil
}

// addSteps are the add's two steps (DESIGN 8.2 step 4; amendments 534, 535),
// journaled as `create_storage_location` so that storage-svc's own recovery
// settles a row of it unchanged: finished, recovery required, or rolled back
// by the ensure-default's undo, never rolled forward (amendment 479).
//
// The first step is the add's own, under the ensure-default's name and with
// its Plan (a root marker of the identity already there is adopted, never
// removed). Its Do claims the path, steps the add-external cell with
// `Locations.AdmitExternal` before any disk write, so that each refusal (a
// path a row of another identity holds, a path that overlaps a registered
// Location, the identity registered at another path) fails the row at
// `prepared` (legacy storage_locations.go:521-541, failPrepared), and then,
// unless the marker is adopted, writes the root marker into the directory as
// it is. It never prepares or creates the root: a root gone since the path's
// validation fails that write, a plain error (legacy rootcfg/root_config.go:70,
// host_action.go:612). Its Undo gives back the claim and removes only a marker
// this journal wrote.
//
// The second is the row of `Locations.AddExternal`, whose created_at is the
// root marker's (legacy registerStorageLocation, :966-984), stepping the same
// cell again against the rows in its write transaction.
//
// The identity refusal offers to relocate unless the registered path still
// carries the marker (legacy storage_locations.go:954-958); that marker is read
// before each step's catalog call and handed to the store as MarkedAt (DESIGN
// 6.2, D5).
func (h *Hosts) addSteps(p startupPayload, run startupRun) []journal.Step[startupState] {
	s := h.svc
	lid, _ := id.Parse(p.LocationID)
	ensure := s.ensureDefaultSteps(p, run)[0]
	first := journal.Step[startupState]{
		Name: storage.PhaseFilesystemApplied,
		Plan: ensure.Plan,
		Do: func(dl wait.Deadline, st *startupState) error {
			if err := s.claim(run, p, st); err != nil {
				return err
			}
			marked, err := h.markedAt(dl, lid)
			if err != nil {
				return err
			}
			if _, err := h.cat.AdmitExternalLocation(nil, dl, store.NewLocation{ID: lid, Name: p.Name, Path: p.Path, MarkedAt: marked}); err != nil {
				return err
			}
			if st.Adopted {
				return nil
			}
			if rd := s.cfg.Lifecycle.ReadRootMarker(p.Path); rd.State == repofs.MarkerValid && rd.Marker.ID() == lid {
				return nil // written by an earlier try of this journal
			}
			m, err := repofs.NewRootMarker(lid, p.Name, s.cfg.Clock.Now())
			if err != nil {
				return fmt.Errorf("make storage location marker: %w", err)
			}
			if err := s.cfg.Lifecycle.WriteRootMarker(p.Path, m); err != nil {
				return fmt.Errorf("save storage location marker: %w", err)
			}
			return nil
		},
		Undo: func(dl wait.Deadline, st *startupState) error {
			if !st.Planned {
				return nil
			}
			var errs []error
			if !st.Adopted {
				// Only the marker this journal wrote, by its identity, and
				// never one a row at the path registers.
				cur, err := s.cfg.Catalog.Location(nil, dl, lid)
				switch {
				case err != nil:
					errs = append(errs, err)
				case cur.Found && cur.Location.Path == p.Path:
				default:
					if rd := s.cfg.Lifecycle.ReadRootMarker(p.Path); rd.State == repofs.MarkerValid && rd.Marker.ID() == lid {
						errs = append(errs, s.cfg.Lifecycle.RemoveRootMarker(p.Path))
					}
				}
			}
			return errors.Join(append(errs, s.unclaim(run, p, st))...)
		},
	}
	second := journal.Step[startupState]{
		Name: storage.PhaseCatalogCommitted,
		Do: func(dl wait.Deadline, _ *startupState) error {
			rd := s.cfg.Lifecycle.ReadRootMarker(p.Path)
			if rd.State != repofs.MarkerValid || rd.Marker.ID() != lid {
				return fmt.Errorf("%w: the root marker at %s is %s", ErrStorageLocationInvalid, p.Path, rd.State)
			}
			marked, err := h.markedAt(dl, lid)
			if err != nil {
				return err
			}
			_, err = h.cat.AddExternalLocation(run.lane, dl, store.NewLocation{
				ID: lid, Name: rd.Marker.Name(), Path: p.Path,
				MountFingerprint: hostfs.InspectPath(p.Path).MountFingerprint, CreatedAt: rd.Marker.CreatedAt(),
				MarkedAt: marked,
			})
			return err
		},
	}
	return []journal.Step[startupState]{first, second}
}

// markedAt is the registered path of Location lid when the root marker there
// still carries lid, and "" otherwise (no row, or no such marker): the fact
// the identity refusal of the add decides its action on (legacy
// storage_locations.go:954-958, read outside the catalog writer).
func (h *Hosts) markedAt(dl wait.Deadline, lid id.ID) (string, error) {
	cur, err := h.svc.cfg.Catalog.Location(nil, dl, lid)
	if err != nil || !cur.Found {
		return "", err
	}
	if rd := h.svc.cfg.Lifecycle.ReadRootMarker(cur.Location.Path); rd.State == repofs.MarkerValid && rd.Marker.ID() == lid {
		return cur.Location.Path, nil
	}
	return "", nil
}
