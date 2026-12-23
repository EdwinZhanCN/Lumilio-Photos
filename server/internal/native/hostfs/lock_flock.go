//go:build linux || darwin

package hostfs

import (
	"errors"
	"fmt"
	"os"
	"syscall"
)

func flockTry(f *os.File, exclusive bool) error {
	mode := syscall.LOCK_SH
	if exclusive {
		mode = syscall.LOCK_EX
	}
	for {
		err := syscall.Flock(int(f.Fd()), mode|syscall.LOCK_NB)
		switch {
		case err == nil:
			return nil
		case errors.Is(err, syscall.EINTR):
			continue
		case errors.Is(err, syscall.EWOULDBLOCK):
			return ErrLockHeld
		}
		return fmt.Errorf("%w: acquire advisory file lock: %w", ErrLockUnsupported, err)
	}
}

func flockRelease(f *os.File) error { return syscall.Flock(int(f.Fd()), syscall.LOCK_UN) }
