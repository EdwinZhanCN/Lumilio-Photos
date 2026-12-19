package logging

import (
	"bytes"
	"encoding/json"
	"errors"
	"log"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"lumilio.dev/server/internal/config"
)

func cfg(dir, level string) config.LoggingConfig {
	return config.LoggingConfig{Level: level, LogDir: dir, ConsoleFormat: "json", FileFormat: "json"}
}

func lines(t *testing.T, path string) []map[string]any {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var out []map[string]any
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if l == "" {
			continue
		}
		m := map[string]any{}
		if err := json.Unmarshal([]byte(l), &m); err != nil {
			t.Fatalf("line %q: %v", l, err)
		}
		out = append(out, m)
	}
	return out
}

func TestOpenIncomplete(t *testing.T) {
	for _, c := range []config.LoggingConfig{
		{}, {Level: "info", LogDir: t.TempDir(), ConsoleFormat: "json"},
		{Level: "loud", LogDir: t.TempDir(), ConsoleFormat: "json", FileFormat: "json"},
	} {
		if _, err := Open(c, nil); err == nil {
			t.Errorf("Open(%+v) succeeded", c)
		}
	}
}

func TestOpenRoutesByLevel(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "logs")
	var console bytes.Buffer
	r, err := Open(cfg(dir, "info"), &console)
	if err != nil {
		t.Fatal(err)
	}
	l := r.Named("x")
	l.Debug("dropped")
	l.Info("hello")
	l.Warn("careful")
	r.Security().Info("login")
	r.Security().Debug("dropped")
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}

	app := lines(t, filepath.Join(dir, "app.log"))
	if len(app) != 2 || app[0]["msg"] != "hello" || app[0]["level"] != "info" || app[0]["component"] != "x" {
		t.Fatalf("app.log = %v", app)
	}
	if _, err := time.Parse(timeLayout, app[0]["ts"].(string)); err != nil {
		t.Fatalf("ts: %v", err)
	}
	errs := lines(t, filepath.Join(dir, "error.log"))
	if len(errs) != 1 || errs[0]["msg"] != "careful" {
		t.Fatalf("error.log = %v", errs)
	}
	sec := lines(t, filepath.Join(dir, "security.log"))
	if len(sec) != 1 || sec[0]["msg"] != "login" || sec[0]["component"] != "security" {
		t.Fatalf("security.log = %v", sec)
	}
	if n := strings.Count(console.String(), "\n"); n != 2 {
		t.Fatalf("console lines = %d", n)
	}
	st, _ := os.Stat(filepath.Join(dir, "security.log"))
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("security.log mode %v", st.Mode())
	}
}

func TestErrorLogFollowsLevelFloor(t *testing.T) {
	dir := t.TempDir()
	r, err := Open(cfg(dir, "error"), nil)
	if err != nil {
		t.Fatal(err)
	}
	r.Logger().Warn("w")
	r.Logger().Error("e")
	r.Close()
	if got := lines(t, filepath.Join(dir, "error.log")); len(got) != 1 || got[0]["msg"] != "e" {
		t.Fatalf("error.log = %v", got)
	}
}

func TestNilRuntimeIsSafe(t *testing.T) {
	var r *Runtime
	r.Logger().Info("x")
	r.Security().Info("x")
	r.Named("a").Info("x")
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestCloseIsIdempotent(t *testing.T) {
	r, err := Open(cfg(t.TempDir(), "info"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestLevelOrdering(t *testing.T) {
	// Property: for every configured level, a record reaches app.log iff its
	// level is at or above it, and error.log iff at or above max(level, warn).
	levels := []slog.Level{slog.LevelDebug, slog.LevelInfo, slog.LevelWarn, slog.LevelError}
	for _, cl := range []string{"debug", "info", "warn", "error"} {
		var lvl slog.Level
		_ = lvl.UnmarshalText([]byte(cl))
		dir := t.TempDir()
		r, err := Open(cfg(dir, cl), nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, l := range levels {
			r.Logger().Log(t.Context(), l, l.String())
		}
		r.Close()
		for _, name := range []string{"app.log", "error.log"} {
			floor := lvl
			if name == "error.log" && floor < slog.LevelWarn {
				floor = slog.LevelWarn
			}
			want := 0
			for _, l := range levels {
				if l >= floor {
					want++
				}
			}
			if got := len(lines(t, filepath.Join(dir, name))); got != want {
				t.Errorf("level %s %s: %d lines, want %d", cl, name, got, want)
			}
		}
	}
}

func TestLogRequest(t *testing.T) {
	cases := []struct {
		status int
		cause  error
		level  string
		msg    string
	}{
		{200, nil, "", ""}, {399, nil, "", ""},
		{404, nil, "warn", "http request rejected"},
		{404, errors.New("c"), "warn", "http request rejected"},
		{500, errors.New("c"), "error", "http request failed"},
	}
	for _, c := range cases {
		var buf bytes.Buffer
		l := slog.New(newHandler(&buf, "json", slog.LevelDebug))
		LogRequest(t.Context(), l, Request{Method: "GET", Path: "/p", Status: c.status,
			Duration: 1500 * time.Microsecond, RequestID: "r1", Cause: c.cause,
			ProblemCode: "not_found", ProblemType: "urn:t", ProblemInstance: "/p#r1"})
		if c.level == "" {
			if buf.Len() != 0 {
				t.Errorf("status %d logged %q", c.status, buf.String())
			}
			continue
		}
		var m map[string]any
		if err := json.Unmarshal(buf.Bytes(), &m); err != nil {
			t.Fatal(err)
		}
		if m["level"] != c.level || m["msg"] != c.msg || m["duration_ms"] != 1.5 || m["request_id"] != "r1" ||
			m["problem_code"] != "not_found" || m["problem_type"] != "urn:t" || m["problem_instance"] != "/p#r1" {
			t.Errorf("status %d: %v", c.status, m)
		}
		if _, has := m["error"]; has != (c.cause != nil) {
			t.Errorf("status %d: error key %v", c.status, has)
		}
	}
	var buf bytes.Buffer
	LogRequest(t.Context(), slog.New(newHandler(&buf, "json", slog.LevelDebug)), Request{Status: 400})
	for _, k := range []string{"problem_code", "problem_type", "problem_instance"} {
		if strings.Contains(buf.String(), k) {
			t.Errorf("unset %s emitted: %s", k, buf.String())
		}
	}
	LogRequest(t.Context(), nil, Request{})
}

func TestSecurityLoggerIsIsolatedAndAlwaysEnabled(t *testing.T) {
	dir := t.TempDir()
	r, err := Open(cfg(dir, "error"), nil)
	if err != nil {
		t.Fatal(err)
	}
	r.Security().Warn("temporary access issued", "temporary_password", "OnlyInSecurity9")
	r.Security().Debug("dropped")
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	sec, err := os.ReadFile(filepath.Join(dir, "security.log"))
	if err != nil || !strings.Contains(string(sec), "OnlyInSecurity9") || strings.Contains(string(sec), "dropped") {
		t.Fatalf("security.log = %q, %v", sec, err)
	}
	for _, name := range []string{"app.log", "error.log"} {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "OnlyInSecurity9") {
			t.Errorf("%s holds security event", name)
		}
	}
}

func TestRedirectStandardLog(t *testing.T) {
	log.SetPrefix("pre: ")
	defer log.SetPrefix("")
	var buf bytes.Buffer
	restore := RedirectStandardLog(slog.New(newHandler(&buf, "json", slog.LevelDebug)))
	_ = log.Default().Output(0, "from std") // the redirect under test
	restore()
	if log.Prefix() != "pre: " {
		t.Errorf("prefix not restored: %q", log.Prefix())
	}
	var m map[string]any
	if err := json.Unmarshal(buf.Bytes(), &m); err != nil {
		t.Fatalf("%q: %v", buf.String(), err)
	}
	if m["msg"] != "from std" || m["component"] != "stdlib" || m["level"] != "info" {
		t.Fatalf("%v", m)
	}
}

func TestAudit(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "logs"), 0o755); err != nil {
		t.Fatal(err)
	}
	p := NewAuditProvider(nil, "logs", false)
	a := p.ForPath(root)
	if a != p.ForPath(root) {
		t.Fatal("not cached")
	}
	a.Operation("repository.open", slog.String("k", "v"))
	a.Error("repository.open", errors.New("boom"))
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	ops := lines(t, filepath.Join(root, "logs", "operations.log"))
	if len(ops) != 1 || ops[0]["result"] != "ok" || ops[0]["operation"] != "repository.open" || ops[0]["k"] != "v" {
		t.Fatalf("operations.log = %v", ops)
	}
	errs := lines(t, filepath.Join(root, "logs", "error.log"))
	if len(errs) != 1 || errs[0]["result"] != "error" || errs[0]["error"] != "boom" {
		t.Fatalf("error.log = %v", errs)
	}
	st, _ := os.Stat(filepath.Join(root, "logs", "operations.log"))
	if st.Mode().Perm() != 0o644 {
		t.Fatalf("mode %v", st.Mode())
	}
	// reopen after Close appends
	p.ForPath(root).Operation("again")
	p.Close()
	if n := len(lines(t, filepath.Join(root, "logs", "operations.log"))); n != 2 {
		t.Fatalf("after reopen %d lines", n)
	}
}

func TestAuditNoop(t *testing.T) {
	root := t.TempDir() // no logs directory
	for _, p := range []AuditProvider{NewAuditProvider(nil, "logs", false), NewAuditProvider(nil, "", false), NoopAuditProvider()} {
		a := p.ForPath(root)
		a.Operation("x")
		a.Error("x", nil)
		if err := p.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "logs")); err == nil {
		t.Fatal("created logs directory")
	}
	NoopAudit().Operation("x")
}
