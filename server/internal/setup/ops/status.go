package ops

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/setup"
	"lumilio.dev/server/internal/storage"
	storageops "lumilio.dev/server/internal/storage/ops"
	"lumilio.dev/server/internal/storage/policy"
)

// The creation defaults of a new Repository's marker.
//
// TODO(port): the old server read the runtime-mutable `repository_defaults`
// row (strategy, duplicate handling) for the setup wizard's view and for every
// create; no unit of this build owns that row, so the view and the create take
// the creation defaults of the format, `date` and `rename` (as
// storage/ops.CreateRepository does).
const (
	defaultStrategy  = "date"
	defaultDuplicate = "rename"
)

// Phase is the bootstrap phase a request sees: the stored `ready`, else derived
// from the gates in the same snapshot. It never writes (legacy: Phase).
func (s *Service) Phase(r *catalog.Reader, dl wait.Deadline) (setup.Phase, error) {
	return s.cfg.Catalog.Phase(r, dl)
}

// Ready is legacy IsReady, read by the `Initialized` guard (the event
// BusinessRequest of bootstrap-phase) and by the Primary create's pre-check:
// true when the phase a request sees is ready, false when the BusinessRequest
// cell refuses with setup.ErrNotInitialized. It writes nothing.
func (s *Service) Ready(dl wait.Deadline) (bool, error) {
	err := s.cfg.Catalog.Admit(nil, dl)
	if errors.Is(err, setup.ErrNotInitialized) {
		return false, nil
	}
	return err == nil, err
}

// Status is the public, phase-only status (legacy: SetupService.Status). The
// storage runtime status is read only once the instance is initialized.
func (s *Service) Status(r *catalog.Reader, dl wait.Deadline) (setup.Status, error) {
	p, err := s.cfg.Catalog.Phase(r, dl)
	if err != nil {
		return setup.Status{}, err
	}
	var rt storage.RuntimeStatusValue
	if p == setup.PhaseReady {
		facts, err := s.cfg.Catalog.RuntimeFacts(r, dl)
		if err != nil {
			return setup.Status{}, err
		}
		rt = storage.RuntimeStatus(facts)
	}
	open, err := s.cfg.Catalog.RegistrationOpen(r, dl)
	if err != nil {
		return setup.Status{}, err
	}
	return setup.StatusOf(p, rt, open), nil
}

// Reconcile is the bootstrap of the phase at start-up (DESIGN 8.2 step 6, StepSettle,
// amendment 454 section 3, after every storage command is settled): the derived phase is persisted. A failure is a warning
// only, as the old boot's (questions E64: the column stays as it was and the
// phase is derived per request).
func (s *Service) Reconcile(dl wait.Deadline) error {
	if _, err := s.cfg.Catalog.Reconcile(storageops.Background, dl); err != nil {
		s.log.Warn("bootstrap phase reconcile failed", "error", err)
	}
	return nil
}

// Defaults is the wizard's view of the repository defaults and the Default
// Storage Location's configured path.
type Defaults struct {
	StorageLocation   string
	Strategy          string
	DuplicateHandling string
}

// DefaultStorage is the read-only review of `storage.path` (legacy:
// DefaultStorageAssessment).
type DefaultStorage struct {
	ConfiguredPath string
	Registered     bool
	State          storage.DefaultStorageState
	MarkerState    string
	Detail         string
}

// Usable reports whether the Primary target below the Location can be reviewed.
func (d DefaultStorage) Usable() bool { return d.State == storage.DefaultStorageReady }

// Existing describes the Repository marker already at the target.
type Existing struct {
	RepositoryID   string
	Name           string
	MarkerVersion  string
	CreatedAt      time.Time
	RegisteredRole storage.RoleState
	// RegisteredPath is where the catalog has the same identity registered.
	RegisteredPath string
}

// Recovery is the private state an adoption would preserve, read from the tree
// without changing it: the receipt the adoption would write, and how many
// earlier registrations' receipts the tree holds.
type Recovery struct {
	Receipt  repofs.Receipt
	Receipts int
}

// Review is the Server's review of the Primary target (legacy:
// SetupPrimaryAssessment): the shared assessment (token, support, risks, marker
// reading) plus the setup state, its legal actions, the existing identity and
// the private state an adoption would preserve.
type Review struct {
	Assessed      storageops.Assessed
	State         setup.PrimaryState
	Actions       []string
	LayoutMissing []string
	Existing      *Existing
	Recovery      *Recovery
}

// Target is the administrator's setup review (legacy: SetupPrimaryTarget).
// Review is nil while the Default Storage Location is not usable and once
// setup is complete.
type Target struct {
	SetupComplete  bool
	Defaults       Defaults
	DefaultStorage DefaultStorage
	Review         *Review
}

// PrimaryTarget reads the Default Storage Location and the Primary target
// without changing either; once the Primary exists it reports only that setup
// is complete (legacy: SetupService.PrimaryTarget).
func (s *Service) PrimaryTarget(r *catalog.Reader, dl wait.Deadline) (Target, error) {
	configured := strings.TrimSpace(s.cfg.DefaultPath)
	t := Target{Defaults: Defaults{StorageLocation: configured, Strategy: defaultStrategy, DuplicateHandling: defaultDuplicate}}
	p, err := s.cfg.Catalog.Phase(r, dl)
	if err != nil {
		return Target{}, err
	}
	t.SetupComplete = p == setup.PhaseReady
	if t.DefaultStorage, err = s.assessDefault(r, dl, configured); err != nil {
		return Target{}, err
	}
	if t.SetupComplete || !t.DefaultStorage.Usable() {
		return t, nil
	}
	// A failed review is not a status failure: the Default Storage Location
	// facts above already say what is wrong, and the commands report the exact
	// typed cause (legacy: PrimaryTarget).
	if a, err := s.cfg.Storage.AssessPrimary(dl); err == nil {
		rv := s.review(r, dl, a, true)
		t.Review = &rv
	}
	return t, nil
}

// assessDefault compares the configured path with the registration and the
// markers on disk (legacy: AssessDefaultStorageLocation). The decision is
// storage.AssessDefaultLocation; this reads its facts.
func (s *Service) assessDefault(r *catalog.Reader, dl wait.Deadline, configured string) (DefaultStorage, error) {
	out := DefaultStorage{ConfiguredPath: configured}
	def, err := s.cfg.Catalog.DefaultLocation(r, dl)
	if err != nil {
		return out, err
	}
	out.Registered = def.Found
	facts := storage.DefaultFacts{Registered: def.Found}
	if def.Found {
		facts.RegisteredPath, facts.RegisteredID = def.Location.Path, def.Location.ID.String()
	}
	canon, err := filepath.Abs(filepath.Clean(configured))
	if configured == "" || err != nil {
		out.State = storage.DefaultStorageUnavailable
		if err != nil {
			out.Detail = err.Error()
		}
		return out, nil
	}
	facts.ConfiguredPath = canon
	info, serr := os.Stat(canon)
	switch {
	case serr == nil && info.IsDir():
		facts.Access = storage.AccessPresent
	case errors.Is(serr, os.ErrNotExist):
		facts.Access = storage.AccessAbsent
	default:
		facts.Access = storage.AccessDenied
		if serr != nil {
			out.Detail = serr.Error()
		}
	}
	if facts.Access == storage.AccessPresent && (!def.Found || def.Location.Path == canon) {
		root := s.cfg.Lifecycle.ReadRootMarker(canon)
		facts.RootMarker, facts.RootID = storage.MarkerState(root.State), root.ID
		facts.RepoMarker = storage.MarkerState(s.cfg.Lifecycle.ReadRepoMarker(canon).State)
		out.MarkerState = string(root.State)
		if root.Err != nil {
			out.Detail = root.Err.Error()
		}
	}
	out.State = storage.AssessDefaultLocation(facts)
	return out, nil
}

func readingOf(state string) setup.MarkerReading {
	switch repofs.ReadState(state) {
	case repofs.MarkerAbsent:
		return setup.MarkerAbsent
	case repofs.MarkerCorrupt:
		return setup.MarkerCorrupt
	case repofs.MarkerUnsupportedVersion:
		return setup.MarkerUnsupported
	case repofs.MarkerValid:
		return setup.MarkerValid
	case repofs.MarkerPermissionDenied, repofs.MarkerUnknown:
	}
	return setup.MarkerUnknown
}

func accessOf(a policy.Access) setup.PrimaryAccess {
	switch a {
	case policy.AccessPresent:
		return setup.AccessPresent
	case policy.AccessAbsent:
		return setup.AccessAbsent
	case policy.AccessPermissionDenied, policy.AccessUnknown:
	}
	return setup.AccessUnobservable
}

// review is the setup review of an assessed <default>/primary (legacy:
// assessSetupPrimaryResolved). It reads, never writes; what it cannot read
// makes the target unavailable. The preview of the private state is made only
// for the administrator's review: the command plans it itself.
func (s *Service) review(r *catalog.Reader, dl wait.Deadline, a storageops.Assessed, withRecovery bool) Review {
	rv := Review{Assessed: a}
	f := setup.PrimaryFacts{
		Supported: a.Class.Support == policy.Supported && a.Class.Problem == "",
		Access:    accessOf(a.Facts.Access),
		Marker:    readingOf(a.Facts.RepoMarker.State),
		CanCreate: a.Class.CanCreate,
	}
	if f.Supported && (f.Access == setup.AccessPresent || f.Access == setup.AccessAbsent) && f.Marker != setup.MarkerAbsent {
		s.readExisting(r, dl, a, &f, &rv)
	}
	rv.State, rv.LayoutMissing = setup.AssessPrimary(f)
	rv.Actions = setup.Actions(rv.State)
	if withRecovery && setup.Adoptable(rv.State) && rv.Existing != nil {
		rv.Recovery = s.previewRecovery(dl, a, rv.Existing.RepositoryID)
	}
	return rv
}

// readExisting reads what the marker at the target says (legacy: the Existing
// of the assessment) and, for a valid one, whether its identity is registered
// and what its layout shows.
func (s *Service) readExisting(r *catalog.Reader, dl wait.Deadline, a storageops.Assessed, f *setup.PrimaryFacts, rv *Review) {
	rd := s.cfg.Lifecycle.ReadRepoMarker(a.Path)
	switch rd.State {
	case repofs.MarkerUnsupportedVersion:
		rv.Existing = &Existing{RepositoryID: rd.ID, MarkerVersion: rd.Version}
		return
	case repofs.MarkerValid:
	case repofs.MarkerAbsent, repofs.MarkerPermissionDenied, repofs.MarkerUnknown, repofs.MarkerCorrupt:
		return
	}
	ex := &Existing{RepositoryID: rd.Marker.ID().String(), MarkerVersion: rd.Version, Name: rd.Marker.Name(), CreatedAt: rd.Marker.CreatedAt()}
	rv.Existing = ex
	if reg, err := s.cfg.Catalog.Repository(r, dl, rd.Marker.ID()); err == nil && reg.Found {
		ex.RegisteredRole, ex.RegisteredPath = reg.Repo.Role, reg.Repo.Path
		f.Registered = true
		return
	}
	rep, err := s.cfg.Lifecycle.Validate(a.Path)
	f.PrivateRoot, f.Inbox = layoutOf(rep, err, repofs.PrivateRoot), layoutOf(rep, err, repofs.Inbox)
}

// layoutOf is the reading of one layout directory from a Validate report.
func layoutOf(rep repofs.TreeReport, err error, dir string) setup.DirReading {
	if err != nil {
		return setup.DirUnreadable
	}
	for _, p := range rep.Inaccessible {
		if p == dir {
			return setup.DirUnreadable
		}
	}
	for _, p := range rep.WrongKind {
		if p == dir {
			return setup.DirUnreadable
		}
	}
	for _, p := range rep.Missing {
		if p == dir {
			return setup.DirAbsent
		}
	}
	return setup.DirPresent
}

// previewRecovery is the read-only half of private preservation (legacy:
// previewPrivateRecovery). A tree that cannot be read yields an empty preview
// rather than a failed review; the adoption itself reports the exact cause.
// The Repository is not registered, so the read goes through a barrier that
// lists its identity, as the registration does.
func (s *Service) previewRecovery(dl wait.Deadline, a storageops.Assessed, repositoryID string) *Recovery {
	empty := &Recovery{}
	rid, err := id.Parse(repositoryID)
	if err != nil {
		return empty
	}
	barrier := s.cfg.Coordinator.Enter(rid)
	defer barrier.Leave()
	if err := barrier.Drain(dl.Within(wait.BarrierDrain)); err != nil {
		return empty
	}
	fs := barrier.Lifecycle(s.cfg.Lifecycle)
	repo := repofs.Repo{ID: rid, Location: a.Location, Dir: a.Path}
	plan, err := fs.PlanPreservation(repo, repofs.PlanInput{
		Event: repofs.EventAdopt, SourceRepositoryID: rid, RepositoryID: rid, Now: s.cfg.Clock.Now(),
	})
	if err != nil || plan.Receipt == nil {
		return empty
	}
	out := &Recovery{Receipt: *plan.Receipt}
	if receipts, unreadable, err := fs.ListReceipts(repo); err == nil {
		out.Receipts = len(receipts) + len(unreadable)
	}
	return out
}
