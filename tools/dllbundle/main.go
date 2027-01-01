// Command dllbundle puts Windows programs built in an MSYS2 environment into
// one directory with every DLL of that environment they load, and proves that
// what remains is Windows' own.
//
//	go run ./dllbundle -prefix <dir> <directory> <program>...
//
// prefix is the environment's directory (/ucrt64, as Windows names it), and
// <directory> becomes a small one like it: programs and DLLs in bin, modules
// where they were in lib. MSYS2's libraries look for their modules from where
// their own DLL is, and Windows looks for a DLL beside the program first, so the
// files need no changes.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// modules are the libvips modules the server uses. ImageMagick's is not one: it
// opens its own modules, and the server needs none of them.
var modules = []string{
	"lib/vips-modules-*/vips-heif.dll",
	"lib/vips-modules-*/vips-jxl.dll",
}

func main() {
	prefix := flag.String("prefix", "", "directory of the MSYS2 environment")
	flag.Parse()
	if *prefix == "" || flag.NArg() < 2 {
		fmt.Fprintln(os.Stderr, "usage: dllbundle -prefix <dir> <directory> <program>...")
		os.Exit(2)
	}
	system := filepath.Join(os.Getenv("SystemRoot"), "System32")
	if err := bundle(*prefix, system, flag.Arg(0), flag.Args()[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "dllbundle:", err)
		os.Exit(1)
	}
}

func bundle(prefix, system, directory string, programs []string) error {
	if _, err := os.Stat(directory); !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%s is already there; bundle into a freshly packaged app", directory)
	}
	var files []file
	for _, program := range programs {
		files = append(files, file{source: program, target: filepath.Join(directory, "bin", filepath.Base(program))})
	}
	for _, pattern := range modules {
		found, err := filepath.Glob(filepath.Join(prefix, filepath.FromSlash(pattern)))
		if err != nil {
			return err
		}
		if len(found) == 0 {
			return fmt.Errorf("%s has no %s", prefix, pattern)
		}
		for _, source := range found {
			relative, err := filepath.Rel(prefix, source)
			if err != nil {
				return err
			}
			files = append(files, file{source: source, target: filepath.Join(directory, relative)})
		}
	}
	files, err := closure(imports, files, filepath.Join(prefix, "bin"), system, filepath.Join(directory, "bin"))
	if err != nil {
		return err
	}
	for _, f := range files {
		if err := copyFile(f.source, f.target); err != nil {
			return err
		}
	}
	fmt.Printf("bundled %d files into %s\n", len(files), directory)
	return nil
}

// file is a file of the bundle and what it is a copy of.
type file struct{ source, target string }

// closure is files and every DLL of libraries they load, directly or not, each
// to be copied to directory. Any other DLL must be Windows' own.
func closure(read func(string) ([]string, error), files []file, libraries, system, directory string) ([]file, error) {
	files = slices.Clone(files)
	seen := map[string]bool{}
	for i := 0; i < len(files); i++ {
		names, err := read(files[i].source)
		if err != nil {
			return nil, err
		}
		for _, name := range names {
			// Windows compares names without regard to case.
			key := strings.ToLower(name)
			if seen[key] {
				continue
			}
			seen[key] = true
			switch source := filepath.Join(libraries, name); {
			case exists(source):
				files = append(files, file{source: source, target: filepath.Join(directory, name)})
			case apiSet(key) || !redistributed(key) && exists(filepath.Join(system, name)):
			default:
				return nil, fmt.Errorf("%s loads %s, which is neither in %s nor part of Windows", files[i].source, name, libraries)
			}
		}
	}
	return files, nil
}

// apiSet tells the names Windows itself maps to a DLL.
func apiSet(name string) bool {
	return strings.HasPrefix(name, "api-ms-win-") || strings.HasPrefix(name, "ext-ms-win-")
}

// redistributed tells the DLLs of Visual C++. A computer that builds has them
// among Windows' own; a user's may not.
func redistributed(name string) bool {
	return slices.ContainsFunc([]string{"vcruntime", "msvcp", "concrt", "vcomp"}, func(prefix string) bool {
		return strings.HasPrefix(name, prefix)
	})
}

func exists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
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
