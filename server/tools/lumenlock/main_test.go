package main

import (
	"os"
	"strings"
	"testing"
)

// testdata/control.proto is Lumi v0.1.2's proto/lumi/control/v2/control.proto.
func readControlProto(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile("testdata/control.proto")
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestLumiControlProtoMatchesTheSDK(t *testing.T) {
	if err := matchControlProto([]byte(readControlProto(t))); err != nil {
		t.Fatal(err)
	}
}

func TestControlProtoDriftIsReported(t *testing.T) {
	source := readControlProto(t)
	for name, mutated := range map[string]string{
		"renumbered field": strings.Replace(source, "uint32 pid = 8;", "uint32 pid = 9;", 1),
		"added field":      strings.Replace(source, "uint32 pid = 8;", "uint32 pid = 8;\n  string host = 9;", 1),
		"streaming change": strings.Replace(source, "returns (stream StatusSnapshot)", "returns (StatusSnapshot)", 1),
		"new enum value":   strings.Replace(source, "PHASE_STOPPING = 4;", "PHASE_STOPPING = 4;\n  PHASE_PAUSED = 5;", 1),
	} {
		if mutated == source {
			t.Fatalf("%s: the mutation did not apply", name)
		}
		if err := matchControlProto([]byte(mutated)); err == nil {
			t.Errorf("%s was not reported", name)
		}
	}
	if err := matchControlProto([]byte(source + "\nmessage Extra {\n  map<string, string> labels = 1;\n}\n")); err == nil || !strings.Contains(err.Error(), "supported proto subset") {
		t.Errorf("an unsupported construct was not refused: %v", err)
	}
}

func TestParseChecksums(t *testing.T) {
	digest := strings.Repeat("a", 64)
	checks, err := parseChecksums([]byte(digest + "  lumi-aarch64-apple-darwin.tar.gz\n" + digest + " *lumi-x86_64-pc-windows-msvc.zip\n"))
	if err != nil {
		t.Fatal(err)
	}
	if checks["lumi-aarch64-apple-darwin.tar.gz"] != digest || checks["lumi-x86_64-pc-windows-msvc.zip"] != digest {
		t.Fatalf("checks = %v", checks)
	}
	if _, err := parseChecksums([]byte(digest + "  a\n" + digest + "  a\n")); err == nil {
		t.Fatal("a repeated file was accepted")
	}
	if _, err := parseChecksums([]byte("nothex  a\n")); err == nil {
		t.Fatal("a malformed line was accepted")
	}
}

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

func TestParseLockIsStrict(t *testing.T) {
	valid := `{
  "schemaVersion": 3,
  "repository": "https://github.com/EdwinZhanCN/lumi.git",
  "release": "v0.1.2",
  "revision": "` + strings.Repeat("c", 40) + `",
  "checksumsSha256": "` + strings.Repeat("d", 64) + `",
  "image": "` + imageRepository + `:0.1.2@sha256:` + strings.Repeat("e", 64) + `",
  "catalogSha256": "` + strings.Repeat("f", 64) + `",
  "controlProtoSha256": "` + strings.Repeat("0", 64) + `"
}`
	if _, err := parseLock([]byte(valid)); err != nil {
		t.Fatal(err)
	}
	for name, raw := range map[string]string{
		"unknown field": strings.Replace(valid, `"release"`, `"manifestSha256": "x", "release"`, 1),
		"old schema":    strings.Replace(valid, `"schemaVersion": 3`, `"schemaVersion": 2`, 1),
		"foreign image": strings.Replace(valid, imageRepository, "docker.io/someone/lumi", 1),
		"floating tag":  strings.Replace(valid, `:0.1.2@sha256:`+strings.Repeat("e", 64), `:latest`, 1),
	} {
		if _, err := parseLock([]byte(raw)); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}
