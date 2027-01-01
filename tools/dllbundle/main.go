// Command dllbundle puts Windows programs built in an MSYS2 environment into
// one directory with every DLL of that environment they load, and proves that
// what remains is Windows' own.
//
//	go run ./dllbundle -prefix <dir> <directory> <program>...
//
// prefix is the environment's directory (/ucrt64, as Windows names it). Its
// libvips modules land in <directory>/lib/<their directory>, where libvips
// finds them when VIPSHOME is <directory>. Windows looks for a DLL beside the
// program first, so the files need no changes.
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

// vipsModules are the libvips modules the server uses, where MSYS2 builds them
// as modules.
var vipsModules = []string{"vips-heif.dll", "vips-jxl.dll", "vips-magick.dll"}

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
		files = append(files, file{source: program, target: filepath.Join(directory, filepath.Base(program))})
	}
	modules, err := filepath.Glob(filepath.Join(prefix, "lib", "vips-modules-*"))
	if err != nil {
		return err
	}
	for _, dir := range modules {
		for _, name := range vipsModules {
			source := filepath.Join(dir, name)
			if !exists(source) {
				continue // built into libvips itself
			}
			files = append(files, file{source: source, target: filepath.Join(directory, "lib", filepath.Base(dir), name)})
		}
	}
	files, err = closure(imports, files, filepath.Join(prefix, "bin"), system, directory)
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
			case apiSet(key) || exists(filepath.Join(system, name)):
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
