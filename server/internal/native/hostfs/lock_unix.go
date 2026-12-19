//go:build linux

// TODO(port): the legacy build tag was darwin || linux (hostfs/lock_unix.go).
// darwin is not ported, so it falls into lock_other.go and fails closed: its
// filesystem cannot be named here, and a flock on a network mount is untrusted.

package hostfs

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strings"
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

// flockHeld reports whether any open file holds a flock on the file f has
// open, without taking or probing the lock: the kernel lists every held flock
// in /proc/locks as MAJ:MIN:INODE. An unreadable table is an error, never a
// reason to fall back to locking.
func flockHeld(f *os.File) (bool, error) {
	var st syscall.Stat_t
	if err := syscall.Fstat(int(f.Fd()), &st); err != nil {
		return false, fmt.Errorf("stat lock file: %w", err)
	}
	dev := st.Dev
	major := (dev>>8)&0xfff | (dev>>32)&^uint64(0xfff)
	minor := dev&0xff | (dev>>12)&^uint64(0xff)
	want := fmt.Sprintf("%02x:%02x:%d", major, minor, st.Ino)
	table, err := os.Open("/proc/locks")
	if err != nil {
		return false, fmt.Errorf("%w: read /proc/locks: %w", ErrLockUnsupported, err)
	}
	defer func() { _ = table.Close() }()
	scanner := bufio.NewScanner(table)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) > 5 && fields[1] == "FLOCK" && fields[5] == want {
			return true, nil
		}
	}
	if err := scanner.Err(); err != nil {
		return false, fmt.Errorf("%w: scan /proc/locks: %w", ErrLockUnsupported, err)
	}
	return false, nil
}
