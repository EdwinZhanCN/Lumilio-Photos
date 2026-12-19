package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPinComposeImage(t *testing.T) {
	image := imageRepository + ":0.2.0@sha256:" + strings.Repeat("b", 64)
	compose := "services:\n    lumi:\n        image: " + imageRepository + ":0.1.2@sha256:" + strings.Repeat("a", 64) + "\n        restart: unless-stopped\n"
	pinned, err := pinComposeImage([]byte(compose), image)
	if err != nil {
		t.Fatal(err)
	}
	if want := "        image: " + image + "\n        restart"; !strings.Contains(string(pinned), want) {
		t.Fatalf("pinned compose:\n%s", pinned)
	}
	if _, err := pinComposeImage([]byte(compose+compose), image); err == nil {
		t.Fatal("two image lines were accepted")
	}
}

const validLock = `{
  "schemaVersion": 4,
  "repository": "https://github.com/EdwinZhanCN/lumi.git",
  "release": "v0.1.2",
  "revision": "cccccccccccccccccccccccccccccccccccccccc",
  "image": "ghcr.io/edwinzhancn/lumi:0.1.2@sha256:eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"
}
`

func TestParseLockIsStrict(t *testing.T) {
	if _, err := parseLock([]byte(validLock)); err != nil {
		t.Fatal(err)
	}
	for name, raw := range map[string]string{
		"unknown field": strings.Replace(validLock, `"release"`, `"catalogSha256": "x", "release"`, 1),
		"other schema":  strings.Replace(validLock, `"schemaVersion": 4`, `"schemaVersion": 3`, 1),
		"short sha":     strings.Replace(validLock, strings.Repeat("c", 40), "cccc", 1),
		"foreign image": strings.Replace(validLock, imageRepository, "docker.io/someone/lumi", 1),
		"floating tag":  strings.Replace(validLock, `:0.1.2@sha256:`+strings.Repeat("e", 64), `:latest`, 1),
	} {
		if _, err := parseLock([]byte(raw)); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestCheckLocalRequiresTheLockedImageInEveryComposeFile(t *testing.T) {
	root := t.TempDir()
	current, err := parseLock([]byte(validLock))
	if err != nil {
		t.Fatal(err)
	}
	write := func(image string) {
		for _, name := range composeFiles {
			path := filepath.Join(root, filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte("services:\n  lumi:\n    image: "+image+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	write(current.Image)
	if err := checkLocal(root, current); err != nil {
		t.Fatal(err)
	}
	write(imageRepository + ":0.1.2@sha256:" + strings.Repeat("f", 64))
	if err := checkLocal(root, current); err == nil {
		t.Fatal("a compose file with another digest was accepted")
	}
}

func TestParseReleaseArg(t *testing.T) {
	if got, err := parseReleaseArg([]string{"--release", "v0.2.0"}); err != nil || got != "v0.2.0" {
		t.Fatalf("got %q, %v", got, err)
	}
	for _, args := range [][]string{{"--release"}, {"--release", "0.2.0"}, {"--tag", "v0.2.0"}} {
		if _, err := parseReleaseArg(args); err == nil {
			t.Errorf("%v was accepted", args)
		}
	}
}
