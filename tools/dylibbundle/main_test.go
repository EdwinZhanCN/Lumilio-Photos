package main

import (
	"bytes"
	"debug/macho"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// tree makes files named by paths below a directory of its own.
func tree(t *testing.T, paths ...string) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range paths {
		path := filepath.Join(root, p)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(p), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func reader(images map[string]image) func(string) (image, error) {
	return func(path string) (image, error) {
		img, ok := images[path]
		if !ok {
			return image{}, fmt.Errorf("%s was not expected", path)
		}
		return img, nil
	}
}

func TestPlanCollectsTheClosure(t *testing.T) {
	root := tree(t, "app/server", "cellar/vips/libvips.42.dylib", "cellar/glib/libglib.0.dylib", "cellar/webp/libwebp.7.dylib", "cellar/webp/libsharpyuv.0.dylib", "modules/vips-heif.dylib", "app/ffmpeg", "cellar/av/libav.62.dylib")
	if err := os.MkdirAll(filepath.Join(root, "opt"), 0o755); err != nil {
		t.Fatal(err)
	}
	// Homebrew's stable path is a symlink to a version's directory, which also
	// names the library without its version: still one library.
	if err := os.Symlink("libvips.42.dylib", filepath.Join(root, "cellar/vips/libvips.dylib")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "cellar/vips"), filepath.Join(root, "opt/vips")); err != nil {
		t.Fatal(err)
	}
	at := func(p string) string { return filepath.Join(root, p) }
	read := reader(map[string]image{
		at("app/server"):                      {loads: []string{"/usr/lib/libSystem.B.dylib", at("opt/vips/libvips.42.dylib")}},
		at("cellar/vips/libvips.42.dylib"):    {loads: []string{at("cellar/glib/libglib.0.dylib"), at("cellar/webp/libwebp.7.dylib")}},
		at("cellar/glib/libglib.0.dylib"):     {loads: []string{"/System/Library/Frameworks/Foundation.framework/Foundation"}},
		at("cellar/webp/libwebp.7.dylib"):     {loads: []string{"@rpath/libsharpyuv.0.dylib"}, rpaths: []string{"@loader_path"}},
		at("cellar/webp/libsharpyuv.0.dylib"): {},
		at("modules/vips-heif.dylib"):         {loads: []string{at("opt/vips/libvips.dylib")}},
		// Another executable shares the copies, and has rpaths of its own.
		at("app/ffmpeg"):               {loads: []string{"@rpath/libav.62.dylib", at("cellar/webp/libwebp.7.dylib")}, rpaths: []string{"@executable_path/../cellar/av"}},
		at("cellar/av/libav.62.dylib"): {},
	})
	files, err := plan(read, []file{
		{source: at("app/server"), target: at("app/server")},
		{source: at("app/ffmpeg"), target: at("app/ffmpeg")},
		{source: at("modules/vips-heif.dylib"), target: at("out/lib/vips-modules-8.17/vips-heif.dylib"), executable: at("app/server")},
	}, at("out/lib"))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string][][2]string{}
	for _, f := range files {
		relative, _ := filepath.Rel(root, f.target)
		got[relative] = f.changes
	}
	want := map[string][][2]string{
		"app/server": {{at("opt/vips/libvips.42.dylib"), "@loader_path/../out/lib/libvips.42.dylib"}},
		"app/ffmpeg": {
			{"@rpath/libav.62.dylib", "@loader_path/../out/lib/libav.62.dylib"},
			{at("cellar/webp/libwebp.7.dylib"), "@loader_path/../out/lib/libwebp.7.dylib"},
		},
		"out/lib/libav.62.dylib":                    nil,
		"out/lib/vips-modules-8.17/vips-heif.dylib": {{at("opt/vips/libvips.dylib"), "@loader_path/../libvips.42.dylib"}},
		"out/lib/libvips.42.dylib": {
			{at("cellar/glib/libglib.0.dylib"), "@loader_path/libglib.0.dylib"},
			{at("cellar/webp/libwebp.7.dylib"), "@loader_path/libwebp.7.dylib"},
		},
		"out/lib/libglib.0.dylib":     nil,
		"out/lib/libwebp.7.dylib":     {{"@rpath/libsharpyuv.0.dylib", "@loader_path/libsharpyuv.0.dylib"}},
		"out/lib/libsharpyuv.0.dylib": nil,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %v\nwant %v", got, want)
	}
}

func TestPlanRefuses(t *testing.T) {
	root := tree(t, "server", "a/libx.dylib", "b/libx.dylib")
	server := filepath.Join(root, "server")
	for _, c := range []struct {
		name  string
		loads []string
		want  string
	}{
		{"a library that is not there", []string{filepath.Join(root, "liby.dylib")}, "liby.dylib"},
		{"two libraries of one name", []string{filepath.Join(root, "a/libx.dylib"), filepath.Join(root, "b/libx.dylib")}, "two libraries are called libx.dylib"},
	} {
		_, err := plan(reader(map[string]image{server: {loads: c.loads}}), []file{{source: server, target: server}}, filepath.Join(root, "lib"))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}

func TestRewriteNamesOnlyLibraries(t *testing.T) {
	changes := [][2]string{{"/opt/a.dylib", "@loader_path/a.dylib"}}
	if got := (file{target: "/b/server", changes: changes}).rewrite(); !reflect.DeepEqual(got, []string{"-change", "/opt/a.dylib", "@loader_path/a.dylib"}) {
		t.Errorf("executable: %v", got)
	}
	if got := (file{target: "/b/lib/c.dylib", library: true}).rewrite(); !reflect.DeepEqual(got, []string{"-id", "@rpath/c.dylib"}) {
		t.Errorf("library: %v", got)
	}
}

func TestVerify(t *testing.T) {
	files := []file{{target: "/b/MacOS/server"}, {target: "/b/lib/a.dylib"}}
	inside := image{loads: []string{"/usr/lib/libSystem.B.dylib", "@loader_path/../lib/a.dylib"}}
	if err := verify(reader(map[string]image{"/b/MacOS/server": inside, "/b/lib/a.dylib": {}}), files); err != nil {
		t.Error(err)
	}
	for _, outside := range []string{"/opt/homebrew/opt/a/a.dylib", "@rpath/a.dylib", "@loader_path/b.dylib"} {
		if err := verify(reader(map[string]image{"/b/MacOS/server": inside, "/b/lib/a.dylib": {loads: []string{outside}}}), files); err == nil {
			t.Errorf("%s passed", outside)
		}
	}
}

// machO is a 64-bit file with nothing but load commands that carry a text.
func machO(commands map[uint32]string, order ...uint32) []byte {
	var body bytes.Buffer
	for _, command := range order {
		text := append([]byte(commands[command]), 0)
		header := 24 // LC_LOAD_DYLIB: offset, timestamp and two versions
		if command == loadRpath {
			header = 12
		}
		size := (header + len(text) + 7) &^ 7
		raw := make([]byte, size)
		binary.LittleEndian.PutUint32(raw, command)
		binary.LittleEndian.PutUint32(raw[4:], uint32(size))
		binary.LittleEndian.PutUint32(raw[8:], uint32(header))
		copy(raw[header:], text)
		body.Write(raw)
	}
	var out bytes.Buffer
	for _, word := range []uint32{macho.Magic64, uint32(macho.CpuArm64), 0, uint32(macho.TypeDylib), uint32(len(order)), uint32(body.Len()), 0, 0} {
		_ = binary.Write(&out, binary.LittleEndian, word)
	}
	return append(out.Bytes(), body.Bytes()...)
}

func TestReadMachO(t *testing.T) {
	const idDylib = 0xd
	path := filepath.Join(t.TempDir(), "lib.dylib")
	data := machO(map[uint32]string{idDylib: "/own/name", loadDylib: "/a", loadWeakDylib: "/weak", reexportDylib: "@rpath/re", loadRpath: "@loader_path/../lib"},
		idDylib, loadDylib, loadWeakDylib, reexportDylib, loadRpath)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := readMachO(path)
	if err != nil {
		t.Fatal(err)
	}
	want := image{loads: []string{"/a", "/weak", "@rpath/re"}, rpaths: []string{"@loader_path/../lib"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}
