package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

func TestCommandLine(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "absent.toml")
	cases := []struct {
		name string
		args []string
		code int
		want string
	}{
		{"no config flag", nil, 2, "missing required --config"},
		{"blank config", []string{"--config", "  "}, 2, "missing required --config"},
		{"unknown flag", []string{"--pprof-addr", "x"}, 2, "flag provided but not defined"},
		{"positional argument", []string{"--config", "a", "b"}, 2, "unexpected positional"},
		{"unreadable manifest", []string{"--config", missing}, 1, "startup failure: startup_failed"},
		{"config needs a command", []string{"config"}, 2, "usage: lumilio-server config"},
		{"unknown config command", []string{"config", "frobnicate"}, 2, "unknown config command"},
	}
	for _, c := range cases {
		var out, errb bytes.Buffer
		if code := run(c.args, &out, &errb); code != c.code || !strings.Contains(errb.String(), c.want) {
			t.Errorf("%s: exit %d, stderr %q; want exit %d containing %q", c.name, code, errb.String(), c.code, c.want)
		}
	}
}
