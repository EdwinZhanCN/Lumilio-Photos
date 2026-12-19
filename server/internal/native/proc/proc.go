// Package proc is the one subprocess runner of the server (DESIGN 12, rule
// proc-edge, INV-72). A run succeeds only when the process exited 0, its
// standard output passed the caller's validator, and its input, if it has one,
// was read from its source without a read error. Every started
// process is waited before Run returns.
package proc

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"time"

	"lumilio.dev/server/internal/kernel/wait"
)

// Program is one of the three fixed programs the server starts. Its fields
// are unexported and NewPrograms makes it, so a run names a fixed program and
// data never names one (INV-35, U21). The zero value is refused by Run.
type Program struct {
	name    string // "exiftool", "ffmpeg" or "ffprobe"
	command string // what starts it: a bare name looked up on PATH, or a path
	stdin   bool   // whether it reads standard input
}

// Name is the fixed program name, for messages and logs.
func (p Program) Name() string { return p.name }

// Commands are the configured commands (config.Tools).
type Commands struct{ Exiftool, FFmpeg, FFprobe string }

// Programs are the fixed programs, made once per process from the manifest.
type Programs struct{ Exiftool, FFmpeg, FFprobe Program }

// NewPrograms refuses an empty command or one with a NUL byte. It looks
// nothing up and starts nothing: a missing program fails the run that needs
// it (ErrStart). Only exiftool reads standard input (DESIGN 12).
func NewPrograms(c Commands) (Programs, error) {
	for _, x := range []struct{ name, cmd string }{
		{"exiftool", c.Exiftool}, {"ffmpeg", c.FFmpeg}, {"ffprobe", c.FFprobe},
	} {
		if x.cmd == "" {
			return Programs{}, fmt.Errorf("%w: empty command for %s", ErrBadArgument, x.name)
		}
		if strings.IndexByte(x.cmd, 0) >= 0 {
			return Programs{}, fmt.Errorf("%w: NUL byte in command for %s", ErrBadArgument, x.name)
		}
	}
	return Programs{
		Exiftool: Program{name: "exiftool", command: c.Exiftool, stdin: true},
		FFmpeg:   Program{name: "ffmpeg", command: c.FFmpeg},
		FFprobe:  Program{name: "ffprobe", command: c.FFprobe},
	}, nil
}

// DefaultMaxOutput bounds captured standard output when Cmd.MaxOutput is zero.
const DefaultMaxOutput = 64 << 20

// stderrTail is how much of standard error an error message carries.
const stderrTail = 4 << 10

// waitDelay bounds how long Wait lingers on pipes a grandchild still holds
// after the process was killed.
const waitDelay = 2 * time.Second

// Cmd is one run.
type Cmd struct {
	Program Program
	Args    []string
	// Stdin is the process's input; nil means none (the null device). Only a
	// program that reads standard input (exiftool) may be given one; the
	// process closing it early is never a failure, a source read error
	// always is.
	Stdin io.Reader
	// MaxOutput bounds captured stdout; zero means DefaultMaxOutput. Output
	// beyond it fails the run. It also bounds captured stderr, which is
	// instead cut at the bound (the first MaxOutput bytes are kept, the rest
	// is dropped) and never fails the run.
	MaxOutput int
}

// Result is what a successful run produced.
type Result struct {
	Stdout []byte
	// Stderr is the whole of standard error up to the MaxOutput bound; callers
	// inspect it for warnings (legacy exif/extract.go).
	Stderr []byte
}

var (
	// ErrNoValidator: Run was given no validator (INV-72).
	ErrNoValidator = errors.New("proc: no output validator")
	// ErrBadArgument: an argument cannot be passed to a process.
	ErrBadArgument = errors.New("proc: bad argument")
	// ErrStart: the process could not be started (missing program, say).
	ErrStart = errors.New("proc: cannot start")
	// ErrExit: the process exited non-zero or was killed by a signal.
	ErrExit = errors.New("proc: process failed")
	// ErrInvalidOutput: the validator rejected the output.
	ErrInvalidOutput = errors.New("proc: invalid output")
	// ErrOutputTooLarge: stdout passed MaxOutput.
	ErrOutputTooLarge = errors.New("proc: output too large")
)

// Run starts cmd, waits for it within dl and returns its output only when
// every condition of success holds. A deadline that ends first kills the
// process, waits it, and returns wait.ErrTimeout or wait.ErrCancelled.
func Run(dl wait.Deadline, cmd Cmd, validate func(stdout []byte) error) (Result, error) {
	if validate == nil {
		return Result{}, ErrNoValidator
	}
	if cmd.Program.name == "" || cmd.Program.command == "" {
		return Result{}, fmt.Errorf("%w: no program", ErrStart)
	}
	if cmd.Stdin != nil && !cmd.Program.stdin {
		return Result{}, fmt.Errorf("%w: %s takes no standard input", ErrBadArgument, cmd.Program.name)
	}
	for _, a := range cmd.Args {
		if strings.IndexByte(a, 0) >= 0 {
			return Result{}, fmt.Errorf("%w: NUL byte", ErrBadArgument)
		}
	}
	if err := dl.Err(); err != nil {
		return Result{}, err
	}
	limit := cmd.MaxOutput
	if limit <= 0 {
		limit = DefaultMaxOutput
	}

	dctx, dcancel := dl.Context()
	defer dcancel()
	// Output past the bound kills the process: a writer blocked on a pipe
	// nobody reads would otherwise live until the deadline.
	ctx, cancel := context.WithCancel(dctx)
	defer cancel()

	c := exec.CommandContext(ctx, cmd.Program.command, cmd.Args...)
	c.WaitDelay = waitDelay
	hideConsole(c)

	var in *sourceReader
	if cmd.Stdin != nil {
		in = &sourceReader{r: cmd.Stdin, onErr: cancel}
		c.Stdin = in
	}
	out := &limitedBuffer{limit: limit, onOver: cancel}
	var errBuf bytes.Buffer
	c.Stdout = out
	c.Stderr = &capWriter{buf: &errBuf, limit: limit}

	if err := c.Start(); err != nil {
		if e := dl.Err(); e != nil {
			return Result{}, e
		}
		return Result{}, fmt.Errorf("%w: %s: %w", ErrStart, cmd.Program.name, err)
	}
	werr := c.Wait() // always: every started process is waited (INV-72)

	// A source read error outranks the deadline: it always fails the run with
	// an error wrapping the source's own (DESIGN 12, INV-72).
	if in != nil && in.err != nil {
		return Result{}, fmt.Errorf("proc: read source for %s: %w", cmd.Program.name, in.err)
	}
	if e := dl.Err(); e != nil {
		return Result{}, e
	}
	if out.over {
		return Result{}, ErrOutputTooLarge
	}
	if werr != nil {
		var ee *exec.ExitError
		if errors.As(werr, &ee) {
			return Result{}, fmt.Errorf("%w: %s: %w: %s", ErrExit, cmd.Program.name, ee, strings.TrimSpace(tail(errBuf.Bytes(), stderrTail)))
		}
		return Result{}, fmt.Errorf("%w: %s: %w", ErrExit, cmd.Program.name, werr)
	}
	if err := validate(out.buf.Bytes()); err != nil {
		return Result{}, fmt.Errorf("%w: %w", ErrInvalidOutput, err)
	}
	return Result{Stdout: out.buf.Bytes(), Stderr: errBuf.Bytes()}, nil
}

// sourceReader records a read error of the source (anything but its end) and
// kills the process on one. A process closing its input early is not an error
// of the source: the copy just ends.
type sourceReader struct {
	r     io.Reader
	err   error
	onErr func()
}

func (c *sourceReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	if err != nil && err != io.EOF {
		c.err = err
		c.onErr()
	}
	return n, err
}

// limitedBuffer collects up to limit bytes and fails the copy beyond that.
type limitedBuffer struct {
	buf   bytes.Buffer
	limit int
	over  bool
	// onOver is called once when the bound is passed.
	onOver func()
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	if l.buf.Len()+len(p) > l.limit {
		l.over = true
		l.onOver()
		return 0, ErrOutputTooLarge
	}
	return l.buf.Write(p)
}

// capWriter keeps the first limit bytes written and drops the rest. It never
// fails a write: a full stderr must not stop the process.
type capWriter struct {
	buf   *bytes.Buffer
	limit int
}

func (c *capWriter) Write(p []byte) (int, error) {
	if room := c.limit - c.buf.Len(); room > 0 {
		c.buf.Write(p[:min(room, len(p))])
	}
	return len(p), nil
}

// tail is the last n bytes of b as a string.
func tail(b []byte, n int) string {
	if len(b) > n {
		b = b[len(b)-n:]
	}
	return string(b)
}
