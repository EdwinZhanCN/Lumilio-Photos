package main

import (
	"bufio"
	"bytes"
	"context"
	"io"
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
		{"unknown mdns", []string{"--config", "a", "--host-token-stdin", "--mdns", "off"}, 2, "must be internal or external"},
		{"external mdns without a host", []string{"--config", "a", "--mdns=external"}, 2, "needs --host-token-stdin"},
		{"unreadable manifest", []string{"--config", missing}, 1, "startup failure: startup_failed"},
		{"config needs a command", []string{"config"}, 2, "usage: lumilio-server config"},
		{"unknown config command", []string{"config", "frobnicate"}, 2, "unknown config command"},
	}
	for _, c := range cases {
		var out, errb bytes.Buffer
		if code := run(c.args, strings.NewReader(""), &out, &errb); code != c.code || !strings.Contains(errb.String(), c.want) {
			t.Errorf("%s: exit %d, stderr %q; want exit %d containing %q", c.name, code, errb.String(), c.code, c.want)
		}
	}
}

func TestParseCLILifeline(t *testing.T) {
	for _, c := range []struct {
		args []string
		want cliOptions
	}{
		{[]string{"--config", "a"}, cliOptions{configPath: "a"}},
		{[]string{"--config", "a", "--exit-on-stdin-close"}, cliOptions{configPath: "a", exitOnStdinClose: true}},
		{[]string{"--config", "a", "--host-token-stdin"}, cliOptions{configPath: "a", hostTokenStdin: true}},
		{[]string{"--config", "a", "--host-token-stdin", "--mdns=external"}, cliOptions{configPath: "a", hostTokenStdin: true, externalMDNS: true}},
	} {
		if got, err := parseCLI(c.args, io.Discard); err != nil || got != c.want {
			t.Errorf("%v: %+v, %v", c.args, got, err)
		}
	}
}

func TestReadHostToken(t *testing.T) {
	token := strings.Repeat("a", 32)
	r := bufio.NewReader(strings.NewReader(token + "\nrest"))
	if got, err := readHostToken(r); err != nil || got != token {
		t.Errorf("token = %q, %v", got, err)
	}
	if rest, err := io.ReadAll(r); err != nil || string(rest) != "rest" {
		t.Errorf("after the line: %q, %v", rest, err)
	}
	for name, in := range map[string]string{
		"empty": "", "no end of line": token, "short": token[1:] + "\n", "blank": "\n",
		"space": token + " \n", "carriage return": token + "\r\n", "long": strings.Repeat("a", 513) + "\n",
	} {
		if got, err := readHostToken(bufio.NewReader(strings.NewReader(in))); err == nil {
			t.Errorf("%s: read %q", name, got)
		}
	}
}

// The context outlives whatever the parent writes and ends when it closes
// the pipe.
func TestUntilClosed(t *testing.T) {
	r, w := io.Pipe()
	ctx, cancel := untilClosed(context.Background(), r)
	defer cancel()
	if _, err := io.WriteString(w, "a line\n"); err != nil {
		t.Fatal(err)
	}
	if ctx.Err() != nil {
		t.Fatal("ended while the pipe was open")
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	<-ctx.Done()
}
