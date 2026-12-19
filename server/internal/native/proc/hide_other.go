//go:build !windows

package proc

import "os/exec"

// hideConsole is a no-op off Windows, where a spawned tool has no console
// window to suppress.
func hideConsole(cmd *exec.Cmd) {}
