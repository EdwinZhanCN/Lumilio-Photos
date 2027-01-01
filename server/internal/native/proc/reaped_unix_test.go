//go:build unix

package proc

import (
	"errors"
	"syscall"
	"testing"
)

// reaped fails unless the process no longer exists: Run waited it.
func reaped(t *testing.T, pid int) {
	t.Helper()
	if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Fatalf("process %d still exists after Run returned: %v", pid, err)
	}
}
