// Command shim runs the sh script beside it: shim copied to fake.exe runs
// "sh fake" with its own standard streams, and its arguments in PROCTEST_ARGS,
// quoted for sh. Tests on Windows start it where other systems start the
// script itself.
package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

func main() {
	self, err := os.Executable()
	if err != nil {
		fail(err)
	}
	args := make([]string, 0, len(os.Args)-1)
	for _, a := range os.Args[1:] {
		args = append(args, "'"+strings.ReplaceAll(a, "'", `'\''`)+"'")
	}
	cmd := exec.Command("sh", strings.TrimSuffix(self, ".exe"))
	cmd.Env = append(os.Environ(), "PROCTEST_ARGS="+strings.Join(args, " ")) //nolint:forbidigo // a test program, not the server
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			os.Exit(exit.ExitCode()) //nolint:forbidigo // the script's exit code is the program's
		}
		fail(err)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "shim:", err)
	os.Exit(1) //nolint:forbidigo // a test program, not the server
}
