package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func write(t *testing.T, paths ...string) {
	t.Helper()
	for _, path := range paths {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(filepath.Base(path)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func reader(images map[string][]string) func(string) ([]string, error) {
	return func(path string) ([]string, error) {
		names, ok := images[filepath.Base(path)]
		if !ok {
			return nil, fmt.Errorf("%s was not expected", path)
		}
		return names, nil
	}
}

func TestClosureTakesTheEnvironmentsLibrariesOnce(t *testing.T) {
	root := t.TempDir()
	libraries, system := filepath.Join(root, "ucrt64", "bin"), filepath.Join(root, "System32")
	write(t, filepath.Join(libraries, "libvips-42.dll"), filepath.Join(libraries, "libglib.dll"), filepath.Join(libraries, "libheif.dll"), filepath.Join(system, "KERNEL32.dll"))
	files, err := closure(reader(map[string][]string{
		"server.exe":     {"KERNEL32.dll", "libvips-42.dll", "api-ms-win-crt-heap-l1-1-0.dll"},
		"vips-heif.dll":  {"libheif.dll", "libvips-42.dll"},
		"libvips-42.dll": {"libglib.dll"},
		"libheif.dll":    {"LIBGLIB.DLL"},
		"libglib.dll":    {"KERNEL32.dll"},
	}), []file{
		{source: "server.exe", target: "app/server.exe"},
		{source: "vips-heif.dll", target: "app/lib/vips-modules-8.17/vips-heif.dll"},
	}, libraries, system, "app")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range files {
		got = append(got, filepath.ToSlash(f.target))
	}
	slices.Sort(got)
	want := []string{"app/lib/vips-modules-8.17/vips-heif.dll", "app/libglib.dll", "app/libheif.dll", "app/libvips-42.dll", "app/server.exe"}
	if !slices.Equal(got, want) {
		t.Errorf("bundled %q, want %q", got, want)
	}
}

func TestALibraryAUserMayNotHaveIsRefused(t *testing.T) {
	system := t.TempDir()
	write(t, filepath.Join(system, "VCRUNTIME140.dll"))
	for _, name := range []string{"libgone.dll", "VCRUNTIME140.dll"} {
		_, err := closure(reader(map[string][]string{"server.exe": {name}}), []file{{source: "server.exe"}}, t.TempDir(), system, "app")
		if err == nil || !strings.Contains(err.Error(), "server.exe loads "+name) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func TestImportsAreReadFromAProgram(t *testing.T) {
	dir := t.TempDir()
	source, program := filepath.Join(dir, "main.go"), filepath.Join(dir, "program.exe")
	if err := os.WriteFile(source, []byte("package main\n\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	build := exec.Command("go", "build", "-o", program, source)
	build.Env = append(os.Environ(), "GOOS=windows", "GOARCH=amd64", "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	names, err := imports(program)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(names, []string{"kernel32.dll"}) {
		t.Errorf("a program of Go's own loads %q", names)
	}
}
