package catalog

import (
	"errors"
	"fmt"
	"os"

	"lumilio.dev/server/internal/kernel/wait"
)

// errLockUnsupported: the filesystem has no reliable advisory lock.
var errLockUnsupported = errors.New("filesystem does not provide advisory file locks")

// ProcessLock is the exclusive OS lock on <database.path>.lock that makes
// this process the only owner of the catalog (4.3, INV-67).
type ProcessLock struct {
	file *os.File // nil: the filesystem has no locks and ownership is unproven
}

// AcquireProcessLock takes the lock, waiting at most until dl (budget
// ProcessLock). A lock held elsewhere is ErrLockHeld; a filesystem without
// locks calls warn and goes on (queue-database E5). It is taken once, before
// the first generation (6.1, 8.3).
func AcquireProcessLock(dl wait.Deadline, databasePath string, warn func(string)) (*ProcessLock, error) {
	path, err := normalizePath(databasePath)
	if err != nil {
		return nil, err
	}
	if err := ensurePrivateParent(path); err != nil {
		return nil, err
	}
	lockPath := path + ".lock"
	unproven := func(why string) (*ProcessLock, error) {
		if warn != nil {
			warn(fmt.Sprintf("catalog ownership cannot be proved on this filesystem (%s): %s", lockPath, why))
		}
		return &ProcessLock{}, nil
	}
	if networkFilesystem(path) {
		return unproven("network filesystem")
	}
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, fileMode)
	if err != nil {
		return nil, fmt.Errorf("catalog: open lock file %s: %w", lockPath, err)
	}
	// A wait of at most one poll: nothing notifies this signal.
	poll := new(wait.Signal).Waiter()
	for {
		held, err := tryLock(f)
		if err != nil {
			_ = f.Close()
			if errors.Is(err, errLockUnsupported) {
				return unproven(err.Error())
			}
			return nil, fmt.Errorf("catalog: lock %s: %w", lockPath, err)
		}
		if !held {
			return &ProcessLock{file: f}, nil
		}
		if e := dl.Err(); e != nil {
			_ = f.Close()
			return nil, fmt.Errorf("catalog: lock %s: %w (%w)", lockPath, ErrLockHeld, e)
		}
		// TODO(port): the design says the lock is awaited for the budget and not how often it is tried;
		// the old server polled every 20 ms, here the shortest named delay (Continuation, 25 ms).
		_ = poll.Wait(dl.Within(wait.Continuation))
	}
}

// Release drops the lock. It is called once, after the last generation's
// Close returned nil (4.3); further calls do nothing.
func (l *ProcessLock) Release() error {
	if l == nil || l.file == nil {
		return nil
	}
	f := l.file
	l.file = nil
	unlock(f)
	return f.Close()
}
