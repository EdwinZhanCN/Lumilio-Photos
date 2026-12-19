//go:build !linux

package hostfs

import (
	"fmt"
	"os"
)

// TODO(port): the darwin flock and Windows LockFileEx locks are not carried
// over (legacy: hostfs/lock_unix.go, lock_windows.go); off Linux the lock is
// unsupported and fails closed.
func flockTry(*os.File, bool) error {
	return fmt.Errorf("%w: platform has no supported implementation", ErrLockUnsupported)
}

func flockRelease(*os.File) error { return nil }

func flockHeld(*os.File) (bool, error) {
	return false, fmt.Errorf("%w: platform has no supported implementation", ErrLockUnsupported)
}
