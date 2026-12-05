package lumen

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func TestApplyArgsSayTheWholeSetup(t *testing.T) {
	setup := testSetup("/models", "siglip", "ocr")
	setup.Runtime = "metal"
	want := []string{
		"--home", "/home", "--lang", "en", "apply", "--yes", "--no-start",
		"--runtime", "metal",
		"--region", "cn",
		"--cache-dir", "/models",
		"--siglip-model", "siglip2-base-patch16-224",
		"--bioclip-dataset", "TreeOfLife200MCore",
		"--discovery", "off",
		"--inference-addr", DefaultEndpoint,
		"--control-addr", DefaultControlEndpoint,
		"--enable", "siglip,ocr",
		"--disable", "face,bioclip",
	}
	if got := applyArgs("/home", "china", setup); !reflect.DeepEqual(got, want) {
		t.Fatalf("applyArgs() =\n%q\nwant\n%q", got, want)
	}
	if control, err := localControlEndpoint(DefaultEndpoint); err != nil || control != DefaultControlEndpoint {
		t.Fatalf("the factory looks for control at %q (%v), but Lumi is told %q", control, err, DefaultControlEndpoint)
	}
	all := applyArgs("/home", "global", testSetup("/models", Capabilities...))
	if strings.Contains(strings.Join(all, " "), "--disable") || !strings.Contains(strings.Join(all, " "), "--region other") {
		t.Fatalf("every capability on: %q", all)
	}
}

func TestCanonicalSetupOrdersCapabilitiesAndResolvesTheCache(t *testing.T) {
	cacheDir := t.TempDir()
	setup, err := CanonicalSetup(testSetup(cacheDir, "bioclip", "face"))
	if err != nil {
		t.Fatal(err)
	}
	want, err := CanonicalCacheDirectory(cacheDir)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(setup.Capabilities, ",") != "face,bioclip" || setup.CacheDir != want {
		t.Fatalf("canonical setup = %+v", setup)
	}
	missing := testSetup(filepath.Join(cacheDir, "missing"), "face")
	if _, err := CanonicalSetup(missing); err == nil {
		t.Fatal("a missing cache directory was accepted")
	}
}

func TestDefaultSetupIsLumisDefault(t *testing.T) {
	setup := DefaultSetup([]string{"metal", "cpu"}, "/models")
	if strings.Join(setup.Capabilities, ",") != "siglip,face,ocr" || setup.Runtime != "metal" ||
		setup.SigLIPModel != SigLIPModels[0] || setup.BioCLIPDataset != BioCLIPDatasets[0] {
		t.Fatalf("default setup = %+v", setup)
	}
}

func TestRuntimesFollowLumisPlatformTable(t *testing.T) {
	for _, item := range []struct {
		goos, goarch string
		nvidia       bool
		want         string
	}{
		{"darwin", "arm64", false, "metal,cpu"},
		{"windows", "amd64", false, "cpu,cuda,vulkan"},
		{"windows", "amd64", true, "cuda,cpu,vulkan"},
		{"windows", "arm64", false, "cpu,vulkan"},
		{"darwin", "amd64", false, ""},
	} {
		if got := strings.Join(Runtimes(item.goos, item.goarch, item.nvidia), ","); got != item.want {
			t.Errorf("%s/%s nvidia=%v: %q, want %q", item.goos, item.goarch, item.nvidia, got, item.want)
		}
	}
}

// TestApplySetupRunsTheInstalledLumi runs a stand-in lumi that records its
// arguments, and one that fails like `lumi apply` on an invalid setup.
func TestApplySetupRunsTheInstalledLumi(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in lumi is a shell script")
	}
	dir := t.TempDir()
	record := filepath.Join(dir, "args")
	lumi := filepath.Join(dir, "lumi")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > " + record + "\n"
	if err := os.WriteFile(lumi, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(dir, "home")
	setup := testSetup("/models", "face")
	if err := ApplySetup(context.Background(), lumi, home, "other", setup); err != nil {
		t.Fatal(err)
	}
	args, err := os.ReadFile(record)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Fields(string(args)); !reflect.DeepEqual(got, applyArgs(home, "other", setup)) {
		t.Fatalf("lumi ran with %q", got)
	}
	if info, err := os.Stat(home); err != nil || !info.IsDir() {
		t.Fatalf("the Lumi home was not created: %v", err)
	}

	failing := filepath.Join(dir, "failing-lumi")
	if err := os.WriteFile(failing, []byte("#!/bin/sh\necho 'error: runtime cuda needs an NVIDIA driver' >&2\nexit 2\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	err = ApplySetup(context.Background(), failing, home, "other", setup)
	if err == nil || !strings.Contains(err.Error(), "needs an NVIDIA driver") {
		t.Fatalf("a failing apply = %v", err)
	}
	if err := ApplySetup(context.Background(), lumi, "relative", "other", setup); err == nil {
		t.Fatal("a relative Lumi home was accepted")
	}
}

func TestValidateInstalledSetupLeavesNoCandidateBehind(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in lumi is a shell script")
	}
	root := installFakeRelease(t)
	current, err := LoadCurrent(root)
	if err != nil {
		t.Fatal(err)
	}
	lumi, _, err := current.Binaries(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lumi, []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := ValidateInstalledSetup(context.Background(), root, "other", testSetup(t.TempDir(), "ocr")); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".candidate-") {
			t.Fatalf("candidate home %s was left behind", entry.Name())
		}
	}
}
