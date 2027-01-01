package proc

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/run"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/native/proc/proctest"
)

func sh(t *testing.T) Program {
	t.Helper()
	if _, err := exec.LookPath("sh"); err != nil {
		t.Fatalf("fixture program sh missing: %v", err)
	}
	return Program{name: "sh", command: "sh", stdin: true}
}

func dl() wait.Deadline { return wait.Cleanup.Start(clock.System()) }

func ok(b []byte) error { return nil }

func TestRunTable(t *testing.T) {
	p := sh(t)
	big := strings.Repeat("x", 4<<20)
	cases := []struct {
		name     string
		cmd      Cmd
		validate func([]byte) error
		want     error
		stdout   string
	}{
		{"success", Cmd{Program: p, Args: []string{"-c", "printf hi"}}, ok, nil, "hi"},
		{"nil validator", Cmd{Program: p, Args: []string{"-c", "true"}}, nil, ErrNoValidator, ""},
		{"zero program", Cmd{}, ok, ErrStart, ""},
		{"zero program with input", Cmd{Stdin: strings.NewReader("x")}, ok, ErrStart, ""},
		{"missing program", Cmd{Program: Program{name: "x", command: "no-such-program-xyz"}}, ok, ErrStart, ""},
		{"no stdin program given input", Cmd{Program: Program{name: "ffmpeg", command: "sh"}, Args: []string{"-c", "true"}, Stdin: strings.NewReader("x")}, ok, ErrBadArgument, ""},
		{"nul argument", Cmd{Program: p, Args: []string{"a\x00b"}}, ok, ErrBadArgument, ""},
		{"exit 3", Cmd{Program: p, Args: []string{"-c", "echo boom >&2; exit 3"}}, ok, ErrExit, ""},
		{"validator rejects", Cmd{Program: p, Args: []string{"-c", "printf bad"}},
			func([]byte) error { return errors.New("no") }, ErrInvalidOutput, ""},
		{"empty output rejected by validator", Cmd{Program: p, Args: []string{"-c", "true"}},
			func(b []byte) error {
				if len(b) == 0 {
					return errors.New("empty")
				}
				return nil
			}, ErrInvalidOutput, ""},
		{"input fully read", Cmd{Program: p, Args: []string{"-c", "cat"}, Stdin: strings.NewReader(big)}, ok, nil, big},
		{"input closed early is no failure", Cmd{Program: p, Args: []string{"-c", "printf hi"}, Stdin: strings.NewReader(big)}, ok, nil, "hi"},
		{"small input unread is no failure", Cmd{Program: p, Args: []string{"-c", "true"}, Stdin: strings.NewReader("x")}, ok, nil, ""},
		// A writer that never ends: only the kill on overflow lets it return
		// before the (long) deadline, which would be ErrTimeout.
		{"output too large", Cmd{Program: p, Args: []string{"-c", "yes"}, MaxOutput: 4}, ok, ErrOutputTooLarge, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			res, err := Run(dl(), c.cmd, c.validate)
			if c.want == nil {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if string(res.Stdout) != c.stdout {
					t.Fatalf("stdout len %d, want %d", len(res.Stdout), len(c.stdout))
				}
				return
			}
			if !errors.Is(err, c.want) {
				t.Fatalf("got %v, want %v", err, c.want)
			}
			if res.Stdout != nil {
				t.Fatalf("failed run returned output")
			}
		})
	}
}

func TestExitMessageCarriesStderr(t *testing.T) {
	p := sh(t)
	_, err := Run(dl(), Cmd{Program: p, Args: []string{"-c", "echo boom >&2; exit 3"}}, ok)
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("stderr missing from %v", err)
	}
}

var errRead = errors.New("read failed")

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, errRead }

func TestSourceErrorWraps(t *testing.T) {
	p := sh(t)
	bad := io.MultiReader(strings.NewReader("abc"), errReader{})
	_, err := Run(dl(), Cmd{Program: p, Args: []string{"-c", "cat"}, Stdin: bad}, ok)
	if !errors.Is(err, errRead) {
		t.Fatalf("got %v", err)
	}
	// Whatever the process did: here it exits 0 without reading.
	_, err = Run(dl(), Cmd{Program: p, Args: []string{"-c", "true"}, Stdin: errReader{}}, ok)
	if !errors.Is(err, errRead) {
		t.Fatalf("got %v", err)
	}
}

// clockReader advances a fake clock past the deadline and then fails, so the
// deadline has ended by the time the source error is seen.
type clockReader struct{ fake *clock.Fake }

func (c clockReader) Read([]byte) (int, error) {
	c.fake.Advance(time.Hour)
	return 0, errRead
}

func TestSourceErrorOutranksDeadline(t *testing.T) {
	p := sh(t)
	fake := clock.NewFake(time.Unix(1_700_000_000, 0))
	_, err := Run(wait.Cleanup.Start(fake), Cmd{Program: p, Args: []string{"-c", "cat"}, Stdin: clockReader{fake}}, ok)
	if !errors.Is(err, errRead) || errors.Is(err, wait.ErrTimeout) {
		t.Fatalf("got %v", err)
	}
}

// gateReader fails with errRead once its gate is closed.
type gateReader struct{ gate *wait.Gate }

func (g gateReader) Read([]byte) (int, error) {
	if err := g.gate.Wait(dl()); err != nil {
		return 0, err
	}
	return 0, errRead
}

// child is this test binary running TestChild, a program that reports its pid
// and then runs until it is killed. pid waits for the report, so the child is
// definitely running once it returns.
func child(t *testing.T) (p Program, args []string, pid func() int) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	return Program{name: "child", command: exe, stdin: true}, []string{"-test.run=^TestChild$", l.Addr().String()}, func() (pid int) {
		t.Helper()
		conn, err := l.Accept()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = conn.Close() })
		if _, err := fmt.Fscan(conn, &pid); err != nil {
			t.Fatalf("child did not report: %v", err)
		}
		return pid
	}
}

// TestChild is the program of child; with no address it tests nothing.
func TestChild(t *testing.T) {
	if flag.NArg() == 0 {
		return
	}
	conn, err := net.Dial("tcp", flag.Arg(0))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fmt.Fprintln(conn, os.Getpid()); err != nil {
		t.Fatal(err)
	}
	// Nothing is ever sent: this ends with the test that started the child.
	_, _ = io.Copy(io.Discard, conn)
}

// The deadline is a fake clock that never advances, so only the kill on a
// source error can end the child; the child is gone when Run returns.
func TestSourceErrorKillsAndWaits(t *testing.T) {
	fake := clock.NewFake(time.Unix(1_700_000_000, 0))
	gate := wait.NewGate()
	g := run.NewGroup(clock.System())
	var got error
	p, args, report := child(t)
	g.Go("proc-test", func(wait.Deadline) {
		_, got = Run(wait.Cleanup.Start(fake), Cmd{Program: p, Args: args, Stdin: gateReader{gate}}, ok)
	})
	pid := report()
	gate.Open()
	if j, err := g.Wait(dl()); err != nil || j.IsZero() {
		t.Fatalf("run did not return: %v", err)
	}
	if !errors.Is(got, errRead) {
		t.Fatalf("got %v", got)
	}
	reaped(t, pid)
}

func TestNewPrograms(t *testing.T) {
	good := Commands{Exiftool: "/bundle/exiftool", FFmpeg: "ffmpeg", FFprobe: "ffprobe"}
	ps, err := NewPrograms(good)
	if err != nil {
		t.Fatal(err)
	}
	want := []struct {
		p     Program
		name  string
		cmd   string
		stdin bool
	}{{ps.Exiftool, "exiftool", "/bundle/exiftool", true}, {ps.FFmpeg, "ffmpeg", "ffmpeg", false}, {ps.FFprobe, "ffprobe", "ffprobe", false}}
	for _, w := range want {
		if w.p.Name() != w.name || w.p.command != w.cmd || w.p.stdin != w.stdin {
			t.Errorf("%s: got %+v", w.name, w.p)
		}
	}
	for i := range 3 {
		for _, bad := range []string{"", "a\x00b"} {
			c := good
			*[]*string{&c.Exiftool, &c.FFmpeg, &c.FFprobe}[i] = bad
			if _, err := NewPrograms(c); !errors.Is(err, ErrBadArgument) {
				t.Errorf("command %d %q: got %v", i, bad, err)
			}
		}
	}
}

func TestRunsConfiguredCommand(t *testing.T) {
	dir := t.TempDir()
	command := proctest.Script(t, filepath.Join(dir, "fake-exiftool"), "cat")
	ps, err := NewPrograms(Commands{Exiftool: command, FFmpeg: "ffmpeg", FFprobe: "ffprobe"})
	if err != nil {
		t.Fatal(err)
	}
	res, err := Run(dl(), Cmd{Program: ps.Exiftool, Stdin: strings.NewReader("hello")}, ok)
	if err != nil || string(res.Stdout) != "hello" {
		t.Fatalf("got %q, %v", res.Stdout, err)
	}
}

func TestExpiredDeadlineStartsNothing(t *testing.T) {
	p := sh(t)
	var zero wait.Deadline // the zero Deadline has already passed
	_, err := Run(zero, Cmd{Program: p, Args: []string{"-c", "true"}}, ok)
	if !errors.Is(err, wait.ErrTimeout) {
		t.Fatalf("got %v", err)
	}
}

func TestStopKillsAndWaits(t *testing.T) {
	p := sh(t)
	g := run.NewGroup(clock.System())
	var got error
	g.Go("proc-test", func(stop wait.Deadline) {
		_, got = Run(stop, Cmd{Program: p, Args: []string{"-c", "sleep 30"}}, ok)
	})
	g.Stop()
	if j, err := g.Wait(dl()); err != nil || j.IsZero() {
		t.Fatalf("run did not return after stop: %v", err)
	}
	if !errors.Is(got, wait.ErrCancelled) {
		t.Fatalf("got %v", got)
	}
}

func TestSuccessKeepsWholeStderr(t *testing.T) {
	p := sh(t)
	// Far more than the tail an error message carries; the marker is at the
	// start, where a tail would have lost it.
	script := "echo Warning: first >&2; head -c 20000 /dev/zero | tr '\\0' e >&2"
	res, err := Run(dl(), Cmd{Program: p, Args: []string{"-c", script}}, ok)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Stderr) < 20000 || !strings.HasPrefix(string(res.Stderr), "Warning: first") {
		t.Fatalf("stderr len %d, start %q", len(res.Stderr), res.Stderr[:min(20, len(res.Stderr))])
	}
}

func TestStderrCappedAtMaxOutput(t *testing.T) {
	p := sh(t)
	res, err := Run(dl(), Cmd{Program: p, Args: []string{"-c", "echo abcdefghij >&2"}, MaxOutput: 4}, ok)
	if err != nil || string(res.Stderr) != "abcd" {
		t.Fatalf("got %q, %v", res.Stderr, err)
	}
}

// started runs a child in g and returns once it is definitely running, so what
// ends the run happens during it. The run's error lands in *got, read after
// g.Wait. The wait for the report is bounded by the test timeout.
func started(t *testing.T, g *run.Group, use func(stop wait.Deadline) wait.Deadline, got *error) (pid int) {
	t.Helper()
	p, args, report := child(t)
	g.Go("proc-test", func(stop wait.Deadline) {
		_, *got = Run(use(stop), Cmd{Program: p, Args: args}, ok)
	})
	return report()
}

func TestDeadlineDuringRunKillsAndWaits(t *testing.T) {
	fake := clock.NewFake(time.Unix(1_700_000_000, 0))
	g := run.NewGroup(clock.System())
	var got error
	pid := started(t, g, func(wait.Deadline) wait.Deadline { return wait.Cleanup.Start(fake) }, &got)
	fake.Advance(time.Hour)
	if j, err := g.Wait(dl()); err != nil || j.IsZero() {
		t.Fatalf("run did not return: %v", err)
	}
	if !errors.Is(got, wait.ErrTimeout) {
		t.Fatalf("got %v", got)
	}
	reaped(t, pid)
}

func TestStopDuringRunKillsAndWaits(t *testing.T) {
	g := run.NewGroup(clock.System())
	var got error
	pid := started(t, g, func(stop wait.Deadline) wait.Deadline { return stop }, &got)
	g.Stop()
	if j, err := g.Wait(dl()); err != nil || j.IsZero() {
		t.Fatalf("run did not return: %v", err)
	}
	if !errors.Is(got, wait.ErrCancelled) {
		t.Fatalf("got %v", got)
	}
	reaped(t, pid)
}
