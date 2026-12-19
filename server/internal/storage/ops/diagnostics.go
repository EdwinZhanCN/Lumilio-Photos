package ops

import (
	"path/filepath"
	"time"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/native/hostfs"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/storage"
)

// Diagnostic is the diagnostics of one Storage Location or Repository: the
// sampled facts of its filesystem next to the catalog's.
type Diagnostic struct {
	TargetType, TargetID, ParentTargetID, Name string
	Path, CanonicalPath                        string
	Kind, Role                                 string
	Reachability                               string
	Info                                       hostfs.PathInfo
	SafetyMargin, WritableBudget               uint64
	LockHolder                                 string
	LastCoordination                           *time.Time
	MarkerUUID                                 string
	RegisteredMountFingerprint                 string
	MountFingerprintChanged                    bool
}

// Diagnostics samples every Storage Location and Repository path (legacy:
// api/storage/diagnostics.go storageDiagnostics). With redact, every host path
// becomes its digest (the support bundle).
func (s *Service) Diagnostics(r *catalog.Reader, dl wait.Deadline, redact bool) ([]Diagnostic, error) {
	locs, err := s.cfg.Catalog.Locations(r, dl)
	if err != nil {
		return nil, err
	}
	repos, err := s.cfg.Catalog.Repositories(r, dl)
	if err != nil {
		return nil, err
	}
	out := make([]Diagnostic, 0, len(locs)+len(repos))
	for _, l := range locs {
		info := hostfs.InspectPath(l.Path)
		d := s.diagnostic("storage_location", l.ID.String(), "", l.Name, l.Path, string(l.Status), l.ID.String(), info, redact, access.KindStorageLocation)
		d.Kind, d.RegisteredMountFingerprint = string(l.Kind), l.MountFingerprint
		d.MountFingerprintChanged = l.MountFingerprint != "" && info.MountFingerprint != "" && l.MountFingerprint != info.MountFingerprint
		out = append(out, d)
	}
	for _, rp := range repos {
		info := hostfs.InspectPath(rp.Path)
		d := s.diagnostic("repository", rp.ID.String(), rp.Location.String(), rp.Name, rp.Path, string(rp.Reachability), rp.ID.String(), info, redact, access.KindRepository)
		d.Role = string(rp.Role)
		out = append(out, d)
	}
	return out, nil
}

func (s *Service) diagnostic(targetType, targetID, parent, name, path, reach, marker string, info hostfs.PathInfo, redact bool, kind access.Kind) Diagnostic {
	lockName := ".lumiliorepo.lock"
	if kind == access.KindStorageLocation {
		lockName = ".lumilioroot.lock"
	}
	lock, _ := hostfs.InspectLock(filepath.Join(path, lockName))
	var last *time.Time
	if !lock.AcquiredAt.IsZero() {
		v := lock.AcquiredAt
		last = &v
	}
	canonical, mount := info.CanonicalPath, info.MountSource
	if redact {
		path, canonical, mount = RedactPath(path), RedactPath(canonical), RedactPath(mount)
		info.MountSource = mount
	}
	margin := storage.CapacitySafetyMargin(info.TotalBytes)
	var budget uint64
	if info.AvailableBytes > margin {
		budget = info.AvailableBytes - margin
	}
	return Diagnostic{
		TargetType: targetType, TargetID: targetID, ParentTargetID: parent, Name: name, Path: path, CanonicalPath: canonical,
		Reachability: reach, Info: info, SafetyMargin: margin, WritableBudget: budget,
		LockHolder: lock.Holder, LastCoordination: last, MarkerUUID: marker,
	}
}
