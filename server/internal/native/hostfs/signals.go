package hostfs

import (
	"os"
	"syscall"
)

// TerminationSignals are the signals that ask the process to shut down: the
// interrupt and SIGTERM. Each call returns a new slice, so a caller may
// modify it freely.
func TerminationSignals() []os.Signal {
	return []os.Signal{os.Interrupt, syscall.SIGTERM}
}
