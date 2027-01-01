//go:build !linux && !darwin && !windows

package hostfs

import (
	"fmt"
	"os"
)

// Off Linux, macOS and Windows the lock is unsupported and fails closed.
func flockTry(*os.File, bool) error {
	return fmt.Errorf("%w: platform has no supported implementation", ErrLockUnsupported)
}

func flockRelease(*os.File) error { return nil }

func flockHeld(*os.File) (bool, error) {
	return false, fmt.Errorf("%w: platform has no supported implementation", ErrLockUnsupported)
}
