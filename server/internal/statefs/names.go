package statefs

import (
	"regexp"
	"strings"
	"time"
)

const (
	routineSuffix = "-library.sqlite3"
	// RestorePointPrefix marks the snapshot taken before a staged restore
	// replaces the catalog; protected from retention.
	RestorePointPrefix = "restore-point-"
	// PreUpgradePrefix marks the snapshot taken before catalog upgrade steps;
	// protected from retention.
	PreUpgradePrefix = "pre-upgrade-"
	// TmpSuffix marks an artifact that has not been finalized.
	TmpSuffix  = ".tmp"
	timeLayout = "20060102T150405.000000Z"
)

var protectedPrefixes = []string{RestorePointPrefix, PreUpgradePrefix}

var nameRe = regexp.MustCompile(`^(\d{8}T\d{6}\.\d{6}Z)-library\.sqlite3$`)

// SnapshotName is "<UTC stamp>-library.sqlite3" for now.
func SnapshotName(now time.Time) string { return now.UTC().Format(timeLayout) + routineSuffix }

// ManifestName is the sidecar name of a snapshot name.
func ManifestName(snapshotName string) string {
	return strings.TrimSuffix(snapshotName, ".sqlite3") + "-manifest.json"
}

// ParseName reads the creation time from a routine snapshot name.
func ParseName(name string) (time.Time, bool) {
	m := nameRe.FindStringSubmatch(name)
	if m == nil {
		return time.Time{}, false
	}
	t, err := time.Parse(timeLayout, m[1])
	if err != nil {
		return time.Time{}, false
	}
	return t, true
}

// IsRoutineName reports whether name is a completed routine snapshot name.
func IsRoutineName(name string) bool { _, ok := ParseName(name); return ok }

// ParseSnapshotName accepts routine and protected snapshot names.
func ParseSnapshotName(name string) (time.Time, bool) {
	for _, p := range protectedPrefixes {
		if rest, ok := strings.CutPrefix(name, p); ok {
			return ParseName(rest)
		}
	}
	return ParseName(name)
}

// IsProtectedName reports whether name is a restore-point or pre-upgrade
// snapshot with a valid stamp.
func IsProtectedName(name string) bool {
	for _, p := range protectedPrefixes {
		if rest, ok := strings.CutPrefix(name, p); ok {
			return IsRoutineName(rest)
		}
	}
	return false
}
