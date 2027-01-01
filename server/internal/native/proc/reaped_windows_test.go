package proc

import (
	"errors"
	"testing"

	"golang.org/x/sys/windows"
)

// reaped fails unless the process has ended. Its identifier stays valid while
// any handle to it is open, so an ended process may still be found.
func reaped(t *testing.T, pid int) {
	t.Helper()
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
		return // no such process
	}
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = windows.CloseHandle(h) }()
	if state, err := windows.WaitForSingleObject(h, 0); err != nil || state != windows.WAIT_OBJECT_0 {
		t.Fatalf("process %d still runs after Run returned: %d, %v", pid, state, err)
	}
}
