package hostfs

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

// lockMetadataOffset: the first byte of the lock file is left alone; the
// holder record is written after it (legacy: hostfs/lock.go).
const lockMetadataOffset int64 = 1

var (
	// ErrLockHeld: another open file holds the lock. Nothing waited.
	ErrLockHeld = errors.New("repository OS lock is held")
	// ErrLockUnsupported: the filesystem or platform has no trusted advisory lock.
	ErrLockUnsupported = errors.New("filesystem does not provide supported repository lock semantics")
)

type lockRecord struct {
	Holder     string    `json:"holder"`
	AcquiredAt time.Time `json:"acquired_at"`
}

// LockInfo is the holder recorded in a lock file whose lock is held. The zero
// value means no process holds it.
type LockInfo struct {
	Holder     string
	AcquiredAt time.Time
}

// Lock is a held advisory lock. The lock is per open file, so Release closes
// the descriptor; a descriptor kept open would contend with its own process.
type Lock struct{ file *os.File }

// TryLock makes one non-blocking attempt on the advisory lock of lockPath,
// creating the file mode 0600, and records this process and now as holder. It
// never waits (DESIGN 6.6 row 1, amendment 159); a caller that may wait loops
// on wait. A network filesystem is ErrLockUnsupported before any file is made.
func TryLock(lockPath string, exclusive bool, now time.Time) (*Lock, error) {
	dir := filepath.Dir(lockPath)
	info := InspectPathReadOnly(dir)
	if info.Filesystem == "" {
		// The filesystem cannot be named, so a network mount cannot be ruled
		// out (contract/repository-format.md 2.3): fail closed. A directory
		// that does not exist is the ordinary open error instead.
		if _, err := os.Stat(dir); err != nil {
			return nil, fmt.Errorf("open %s: %w", lockPath, err)
		}
		return nil, fmt.Errorf("%w: filesystem of %s is unknown", ErrLockUnsupported, dir)
	}
	if LockUnsupportedFilesystem(info.Filesystem) {
		return nil, fmt.Errorf("%w: %s", ErrLockUnsupported, info.Filesystem)
	}
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", lockPath, err)
	}
	if err := flockTry(f, exclusive); err != nil {
		_ = f.Close()
		return nil, err
	}
	enc, err := json.Marshal(lockRecord{Holder: fmt.Sprintf("pid:%d", os.Getpid()), AcquiredAt: now.UTC()})
	if err == nil {
		if err = f.Truncate(lockMetadataOffset); err == nil {
			_, err = f.WriteAt(enc, lockMetadataOffset)
		}
	}
	if err == nil {
		err = f.Sync()
	}
	if err != nil {
		_ = flockRelease(f)
		_ = f.Close()
		return nil, fmt.Errorf("persist lock metadata for %s: %w", lockPath, err)
	}
	return &Lock{file: f}, nil
}

// Release drops the lock and closes the file. Further calls do nothing.
func (l *Lock) Release() {
	if l == nil || l.file == nil {
		return
	}
	_ = flockRelease(l.file)
	_ = l.file.Close()
	l.file = nil
}

// SameFile reports whether l holds the lock file at path (os.SameFile), so a
// claim of a moved tree can find the lock it already holds.
func (l *Lock) SameFile(path string) bool {
	if l == nil || l.file == nil {
		return false
	}
	a, err := l.file.Stat()
	if err != nil {
		return false
	}
	b, err := os.Stat(path)
	return err == nil && os.SameFile(a, b)
}

// InspectLock reports who holds lockPath without waiting and without ever
// taking the lock, so a concurrent single-try TryLock is not made to fail
// (DESIGN 6.6 row 1, amendment 159). A missing file or a lock nobody holds is
// the zero LockInfo: the file is evidence, not proof, so the kernel's lock
// table is consulted before the record is believed. Where the table cannot be
// read the answer is an error.
func InspectLock(lockPath string) (LockInfo, error) {
	f, err := os.OpenFile(lockPath, os.O_RDWR, 0o600)
	if errors.Is(err, os.ErrNotExist) {
		return LockInfo{}, nil
	}
	if err != nil {
		return LockInfo{}, err
	}
	defer func() { _ = f.Close() }()
	held, err := flockHeld(f)
	if err != nil {
		return LockInfo{}, err
	}
	if !held {
		return LockInfo{}, nil
	}
	if _, err := f.Seek(lockMetadataOffset, io.SeekStart); err != nil {
		return LockInfo{}, err
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return LockInfo{}, err
	}
	var rec lockRecord
	if err := json.Unmarshal(data, &rec); err != nil {
		return LockInfo{}, fmt.Errorf("decode repository lock metadata: %w", err)
	}
	return LockInfo(rec), nil
}
