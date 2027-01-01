// Package proctest makes the stand-ins tests run in place of exiftool, ffmpeg
// and ffprobe: shell scripts, which Windows cannot start by themselves.
package proctest

import (
	"os"
	"testing"
)

// Script writes the sh script body at path and returns the command that runs
// it. In the script "$0" is path on every system.
func Script(t testing.TB, path, body string) (command string) {
	t.Helper()
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+prelude+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return commandOf(t, path)
}
