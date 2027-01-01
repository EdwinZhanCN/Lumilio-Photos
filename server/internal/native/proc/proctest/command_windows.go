package proctest

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
)

// prelude takes the arguments from the shim, which hands them over quoted: sh
// would read a command line Windows passes it by rules of its own.
const prelude = `eval "set -- $PROCTEST_ARGS"` + "\n"

// shim is the program of proctest/shim, built once per test binary. Beside a
// script it runs that script with sh.
var shim = sync.OnceValues(func() ([]byte, error) {
	dir, err := os.MkdirTemp("", "lumilio-proctest-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	exe := filepath.Join(dir, "shim.exe")
	if out, err := exec.Command("go", "build", "-o", exe, "lumilio.dev/server/internal/native/proc/proctest/shim").CombinedOutput(); err != nil {
		return nil, fmt.Errorf("build the script shim: %w\n%s", err, out)
	}
	return os.ReadFile(exe)
})

func commandOf(t testing.TB, script string) string {
	t.Helper()
	b, err := shim()
	if err != nil {
		t.Fatal(err)
	}
	command := script + ".exe"
	if err := os.WriteFile(command, b, 0o755); err != nil {
		t.Fatal(err)
	}
	return command
}
