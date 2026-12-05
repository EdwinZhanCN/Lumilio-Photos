//go:build !linux && !darwin && !windows

package hostfs

import "errors"

// StatVolume returns the total and available bytes and the filesystem type of
// the volume that contains path.
func StatVolume(string) (uint64, uint64, string, error) {
	return 0, 0, "", errors.New("volume capacity inspection is unsupported on this platform")
}

// InspectPlatform returns the mount and identity facts of path.
func InspectPlatform(string) PlatformInfo { return PlatformInfo{} }

// CapacityGroupKeyForPath cannot prove a shared backing capacity pool on an
// unsupported platform, so grouping stays unknown.
func CapacityGroupKeyForPath(string, string) string { return "" }

// PlaceholderUnavailable reports whether path is a cloud placeholder whose
// contents are not on this host.
func PlaceholderUnavailable(string) (bool, error) { return false, nil }
