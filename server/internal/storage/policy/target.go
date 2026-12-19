package policy

import (
	"strings"

	"lumilio.dev/server/internal/kernel/problem"
)

// Access is the reading of one Stat (legacy: storage_observation.go ReadAccess).
type Access string

// The readings of a Stat.
const (
	AccessPresent          Access = "present"
	AccessAbsent           Access = "absent"
	AccessPermissionDenied Access = "permission_denied"
	AccessUnknown          Access = "unknown"
)

// Failure classifies the error of one read: FailPermission when the error is
// fs.ErrPermission, else FailOther (storage/ops makes the call; this package
// holds no io/fs).
type Failure uint8

// The failures of a read.
const (
	FailNone Failure = iota
	FailPermission
	FailOther
)

// Marker is a marker reading: State is the repofs reading's name ("valid",
// "absent", "permission_denied", "unknown", "corrupt", "unsupported_version");
// ID is the marker's id when State is "valid", else "".
type Marker struct{ State, ID string }

// TargetFacts is one observation of a create or open target, made by
// storage/ops (DESIGN 11, "The observation").
type TargetFacts struct {
	Path            string // the resolved target, cleaned; never leaves the server
	Access          Access // the Stat of Path
	Sample          Failure
	SamplePath      string // the canonical sample directory, cleaned
	Filesystem      string
	Platform        string // runtime.GOOS
	MountID         string
	MountSource     string
	MountPath       string
	Device          string
	Remote          bool
	Removable       bool
	CloudProvider   string
	Directory       Failure // ReadDir(Path), read only when Access is "present"
	Empty           bool
	Placeholder     bool
	PlaceholderRead Failure
	RootMarker      Marker
	RepoMarker      Marker
}

// Support is the verdict of the classification.
type Support string

// The supports.
const (
	Supported   Support = "supported"
	Unsupported Support = "unsupported"
	Unknown     Support = "unknown"
)

// Risk is a placement risk an administrator acknowledges.
type Risk string

// The risks, in the order a classification lists them.
const (
	RiskRemovable    Risk = "removable_storage"
	RiskNonDefault   Risk = "non_default_location"
	RiskCloudSync    Risk = "cloud_sync_directory"
	RiskMountChanged Risk = "mount_fingerprint_changed"
)

// Classification is what ClassifyTarget decides.
type Classification struct {
	Support   Support
	Problem   problem.Code
	Risks     []Risk
	CanCreate bool
}

// networkFilesystems is the list of storage_assessment.go:92-100, exactly.
var networkFilesystems = []string{"nfs", "cifs", "smb", "afp", "sshfs", "fuse.sshfs", "9p", "webdav", "davfs", "fuse.davfs", "ceph", "afs"}

func networkFilesystem(fs string) bool {
	v := strings.ToLower(strings.TrimSpace(fs))
	for _, p := range networkFilesystems {
		if v == p || strings.HasPrefix(v, p+".") || strings.HasPrefix(v, p+"fs") || (p == "nfs" && strings.HasPrefix(v, "nfs")) {
			return true
		}
	}
	return false
}

// ClassifyTarget is the old ClassifyStorage and the ReviewCreate half of
// DeriveStorageCapabilities, the first rule that matches deciding (legacy:
// storage_assessment.go:44-121):
//
//  1. Access "permission_denied": unknown, storage/permission-denied.
//  2. Sample, Directory or PlaceholderRead not FailNone, or Access neither
//     "present" nor "absent": unknown, storage/observation-unknown;
//     storage/permission-denied when one of the three is FailPermission.
//  3. Remote, or a network filesystem: unsupported, unsupported-filesystem.
//  4. Filesystem empty after trimming: unknown, observation-unknown.
//  5. Access "present", Empty, Platform "linux" and SamplePath != MountPath:
//     unsupported, not-a-mounted-volume.
//  6. Otherwise supported; the risks are removable, non-default, cloud sync in
//     that order; the problem is materialization-required for a placeholder.
func ClassifyTarget(f TargetFacts, nonDefault bool) Classification {
	c := classify(f, nonDefault)
	c.CanCreate = c.Support == Supported && c.Problem == "" && f.RepoMarker.State == "absent" &&
		(f.Access == AccessAbsent || f.Empty)
	return c
}

func classify(f TargetFacts, nonDefault bool) Classification {
	switch {
	case f.Access == AccessPermissionDenied:
		return Classification{Support: Unknown, Problem: problem.StoragePermissionDenied}
	case f.Sample != FailNone || f.Directory != FailNone || f.PlaceholderRead != FailNone ||
		(f.Access != AccessPresent && f.Access != AccessAbsent):
		code := problem.StorageObservationUnknown
		if f.Sample == FailPermission || f.Directory == FailPermission || f.PlaceholderRead == FailPermission {
			code = problem.StoragePermissionDenied
		}
		return Classification{Support: Unknown, Problem: code}
	case f.Remote || networkFilesystem(f.Filesystem):
		return Classification{Support: Unsupported, Problem: problem.StorageUnsupportedFilesystem}
	case strings.TrimSpace(f.Filesystem) == "":
		return Classification{Support: Unknown, Problem: problem.StorageObservationUnknown}
	case f.Access == AccessPresent && f.Empty && f.Platform == "linux" && f.SamplePath != f.MountPath:
		return Classification{Support: Unsupported, Problem: problem.StorageNotAMountedVolume}
	}
	c := Classification{Support: Supported}
	if f.Removable {
		c.Risks = append(c.Risks, RiskRemovable)
	}
	if nonDefault {
		c.Risks = append(c.Risks, RiskNonDefault)
	}
	if f.CloudProvider != "" {
		c.Risks = append(c.Risks, RiskCloudSync)
	}
	if f.Placeholder {
		c.Problem = problem.StorageMaterializationNeeded
	}
	return c
}
