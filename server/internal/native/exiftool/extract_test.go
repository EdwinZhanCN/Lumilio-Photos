package exiftool

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"

	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/native/proc"
)

// fakeExiftool writes a shell script that stands for exiftool and returns the
// Extractor over it, with the path of the script (its arguments land in
// <script>.args, its input in <script>.in).
func fakeExiftool(t *testing.T, body string, o Options) (*Extractor, string) {
	t.Helper()
	script := filepath.Join(t.TempDir(), "exiftool")
	text := "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$0.args\"\n" + body + "\n"
	if err := os.WriteFile(script, []byte(text), 0o755); err != nil {
		t.Fatal(err)
	}
	progs, err := proc.NewPrograms(proc.Commands{Exiftool: script, FFmpeg: "ffmpeg", FFprobe: "ffprobe"})
	if err != nil {
		t.Fatal(err)
	}
	e, err := New(progs.Exiftool, o)
	if err != nil {
		t.Fatal(err)
	}
	return e, script
}

func dl() wait.Deadline {
	return wait.Cleanup.Start(clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)))
}

func TestExtractPassesArgsAndWholeSource(t *testing.T) {
	e, script := fakeExiftool(t, `cat > "$0.in"; printf '[{"Make":"Canon","ISO":"200"}]'`, Options{})
	src := strings.Repeat("0123456789", 1000)
	r, err := e.Extract(dl(), strings.NewReader(src), KindPhoto, int64(len(src)), now)
	if err != nil {
		t.Fatal(err)
	}
	if r.Photo.CameraMake != "Canon" || r.Photo.IsoSpeed != 200 {
		t.Fatalf("photo: %+v", r.Photo)
	}
	got, err := os.ReadFile(script + ".in")
	if err != nil || string(got) != src {
		t.Fatalf("input: %d bytes, %v", len(got), err)
	}
	args, _ := os.ReadFile(script + ".args")
	want, _ := e.Args(KindPhoto)
	if !reflect.DeepEqual(strings.Split(strings.TrimSuffix(string(args), "\n"), "\n"), want) {
		t.Fatalf("args: %q", args)
	}
}

func TestArgsTable(t *testing.T) {
	head := []string{"-j", "-charset", "utf8", "-ignoreMinorErrors"}
	cases := []struct {
		name string
		o    Options
		kind Kind
		want []string
	}{
		{"photo", Options{}, KindPhoto, append(append(append([]string{}, head...), prefixed(photoTags)...), "-")},
		{"video fast", Options{FastMode: true}, KindVideo, append(append(append(append([]string{}, head...), "-fast"), prefixed(videoTags)...), "-")},
		{"audio", Options{}, KindAudio, append(append(append([]string{}, head...), prefixed(audioTags)...), "-")},
		{"raw asks for everything", Options{IncludeRaw: true}, KindAudio, append(append([]string{}, head...), "-")},
		{"raw and fast", Options{IncludeRaw: true, FastMode: true}, KindPhoto, append(append([]string{}, head...), "-fast", "-")},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e, _ := fakeExiftool(t, "true", c.o)
			got, err := e.Args(c.kind)
			if err != nil || !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %q, %v", got, err)
			}
		})
	}
	e, _ := fakeExiftool(t, "true", Options{})
	if _, err := e.Args("SOUND"); !errors.Is(err, ErrBadRequest) {
		t.Fatalf("bad kind: %v", err)
	}
	// A tag is never mistaken for a flag by a data-free table.
	for _, tags := range [][]string{photoTags, videoTags, audioTags} {
		for _, tag := range tags {
			if tag == "" || strings.HasPrefix(tag, "-") {
				t.Fatalf("tag %q", tag)
			}
		}
	}
}

func prefixed(tags []string) []string {
	out := make([]string, len(tags))
	for i, t := range tags {
		out[i] = "-" + t
	}
	return out
}

func TestExtractEarlyCloseOfInputIsNoFailure(t *testing.T) {
	e, _ := fakeExiftool(t, `printf '[{"Make":"Sony"}]'`, Options{})
	big := strings.Repeat("x", 8<<20)
	r, err := e.Extract(dl(), strings.NewReader(big), KindPhoto, int64(len(big)), now)
	if err != nil {
		t.Fatalf("a process that stops reading early must not fail the run: %v", err)
	}
	if r.Photo.CameraMake != "Sony" {
		t.Fatalf("photo: %+v", r.Photo)
	}
}

type failingReader struct{ err error }

func (f failingReader) Read([]byte) (int, error) { return 0, f.err }

func TestExtractFailures(t *testing.T) {
	srcErr := errors.New("disk on fire")
	cases := []struct {
		name string
		body string
		in   any
		want error
	}{
		{name: "non-zero exit", body: `cat >/dev/null; echo bad >&2; exit 2`, want: proc.ErrExit},
		{name: "not json", body: `cat >/dev/null; printf 'nope'`, want: proc.ErrInvalidOutput},
		{name: "error on stderr", body: `cat >/dev/null; echo 'Error: File is empty' >&2; printf '[{}]'`, want: ErrReported},
		{name: "source read error wins over valid output", body: `printf '[{"Make":"x"}]'`, in: failingReader{srcErr}, want: srcErr},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e, _ := fakeExiftool(t, c.body, Options{})
			var in = c.in
			if in == nil {
				in = strings.NewReader("data")
			}
			_, err := e.Extract(dl(), in.(interface{ Read([]byte) (int, error) }), KindPhoto, 4, now)
			if !errors.Is(err, c.want) {
				t.Fatalf("err = %v, want %v", err, c.want)
			}
		})
	}
}

func TestExtractWarningOnStderrIsNoFailure(t *testing.T) {
	e, _ := fakeExiftool(t, `cat >/dev/null; echo 'Warning: Bad IFD' >&2; printf '[{"Make":"x"}]'`, Options{})
	if _, err := e.Extract(dl(), strings.NewReader("d"), KindPhoto, 1, now); err != nil {
		t.Fatal(err)
	}
}

func TestExtractRefusals(t *testing.T) {
	e, script := fakeExiftool(t, `printf '[]'`, Options{MaxFileSize: 100})
	cases := []struct {
		name string
		src  *strings.Reader
		kind Kind
		size int64
	}{
		{"no source", nil, KindPhoto, 1},
		{"bad kind", strings.NewReader("x"), "SOUND", 1},
		{"over the configured size", strings.NewReader("x"), KindPhoto, 101},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var err error
			if c.src == nil {
				_, err = e.Extract(dl(), nil, c.kind, c.size, now)
			} else {
				_, err = e.Extract(dl(), c.src, c.kind, c.size, now)
			}
			if !errors.Is(err, ErrBadRequest) {
				t.Fatalf("err = %v", err)
			}
		})
	}
	if _, err := os.Stat(script + ".args"); err == nil {
		t.Fatal("a refused request started the program")
	}
	// The hard limit holds whatever the option says.
	e2, _ := fakeExiftool(t, `printf '[]'`, Options{MaxFileSize: 1 << 40})
	if _, err := e2.Extract(dl(), strings.NewReader("x"), KindPhoto, 21<<30, now); !errors.Is(err, ErrBadRequest) {
		t.Fatalf("20 GiB limit: %v", err)
	}
	// A size of zero means unknown.
	if _, err := e.Extract(dl(), strings.NewReader("x"), KindPhoto, 0, now); err != nil {
		t.Fatal(err)
	}
}

func TestMissingProgramFailsTheRun(t *testing.T) {
	progs, err := proc.NewPrograms(proc.Commands{Exiftool: filepath.Join(t.TempDir(), "absent"), FFmpeg: "f", FFprobe: "p"})
	if err != nil {
		t.Fatal(err)
	}
	e, err := New(progs.Exiftool, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.Extract(dl(), strings.NewReader("x"), KindPhoto, 1, now); !errors.Is(err, proc.ErrStart) {
		t.Fatalf("err = %v", err)
	}
}

func TestNewRefusesOtherPrograms(t *testing.T) {
	progs, err := proc.NewPrograms(proc.Commands{Exiftool: "e", FFmpeg: "f", FFprobe: "p"})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []proc.Program{progs.FFmpeg, progs.FFprobe, {}} {
		if _, err := New(p, Options{}); !errors.Is(err, ErrNotExiftool) {
			t.Fatalf("%q: %v", p.Name(), err)
		}
	}
}

func TestExtractFile(t *testing.T) {
	e, script := fakeExiftool(t, `cat > "$0.in"; printf '[{"Make":"Canon"}]'`, Options{})
	path := filepath.Join(t.TempDir(), "a.jpg")
	src := strings.Repeat("abc", 5000)
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	r, err := ExtractFile(dl(), e, path, int64(len(src)), KindPhoto, now)
	if err != nil || r.Photo.CameraMake != "Canon" {
		t.Fatalf("%+v, %v", r, err)
	}
	if got, _ := os.ReadFile(script + ".in"); string(got) != src {
		t.Fatalf("stdin held %d bytes, want %d", len(got), len(src))
	}
}

func TestExtractFileRefusesBeforeStart(t *testing.T) {
	e, script := fakeExiftool(t, `printf '[]'`, Options{MaxFileSize: 100})
	dir := t.TempDir()
	path := filepath.Join(dir, "a.jpg")
	if err := os.WriteFile(path, []byte("12345"), 0o600); err != nil {
		t.Fatal(err)
	}
	fifo := filepath.Join(dir, "pipe")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		path string
		size int64
		want error
	}{
		{"larger than read", path, 4, ErrSourceChanged},
		{"smaller than read", path, 6, ErrSourceChanged},
		{"a directory", dir, 0, ErrSourceChanged},
		{"a fifo", fifo, 5, ErrSourceChanged},
		{"absent", filepath.Join(dir, "none"), 5, os.ErrNotExist},
	}
	for _, c := range cases {
		if _, err := ExtractFile(dl(), e, c.path, c.size, KindPhoto, now); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", c.name, err, c.want)
		}
	}
	if _, err := ExtractFile(dl(), nil, path, 5, KindPhoto, now); !errors.Is(err, ErrBadRequest) {
		t.Errorf("nil extractor: %v", err)
	}
	if _, err := os.Stat(script + ".args"); err == nil {
		t.Fatal("a refused file started the program")
	}
	// The limits of Extract apply: 101 bytes over MaxFileSize 100.
	big := filepath.Join(dir, "big")
	if err := os.WriteFile(big, make([]byte, 101), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ExtractFile(dl(), e, big, 101, KindPhoto, now); !errors.Is(err, ErrBadRequest) {
		t.Fatalf("limit: %v", err)
	}
	if _, err := ExtractFile(dl(), e, path, 5, "SOUND", now); !errors.Is(err, ErrBadRequest) {
		t.Fatalf("kind: %v", err)
	}
	if _, err := os.Stat(script + ".args"); err == nil {
		t.Fatal("a refused request started the program")
	}
}
