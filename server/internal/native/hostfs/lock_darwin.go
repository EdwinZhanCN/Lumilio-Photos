//go:build darwin

package hostfs

import (
	"errors"
	"fmt"
	"io"
	"os"
	"syscall"
)

// flockHeld reports whether any open file holds a flock on the file f has
// open, without taking or probing the lock: F_GETLK only asks. The kernel
// keeps flock and fcntl locks in one list, so it answers for a flock too,
// one of this process included, whose owner is its open file.
func flockHeld(f *os.File) (bool, error) {
	lock := syscall.Flock_t{Type: syscall.F_WRLCK, Whence: io.SeekStart}
	for {
		err := syscall.FcntlFlock(f.Fd(), syscall.F_GETLK, &lock)
		switch {
		case err == nil:
			return lock.Type != syscall.F_UNLCK, nil
		case errors.Is(err, syscall.EINTR):
			continue
		}
		return false, fmt.Errorf("%w: query advisory file lock: %w", ErrLockUnsupported, err)
	}
}
