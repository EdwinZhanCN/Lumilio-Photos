package hostfs

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/windows"
)

// The Windows lock is LockFileEx on the first byte of the lock file
// (contract/repository-format.md 2.3). A Windows lock also stops every other
// handle from reading the bytes it covers, which is why the holder record
// starts after that byte.
const lockedBytes = 1

// openLockFile opens the lock file for reading and writing. Unlike os.OpenFile
// it lets others delete the file while it is open, as every other system does:
// a folder whose Repository is registered can still be removed.
func openLockFile(path string, create bool) (*os.File, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	disposition := uint32(windows.OPEN_EXISTING)
	if create {
		disposition = windows.OPEN_ALWAYS
	}
	h, err := windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, disposition, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	return os.NewFile(uintptr(h), path), nil
}

func flockTry(f *os.File, exclusive bool) error {
	flags := uint32(windows.LOCKFILE_FAIL_IMMEDIATELY)
	if exclusive {
		flags |= windows.LOCKFILE_EXCLUSIVE_LOCK
	}
	err := windows.LockFileEx(windows.Handle(f.Fd()), flags, 0, lockedBytes, 0, new(windows.Overlapped))
	switch {
	case err == nil:
		return nil
	case errors.Is(err, windows.ERROR_LOCK_VIOLATION):
		return ErrLockHeld
	}
	return fmt.Errorf("%w: acquire file lock: %w", ErrLockUnsupported, err)
}

func flockRelease(f *os.File) error {
	return windows.UnlockFileEx(windows.Handle(f.Fd()), 0, lockedBytes, 0, new(windows.Overlapped))
}

// flockHeld reports whether another handle holds the exclusive lock on the
// file f has open, one of this process included, without taking or probing the
// lock: the locked byte cannot be read through f. A shared lock leaves it
// readable and is not seen; no claim takes one.
func flockHeld(f *os.File) (bool, error) {
	var first [lockedBytes]byte
	var n uint32
	err := windows.ReadFile(windows.Handle(f.Fd()), first[:], &n, new(windows.Overlapped))
	switch {
	case err == nil, errors.Is(err, windows.ERROR_HANDLE_EOF):
		return false, nil
	case errors.Is(err, windows.ERROR_LOCK_VIOLATION):
		return true, nil
	}
	return false, fmt.Errorf("%w: query file lock: %w", ErrLockUnsupported, err)
}
