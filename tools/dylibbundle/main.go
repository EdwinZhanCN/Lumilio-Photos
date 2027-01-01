// Command dylibbundle makes macOS executables carry the Homebrew libraries
// they load: it copies the closure of their dylibs and of the libvips modules
// into one directory, points every reference at the copies, signs them ad hoc
// and proves that nothing refers to a library outside the bundle.
//
//	go run ./dylibbundle [-modules <dir>] <library-directory> <executable>...
//
// The modules land in <library-directory>/<name of dir>, where libvips finds
// them when VIPSHOME is the parent of a library directory called lib. The
// executables are changed in place and signed, too.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// vipsModules are the libvips modules the server uses, where Homebrew builds
// them as modules. ImageMagick's is not one: it opens its own modules where
// Homebrew installs them.
var vipsModules = []string{"vips-heif.dylib", "vips-jxl.dylib"}

func main() {
	modules := flag.String("modules", "", "libvips module directory (vips-modules-X.Y)")
	flag.Parse()
	if flag.NArg() < 2 {
		fmt.Fprintln(os.Stderr, "usage: dylibbundle [-modules <dir>] <library-directory> <executable>...")
		os.Exit(2)
	}
	if err := bundle(flag.Arg(0), flag.Args()[1:], *modules); err != nil {
		fmt.Fprintln(os.Stderr, "dylibbundle:", err)
		os.Exit(1)
	}
}

func bundle(libraries string, executables []string, modules string) error {
	libraries, err := filepath.Abs(libraries)
	if err != nil {
		return err
	}
	if _, err := os.Stat(libraries); !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%s is already there; bundle a freshly packaged app", libraries)
	}
	var roots []file
	for _, executable := range executables {
		path, err := filepath.Abs(executable)
		if err != nil {
			return err
		}
		roots = append(roots, file{source: path, target: path})
	}
	if modules != "" {
		for _, name := range vipsModules {
			source := filepath.Join(modules, name)
			if _, err := os.Stat(source); errors.Is(err, os.ErrNotExist) {
				continue // built into libvips itself
			}
			roots = append(roots, file{source: source, target: filepath.Join(libraries, filepath.Base(modules), name), executable: roots[0].source})
		}
	}
	files, err := plan(readMachO, roots, libraries)
	if err != nil {
		return err
	}
	for _, f := range files {
		if f.source != f.target {
			if err := copyFile(f.source, f.target); err != nil {
				return err
			}
		}
		if args := f.rewrite(); len(args) != 0 {
			if err := run("install_name_tool", append(args, f.target)...); err != nil {
				return err
			}
		}
		// A changed Mach-O has no valid signature, and Apple silicon runs none
		// without one.
		if err := run("codesign", "--force", "--sign", "-", f.target); err != nil {
			return err
		}
	}
	if err := verify(readMachO, files); err != nil {
		return err
	}
	fmt.Printf("bundled %d libraries into %s\n", len(files)-len(executables), libraries)
	return nil
}

func copyFile(source, target string) error {
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func run(name string, args ...string) error {
	if out, err := exec.Command(name, args...).CombinedOutput(); err != nil {
		return fmt.Errorf("%s %s: %w\n%s", name, strings.Join(args, " "), err, out)
	}
	return nil
}

// image is what a Mach-O file says about the libraries it loads.
type image struct {
	loads  []string // install names, in load order
	rpaths []string
}

// file is one Mach-O file of the bundle.
type file struct {
	source string
	target string
	// executable is the first one that loads this file; empty for itself.
	executable string
	// changes maps the install names the file loads to those of the copies.
	changes [][2]string
	library bool
}

// rewrite is the install_name_tool arguments that point f at the copies.
func (f file) rewrite() []string {
	var args []string
	if f.library {
		args = append(args, "-id", "@rpath/"+filepath.Base(f.target))
	}
	for _, c := range f.changes {
		args = append(args, "-change", c[0], c[1])
	}
	return args
}

func system(name string) bool {
	return strings.HasPrefix(name, "/usr/lib/") || strings.HasPrefix(name, "/System/")
}

// plan is the closure of the libraries roots load, each copied to a file of
// its own name in libraries, with the changes that make every file load the
// copies.
func plan(read func(string) (image, error), roots []file, libraries string) ([]file, error) {
	files := slices.Clone(roots)
	copies := map[string]string{} // library name to the file it is a copy of
	names := map[string]string{}  // that file to the library name: one copy each
	for i := 0; i < len(files); i++ {
		img, err := read(files[i].source)
		if err != nil {
			return nil, err
		}
		executable, rpaths := files[i].source, slices.Clone(img.rpaths)
		if files[i].executable != "" {
			executable = files[i].executable
			main, err := read(executable)
			if err != nil {
				return nil, err
			}
			rpaths = append(rpaths, main.rpaths...)
		}
		for _, name := range img.loads {
			if system(name) {
				continue
			}
			source, err := resolve(name, files[i].source, executable, rpaths)
			if err != nil {
				return nil, err
			}
			base, seen := names[source]
			if !seen {
				base = filepath.Base(name)
				if other, taken := copies[base]; taken {
					return nil, fmt.Errorf("two libraries are called %s: %s and %s", base, other, source)
				}
				copies[base], names[source] = source, base
				files = append(files, file{source: source, target: filepath.Join(libraries, base), executable: executable, library: true})
			}
			relative, err := filepath.Rel(filepath.Dir(files[i].target), filepath.Join(libraries, base))
			if err != nil {
				return nil, err
			}
			files[i].changes = append(files[i].changes, [2]string{name, "@loader_path/" + relative})
		}
	}
	return files, nil
}

// resolve finds the file the install name of a library loads from, as dyld
// does, without its symlinks.
func resolve(name, loader, executable string, rpaths []string) (string, error) {
	expand := func(path string) string {
		if rest, ok := strings.CutPrefix(path, "@loader_path"); ok {
			return filepath.Join(filepath.Dir(loader), rest)
		}
		if rest, ok := strings.CutPrefix(path, "@executable_path"); ok {
			return filepath.Join(filepath.Dir(executable), rest)
		}
		return path
	}
	candidates := []string{expand(name)}
	if rest, ok := strings.CutPrefix(name, "@rpath/"); ok {
		candidates = nil
		for _, rpath := range rpaths {
			candidates = append(candidates, filepath.Join(expand(rpath), rest))
		}
		// Homebrew's own libraries of one formula lie side by side.
		candidates = append(candidates, filepath.Join(filepath.Dir(loader), rest))
	}
	for _, candidate := range candidates {
		if path, err := filepath.EvalSymlinks(candidate); err == nil {
			return path, nil
		}
	}
	return "", fmt.Errorf("%s loads %s, which is in none of %s", loader, name, strings.Join(candidates, ", "))
}

// verify reads the finished files again: each may load only the system's
// libraries and files of the bundle.
func verify(read func(string) (image, error), files []file) error {
	bundled := map[string]bool{}
	for _, f := range files {
		bundled[f.target] = true
	}
	for _, f := range files {
		img, err := read(f.target)
		if err != nil {
			return err
		}
		for _, name := range img.loads {
			rest, ok := strings.CutPrefix(name, "@loader_path/")
			if system(name) || ok && bundled[filepath.Join(filepath.Dir(f.target), rest)] {
				continue
			}
			return fmt.Errorf("%s still loads %s, which is not in the bundle", f.target, name)
		}
	}
	return nil
}
