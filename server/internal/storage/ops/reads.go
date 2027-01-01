package ops

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/native/hostfs"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/scan"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/storage/compose"
	"lumilio.dev/server/internal/storage/policy"
	"lumilio.dev/server/internal/storage/store"
)

// Target is one browse or upload selector entry: it omits paths, Storage
// Locations, capacity and verification (legacy: api/storage/view.go).
type Target struct {
	ID     id.ID
	Name   string
	Role   storage.RoleState
	Read   storage.Decision
	Upload storage.Decision
}

// Targets lists the Repositories with their read and upload admission from the
// catalog's facts alone: a foreground list never probes a disk, so unknown
// writability and space are never invented as refusals (the `facts-unknown`
// column of repository-admission).
func (s *Service) Targets(r *catalog.Reader, dl wait.Deadline) ([]Target, error) {
	repos, err := s.cfg.Catalog.Repositories(r, dl)
	if err != nil {
		return nil, err
	}
	out := make([]Target, 0, len(repos))
	for _, rp := range repos {
		out = append(out, Target{
			ID: rp.ID, Name: rp.Name, Role: rp.Role,
			Read: storage.OpenOriginal(rp.Repository), Upload: storage.Upload(rp.Repository, storage.WriteFacts{}),
		})
	}
	return out, nil
}

// LocationImpact is what detaching a Storage Location touches.
type LocationImpact struct {
	Location        storage.Location
	RepositoryCount int64
	ActiveOps       int64
	CanRemove       bool
	BlockingReason  string
	FilesPreserved  bool
}

func (s *Service) locationImpact(dl wait.Deadline, r *catalog.Reader, l storage.Location) (LocationImpact, error) {
	imp := LocationImpact{Location: l, FilesPreserved: true}
	n, err := s.cfg.Catalog.LocationChildren(r, dl, l.ID)
	if err != nil {
		return imp, err
	}
	imp.RepositoryCount = n
	rows, err := s.cfg.Catalog.IncompleteOperations(r, dl)
	if err != nil {
		return imp, err
	}
	for _, row := range rows {
		if row.TargetType == "storage_location" && row.TargetID == l.ID.String() && row.Status == storage.StatusRunning {
			imp.ActiveOps++
		}
	}
	switch {
	case l.Kind != storage.LocationKindExternal:
		imp.BlockingReason = "default_storage_location"
	case imp.RepositoryCount != 0:
		imp.BlockingReason = "registered_repositories"
	case imp.ActiveOps != 0:
		imp.BlockingReason = "active_operation"
	default:
		imp.CanRemove = true
	}
	return imp, nil
}

// LocationDetachImpact previews the detach of a Storage Location.
func (s *Service) LocationDetachImpact(r *catalog.Reader, dl wait.Deadline, lid id.ID) (LocationImpact, error) {
	found, err := s.cfg.Catalog.Location(r, dl, lid)
	if err != nil {
		return LocationImpact{}, err
	}
	if !found.Found {
		return LocationImpact{}, storage.ErrStorageLocationNotFound
	}
	return s.locationImpact(dl, r, found.Location)
}

// RepositoryImpact is what removing a Repository registration touches.
type RepositoryImpact struct {
	Repository store.Repo
	compose.Impact
	// AlbumCount is the Albums that hold an Asset of the Repository: the album
	// tables belong to a unit built after this one, so the read is the one
	// SetAlbumCount installed (0 when none was).
	AlbumCount int64
	// CloudImports is always 0 (TODO(port) in compose.Impact).
	CloudImports      int64
	PrivateStateBytes int64
	PrivateStateFound bool
}

// RepositoryDetachImpact previews the detach of a Repository.
func (s *Service) RepositoryDetachImpact(r *catalog.Reader, dl wait.Deadline, rid id.ID) (RepositoryImpact, error) {
	found, err := s.cfg.Catalog.Repository(r, dl, rid)
	if err != nil {
		return RepositoryImpact{}, err
	}
	if !found.Found {
		return RepositoryImpact{}, storage.ErrRepositoryNotFound
	}
	imp, err := s.cfg.Catalog.Impact(r, dl, rid)
	if err != nil {
		return RepositoryImpact{}, err
	}
	out := RepositoryImpact{Repository: found.Repo, Impact: imp}
	if s.albumCount != nil {
		if out.AlbumCount, err = s.albumCount(r, dl, rid); err != nil {
			return RepositoryImpact{}, err
		}
	}
	out.PrivateStateBytes, out.PrivateStateFound = treeSize(filepath.Join(found.Repo.Path, repofs.PrivateRoot))
	return out, nil
}

// treeSize is the size of the regular files below a directory; a directory that
// is absent or cannot be measured is "not found" with no bytes.
func treeSize(dir string) (int64, bool) {
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return 0, false
	}
	var total int64
	err = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type().IsRegular() {
			fi, err := d.Info()
			if err != nil {
				return err
			}
			total += fi.Size()
		}
		return nil
	})
	if err != nil {
		return 0, false
	}
	return total, true
}

// VerificationSummary is the latest scan of a Repository, when one exists.
type VerificationSummary struct {
	OperationID string
	Status      string
	Mode        string
}

// RepositoryView is one row of the admin storage grid.
type RepositoryView struct {
	Repository store.Repo
	Policy     policy.Policy
	Counts     compose.Counts
	// Verification is nil when no scan exists.
	Verification *VerificationSummary
	// LastScanAt is when that scan finished, else when it started or was
	// queued; nil when no scan exists.
	LastScanAt *time.Time
	// Path is what the sampled filesystem showed (never the catalog's path).
	Path hostfs.PathInfo
	// GroupID is the capacity pool the Repository is in, "" when unknown.
	GroupID string
	// RecoveryItemCount is the listed items still present with an explicit
	// decision to take; 0 for a Repository that is not active or whose
	// inventory cannot be read now (legacy: api/storage/view.go).
	RecoveryItemCount int64
}

// LocationView is one row of the Storage Locations of the admin grid.
type LocationView struct {
	Impact LocationImpact
	Policy policy.LocationPolicy
	// GroupID is the capacity pool the Location's folder is in.
	GroupID string
}

// CapacityGroup is one shared backing capacity pool.
type CapacityGroup struct {
	ID             string
	GroupingKnown  bool
	CapacityKnown  bool
	TotalBytes     uint64
	AvailableBytes uint64
}

// View is the administrator storage read model.
type View struct {
	Locations    []LocationView
	Repositories []RepositoryView
	Groups       []CapacityGroup
	ObservedAt   time.Time
}

// View builds the administrator storage read model: Storage Locations with the
// commands their kind-aware policy admits, Repositories with the role-aware
// policy, catalog counts and the latest verification, and the capacity pools the
// folders of both are in (legacy: api/storage/view.go storageView).
func (s *Service) View(r *catalog.Reader, dl wait.Deadline) (View, error) {
	cat := s.cfg.Catalog
	locs, err := cat.Locations(r, dl)
	if err != nil {
		return View{}, err
	}
	repos, err := cat.Repositories(r, dl)
	if err != nil {
		return View{}, err
	}
	incomplete, err := cat.IncompleteOperations(r, dl)
	if err != nil {
		return View{}, err
	}
	pending := map[string]bool{}
	for _, row := range incomplete {
		pending[row.TargetType+"/"+row.TargetID] = true
	}
	out := View{ObservedAt: s.cfg.Clock.Now().UTC()}
	for _, l := range locs {
		imp, err := s.locationImpact(dl, r, l)
		if err != nil {
			return View{}, err
		}
		facts := policy.LocationFacts{
			Kind: l.Kind, Status: l.Status, RepositoryCount: imp.RepositoryCount,
			PendingOperation: pending["storage_location/"+l.ID.String()], Original: s.locationOriginal(l),
		}
		out.Locations = append(out.Locations, LocationView{Impact: imp, Policy: policy.DeriveLocationActions(facts)})
	}
	// The Repositories' folders first, then the Locations': a pool they share
	// is one group. A Location that is not active is not measured: the folder
	// of a disk that is not mounted answers with the disk under it.
	infos := make([]hostfs.PathInfo, 0, len(repos)+len(locs))
	for _, rp := range repos {
		infos = append(infos, hostfs.InspectPathReadOnly(rp.Path))
	}
	measured := make([]int, 0, len(locs))
	for i, l := range locs {
		if l.Status == storage.LocationStatusActive {
			infos = append(infos, hostfs.InspectPathReadOnly(l.Path))
			measured = append(measured, i)
		}
	}
	groupOf := map[int]string{}
	for gi, g := range hostfs.GroupCapacityByBackingStorage(infos) {
		gid := strconv.Itoa(gi)
		out.Groups = append(out.Groups, CapacityGroup{ID: gid, GroupingKnown: g.GroupingKnown, CapacityKnown: g.CapacityKnown, TotalBytes: g.TotalBytes, AvailableBytes: g.AvailableBytes})
		for _, m := range g.MemberIndices {
			groupOf[m] = gid
		}
	}
	for n, i := range measured {
		out.Locations[i].GroupID = groupOf[len(repos)+n]
	}
	for i, rp := range repos {
		rv := RepositoryView{
			Repository: rp, Path: infos[i], GroupID: groupOf[i],
			Policy: policy.DeriveActions(policy.Facts{Role: rp.Role, Reachability: rp.Reachability, Activity: rp.Activity, PendingOperation: pending["repository/"+rp.ID.String()]}),
		}
		if rv.Counts, err = cat.Counts(r, dl, rp.ID); err != nil {
			return View{}, fmt.Errorf("count repository: %w", err)
		}
		if rp.Reachability == storage.ReachActive {
			if inv, err := s.Inventory(dl, rp.ID); err == nil {
				for _, it := range inv.Items {
					if it.Present && len(it.Actions) > 0 {
						rv.RecoveryItemCount++
					}
				}
			}
		}
		latest, err := cat.LatestScan(r, dl, rp.ID)
		switch {
		case err == nil:
			rv.Verification = &VerificationSummary{OperationID: latest.ID.String(), Status: string(latest.State), Mode: string(latest.Trigger)}
			rv.LastScanAt = scannedAt(latest)
		case !errors.Is(err, scan.ErrNotFound):
			return View{}, fmt.Errorf("load verification summary: %w", err)
		}
		out.Repositories = append(out.Repositories, rv)
	}
	return out, nil
}

// scannedAt is when a scan finished, else when it started; nil for one that
// never started, which read nothing.
func scannedAt(s scan.Scan) *time.Time {
	if s.StartedAt != nil && s.FinishedAt != nil {
		return s.FinishedAt
	}
	return s.StartedAt
}

// locationOriginal is what the registered root of a Location shows: online when
// its marker names the Location, offline when the path is positively absent,
// inaccessible when it cannot be read; a bad marker decides nothing here.
func (s *Service) locationOriginal(l storage.Location) policy.OriginalState {
	switch obs, _, known := s.observeLocation(l); {
	case !known:
		return policy.OriginalInaccessible
	case obs == store.ObservedHealthy:
		return policy.OriginalOnline
	case obs == store.ObservedAbsent:
		return policy.OriginalOffline
	}
	return policy.OriginalUnknown
}

// Audit lists lifecycle audit events, newest first.
func (s *Service) Audit(r *catalog.Reader, dl wait.Deadline, f store.Filter) ([]storage.AuditRecord, error) {
	return s.cfg.Catalog.Audit(r, dl, f)
}

// Candidate is one direct child of the Default Storage Location.
type Candidate struct {
	DirectoryName  string
	Class          storage.CandidateClass
	RepositoryID   string
	Name           string
	Writable       bool
	MountPoint     bool
	CanCreate      bool
	CanOpen        bool
	CapacityKnown  bool
	TotalBytes     uint64
	AvailableBytes uint64
	Filesystem     string
	// Resolutions are the decisions an identity conflict allows
	// (`update_location`, `add_separate`).
	Resolutions []string
}

// Candidates lists the direct children of the Default Storage Location with
// the machine repository-candidate-class (legacy: ListDefaultRepositoryCandidates).
// It accepts no path: the facts are bounded to the default Location's children.
func (s *Service) Candidates(r *catalog.Reader, dl wait.Deadline) ([]Candidate, error) {
	cat := s.cfg.Catalog
	def, err := cat.DefaultLocation(r, dl)
	if err != nil {
		return nil, err
	}
	if !def.Found {
		return nil, fmt.Errorf("load default Storage Location: %w", storage.ErrStorageLocationNotFound)
	}
	entries, err := os.ReadDir(def.Location.Path)
	if err != nil {
		return nil, fmt.Errorf("list default Storage Location: %w", err)
	}
	repos, err := cat.Repositories(r, dl)
	if err != nil {
		return nil, err
	}
	byPath, byID := map[string]store.Repo{}, map[id.ID]store.Repo{}
	for _, rp := range repos {
		byPath[filepath.Clean(rp.Path)] = rp
		byID[rp.ID] = rp
	}
	out := make([]Candidate, 0, len(entries))
	for _, e := range entries {
		if e.Name() == repofs.RootMarkerName || !e.IsDir() {
			continue
		}
		out = append(out, s.candidateOf(def.Location.Path, e.Name(), byPath, byID))
	}
	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(out[i].DirectoryName) < strings.ToLower(out[j].DirectoryName)
	})
	return out, nil
}

func (s *Service) candidateOf(root, name string, byPath map[string]store.Repo, byID map[id.ID]store.Repo) Candidate {
	c := Candidate{DirectoryName: name}
	path := filepath.Join(root, name)
	canon, err := filepath.EvalSymlinks(path)
	if err != nil || filepath.Dir(canon) != canonicalDir(root) {
		c.Class = storage.CandidateUnavailable
		return c
	}
	info := hostfs.InspectPath(canon)
	c.Writable, c.CapacityKnown, c.TotalBytes, c.AvailableBytes, c.Filesystem = info.Writable, info.CapacityKnown, info.TotalBytes, info.AvailableBytes, info.Filesystem
	facts := storage.CandidateFacts{Linux: runtime.GOOS == "linux", Writable: info.Writable}
	var registered store.Repo
	if rp, ok := byPath[filepath.Clean(canon)]; ok {
		registered, facts.RegisteredAtPath = rp, true
		c.RepositoryID, c.Name = rp.ID.String(), rp.Name
	}
	if !facts.RegisteredAtPath {
		rd := s.cfg.Lifecycle.ReadRepoMarker(canon)
		switch rd.State {
		case repofs.MarkerAbsent:
			facts.Marker = storage.MarkerStatAbsent
		case repofs.MarkerPermissionDenied, repofs.MarkerUnknown:
			facts.Marker = storage.MarkerStatError
		case repofs.MarkerValid, repofs.MarkerCorrupt, repofs.MarkerUnsupportedVersion:
			facts.Marker = storage.MarkerStatPresent
			// A candidate is valid only when its tree is: a marker copied into a
			// directory with no private tree names no repository (legacy:
			// validateRepository, whose structure check needs .lumilio and
			// inbox/ to be readable directories).
			facts.MarkerValid = rd.State == repofs.MarkerValid && s.treeUsable(canon)
			if facts.MarkerValid {
				if rp, ok := byID[rd.Marker.ID()]; ok {
					facts.IDRegistered = true
					registered = rp
					c.Resolutions = resolutionsOf(s.conflictActions(rp))
				}
				c.RepositoryID, c.Name = rd.Marker.ID().String(), rd.Marker.Name()
				if facts.IDRegistered {
					c.Name = registered.Name
				}
			}
		default:
			facts.Marker = storage.MarkerStatError
		}
		if facts.Marker == storage.MarkerStatAbsent {
			kids, err := os.ReadDir(canon)
			facts.ReadErr, facts.Empty = err != nil, err == nil && len(kids) == 0
			if err == nil {
				facts.MountPoint, _ = hostfs.IsLinuxMountPoint(canon)
				c.MountPoint = facts.MountPoint
			}
		}
	}
	res := storage.ClassifyCandidate(facts)
	c.Class, c.CanOpen, c.CanCreate = res.Class, res.CanOpen, res.CanCreate
	return c
}

// resolutionsOf is the candidate resolutions the conflict actions project onto:
// relocate is the moved-original decision (update_location), copy the
// independent-copy decision (add_separate) (legacy: HostActionResolutions).
func resolutionsOf(actions []string) []string {
	out := make([]string, 0, len(actions))
	for _, a := range actions {
		switch a {
		case "relocate":
			out = append(out, "update_location")
		case "copy":
			out = append(out, "add_separate")
		}
	}
	return out
}

// treeUsable is the structure check of a candidate (legacy: ValidateStructure):
// nothing of the layout is of the wrong kind or unreadable, and the private
// tree and the inbox exist (a missing optional directory is only a warning, the
// two roots are checked for access and so are not).
func (s *Service) treeUsable(dir string) bool {
	rep, err := s.cfg.Lifecycle.Validate(dir)
	if err != nil || len(rep.WrongKind) > 0 || len(rep.Inaccessible) > 0 {
		return false
	}
	for _, m := range rep.Missing {
		if m == repofs.PrivateRoot || m == repofs.Inbox {
			return false
		}
	}
	return true
}

func canonicalDir(dir string) string {
	if c, err := filepath.EvalSymlinks(dir); err == nil {
		return c
	}
	return filepath.Clean(dir)
}
