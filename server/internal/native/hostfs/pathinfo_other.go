//go:build !linux

package hostfs

import (
	"errors"
	"os"
)

const capacityKind = capacityKindDarwinStatfs

// TODO(port): darwin statfs and Windows volume sampling are not carried over
// (legacy: hostfs/path_info_darwin.go, path_info_windows.go). Off Linux every
// fact is unknown: no capacity, no group, no identity.
func statVolume(string) (volume, error) {
	return volume{}, errors.New("hostfs: volume facts unsupported on this platform")
}
func inspectPlatform(string) platformInfo { return platformInfo{} }
func placeholderUnavailable(string) (bool, error) {
	// Fail closed: placeholder attributes cannot be read here, so an offline
	// cloud file cannot be ruled out (legacy: hostfs/path_info_darwin.go).
	return false, errors.New("hostfs: placeholder attributes unsupported on this platform")
}
func isMountPoint(string) (bool, error) { return false, nil }

// FileIdentity proves nothing off Linux.
func FileIdentity(*os.File, os.FileInfo) (kind, value *string, changeNanos *int64) {
	return nil, nil, nil
}
