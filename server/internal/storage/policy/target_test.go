package policy

import (
	"slices"
	"testing"

	"lumilio.dev/server/internal/kernel/problem"
)

// good is a supported, present, non-empty target on its own mount.
func good() TargetFacts {
	return TargetFacts{
		Path: "/data/a", Access: AccessPresent, SamplePath: "/data/a", Filesystem: "ext4", Platform: "linux", MountPath: "/data",
		RepoMarker: Marker{State: "absent"},
	}
}

func TestClassifyTargetRules(t *testing.T) {
	with := func(f func(*TargetFacts)) TargetFacts { x := good(); f(&x); return x }
	cases := []struct {
		name       string
		facts      TargetFacts
		nonDefault bool
		support    Support
		problem    problem.Code
		risks      []Risk
	}{
		{"rule 1 permission denied beats a failed sample", with(func(f *TargetFacts) { f.Access, f.Sample = AccessPermissionDenied, FailOther }), false, Unknown, problem.StoragePermissionDenied, nil},
		{"rule 2 unknown access", with(func(f *TargetFacts) { f.Access = AccessUnknown }), false, Unknown, problem.StorageObservationUnknown, nil},
		{"rule 2 sample failed", with(func(f *TargetFacts) { f.Sample = FailOther }), false, Unknown, problem.StorageObservationUnknown, nil},
		{"rule 2 sample denied", with(func(f *TargetFacts) { f.Sample = FailPermission }), false, Unknown, problem.StoragePermissionDenied, nil},
		{"rule 2 directory failed", with(func(f *TargetFacts) { f.Directory = FailOther }), false, Unknown, problem.StorageObservationUnknown, nil},
		{"rule 2 directory denied", with(func(f *TargetFacts) { f.Directory = FailPermission }), false, Unknown, problem.StoragePermissionDenied, nil},
		{"rule 2 placeholder read failed", with(func(f *TargetFacts) { f.PlaceholderRead = FailOther }), false, Unknown, problem.StorageObservationUnknown, nil},
		{"rule 2 placeholder read denied", with(func(f *TargetFacts) { f.PlaceholderRead = FailPermission }), false, Unknown, problem.StoragePermissionDenied, nil},
		{"rule 2 one denied among failures", with(func(f *TargetFacts) { f.Sample, f.Directory = FailOther, FailPermission }), false, Unknown, problem.StoragePermissionDenied, nil},
		{"rule 2 beats the network list", with(func(f *TargetFacts) { f.Sample, f.Filesystem = FailOther, "nfs" }), false, Unknown, problem.StorageObservationUnknown, nil},
		{"rule 3 remote", with(func(f *TargetFacts) { f.Remote = true }), false, Unsupported, problem.StorageUnsupportedFilesystem, nil},
		{"rule 3 network filesystem", with(func(f *TargetFacts) { f.Filesystem = "cifs" }), false, Unsupported, problem.StorageUnsupportedFilesystem, nil},
		{"rule 3 beats an empty filesystem name", with(func(f *TargetFacts) { f.Remote, f.Filesystem = true, "" }), false, Unsupported, problem.StorageUnsupportedFilesystem, nil},
		{"rule 4 empty filesystem", with(func(f *TargetFacts) { f.Filesystem = "" }), false, Unknown, problem.StorageObservationUnknown, nil},
		{"rule 4 blank filesystem", with(func(f *TargetFacts) { f.Filesystem = "  \t" }), false, Unknown, problem.StorageObservationUnknown, nil},
		{"rule 5 empty target in the container layer", with(func(f *TargetFacts) { f.Empty, f.MountPath = true, "/" }), false, Unsupported, problem.StorageNotAMountedVolume, nil},
		{"rule 5 holds only on linux", with(func(f *TargetFacts) { f.Empty, f.MountPath, f.Platform = true, "/", "darwin" }), false, Supported, "", nil},
		{"rule 5 holds only for a present target", with(func(f *TargetFacts) { f.Access, f.Empty, f.MountPath = AccessAbsent, true, "/" }), false, Supported, "", nil},
		{"rule 5 holds only for an empty one", with(func(f *TargetFacts) { f.MountPath = "/" }), false, Supported, "", nil},
		{"rule 5 passes at the mount point", with(func(f *TargetFacts) { f.Empty, f.MountPath = true, "/data/a" }), false, Supported, "", nil},
		{"rule 6 plain", good(), false, Supported, "", nil},
		{"rule 6 removable", with(func(f *TargetFacts) { f.Removable = true }), false, Supported, "", []Risk{RiskRemovable}},
		{"rule 6 non default", good(), true, Supported, "", []Risk{RiskNonDefault}},
		{"rule 6 cloud", with(func(f *TargetFacts) { f.CloudProvider = "dropbox" }), false, Supported, "", []Risk{RiskCloudSync}},
		{"rule 6 all three in order", with(func(f *TargetFacts) { f.Removable, f.CloudProvider = true, "icloud" }), true, Supported, "", []Risk{RiskRemovable, RiskNonDefault, RiskCloudSync}},
		{"rule 6 placeholder", with(func(f *TargetFacts) { f.Placeholder = true }), false, Supported, problem.StorageMaterializationNeeded, nil},
		{"rule 6 placeholder keeps the risks", with(func(f *TargetFacts) { f.Placeholder, f.Removable = true, true }), false, Supported, problem.StorageMaterializationNeeded, []Risk{RiskRemovable}},
	}
	for _, c := range cases {
		got := ClassifyTarget(c.facts, c.nonDefault)
		if got.Support != c.support || got.Problem != c.problem || !slices.Equal(got.Risks, c.risks) {
			t.Errorf("%s: got %s %q %v, want %s %q %v", c.name, got.Support, got.Problem, got.Risks, c.support, c.problem, c.risks)
		}
	}
}

func TestClassifyTargetRisksAreEmptyAfterAnyRefusal(t *testing.T) {
	refusing := []TargetFacts{
		func() TargetFacts {
			f := good()
			f.Access, f.Removable, f.CloudProvider = AccessPermissionDenied, true, "x"
			return f
		}(),
		func() TargetFacts { f := good(); f.Sample, f.Removable = FailOther, true; return f }(),
		func() TargetFacts { f := good(); f.Remote, f.Removable = true, true; return f }(),
		func() TargetFacts { f := good(); f.Filesystem, f.Removable = "", true; return f }(),
		func() TargetFacts { f := good(); f.Empty, f.MountPath, f.Removable = true, "/", true; return f }(),
	}
	for i, f := range refusing {
		if got := ClassifyTarget(f, true); len(got.Risks) != 0 || got.CanCreate {
			t.Errorf("case %d: risks %v canCreate %v after a refusal", i, got.Risks, got.CanCreate)
		}
	}
}

// The network list of storage_assessment.go:92-100, term by term: the name
// itself, name+".", name+"fs" and the nfs prefix, in any case and padded.
func TestNetworkFilesystemList(t *testing.T) {
	names := []string{"nfs", "cifs", "smb", "afp", "sshfs", "fuse.sshfs", "9p", "webdav", "davfs", "fuse.davfs", "ceph", "afs"}
	for _, n := range names {
		for _, v := range []string{n, "  " + n + "\n", upper(n), n + ".x", n + "fs", n + "fs3"} {
			if !networkFilesystem(v) {
				t.Errorf("%q is a network filesystem (%s)", v, n)
			}
		}
	}
	for _, v := range []string{"nfs4", "nfsd", "NFS4"} {
		if !networkFilesystem(v) {
			t.Errorf("%q starts with nfs", v)
		}
	}
	for _, v := range []string{"ext4", "xfs", "btrfs", "apfs", "ntfs", "exfat", "zfs", "fuse", "fuseblk", "tmpfs", "overlay", "smbx", "cephx", "afsx", "9px", ""} {
		if networkFilesystem(v) {
			t.Errorf("%q is not on the list", v)
		}
	}
}

func upper(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'a' && c <= 'z' {
			b[i] = c - 32
		}
	}
	return string(b)
}

func TestCanCreate(t *testing.T) {
	with := func(f func(*TargetFacts)) TargetFacts { x := good(); f(&x); return x }
	cases := []struct {
		name  string
		facts TargetFacts
		want  bool
	}{
		{"absent target, no marker", with(func(f *TargetFacts) { f.Access = AccessAbsent }), true},
		{"empty present target at a mount point", with(func(f *TargetFacts) { f.Empty, f.MountPath = true, f.SamplePath }), true},
		{"non-empty present target", good(), false},
		{"valid marker", with(func(f *TargetFacts) { f.Access, f.RepoMarker = AccessAbsent, Marker{State: "valid", ID: "x"} }), false},
		{"corrupt marker", with(func(f *TargetFacts) { f.Access, f.RepoMarker = AccessAbsent, Marker{State: "corrupt"} }), false},
		{"unsupported filesystem", with(func(f *TargetFacts) { f.Access, f.Filesystem = AccessAbsent, "nfs" }), false},
		{"placeholder problem", with(func(f *TargetFacts) { f.Access, f.Placeholder = AccessAbsent, true }), false},
		{"unknown observation", with(func(f *TargetFacts) { f.Access, f.Sample = AccessAbsent, FailOther }), false},
	}
	for _, c := range cases {
		if got := ClassifyTarget(c.facts, false).CanCreate; got != c.want {
			t.Errorf("%s: CanCreate %v, want %v", c.name, got, c.want)
		}
	}
}
