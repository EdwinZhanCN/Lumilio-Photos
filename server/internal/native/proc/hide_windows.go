package proc

import (
	"os/exec"
	"syscall"
)

// createNoWindow is the Win32 CREATE_NO_WINDOW process-creation flag. The
// desktop build has no console of its own, so every console tool would flash
// a window per spawn (legacy: foundation/sysproc).
const createNoWindow = 0x08000000

// hideConsole suppresses the console window of a spawned tool, preserving any
// flags already set.
func hideConsole(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.HideWindow = true
	cmd.SysProcAttr.CreationFlags |= createNoWindow
}
