//go:build !linux && !darwin

package hostfs

import (
	"fmt"
	"os"
)

// TODO(port): the Windows LockFileEx lock is not carried over (legacy:
// hostfs/lock_windows.go); off Linux and macOS the lock is unsupported and
// fails closed.
func flockTry(*os.File, bool) error {
	return fmt.Errorf("%w: platform has no supported implementation", ErrLockUnsupported)
}

func flockRelease(*os.File) error { return nil }

func flockHeld(*os.File) (bool, error) {
	return false, fmt.Errorf("%w: platform has no supported implementation", ErrLockUnsupported)
}
