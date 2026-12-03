//go:build !darwin && !linux && !windows

package hostfs

import "os"

// FileIdentity returns the native identity kind, value, and change time of an
// opened file, or nils when the platform cannot prove one.
func FileIdentity(_ *os.File, _ os.FileInfo) (*string, *string, *int64) {
	return nil, nil, nil
}
