//go:build !linux && !darwin

package hostfs

import (
	"errors"
	"os"
)

// No platform here proves a shared pool.
const capacityKind = ""

// TODO(port): Windows volume sampling is not carried over (legacy:
// hostfs/path_info_windows.go). Off Linux and macOS every fact is unknown: no
// capacity, no group, no identity.
func statVolume(string) (volume, error) {
	return volume{}, errors.New("hostfs: volume facts unsupported on this platform")
}
func inspectPlatform(string) platformInfo { return platformInfo{} }
func placeholderUnavailable(string) (bool, error) {
	// Fail closed: placeholder attributes cannot be read here, so an offline
	// cloud file cannot be ruled out.
	return false, errors.New("hostfs: placeholder attributes unsupported on this platform")
}
func isMountPoint(string) (bool, error) { return false, nil }

// FileIdentity proves nothing off Linux and macOS.
func FileIdentity(*os.File, os.FileInfo) (kind, value *string, changeNanos *int64) {
	return nil, nil, nil
}
