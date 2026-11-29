package lumen

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// machO is the start of a 64-bit Mach-O executable: enough for the header
// probe.
var machO = []byte{0xcf, 0xfa, 0xed, 0xfe, 0, 0, 0, 0}

// testArtifact is a release artifact for platform whose archive holds files
// under the archive's root directory.
func testArtifact(t *testing.T, platform, fileName string, files map[string][]byte) (ReleaseArtifact, []byte) {
	t.Helper()
	root := strings.TrimSuffix(strings.TrimSuffix(fileName, ".tar.gz"), ".zip")
	var buffer bytes.Buffer
	if strings.HasSuffix(fileName, ".zip") {
		archive := zip.NewWriter(&buffer)
		for name, data := range files {
			item, err := archive.Create(root + "/" + name)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := item.Write(data); err != nil {
				t.Fatal(err)
			}
		}
		if err := archive.Close(); err != nil {
			t.Fatal(err)
		}
	} else {
		compressed := gzip.NewWriter(&buffer)
		archive := tar.NewWriter(compressed)
		if err := archive.WriteHeader(&tar.Header{Name: root + "/", Typeflag: tar.TypeDir, Mode: 0o755}); err != nil {
			t.Fatal(err)
		}
		for name, data := range files {
			if err := archive.WriteHeader(&tar.Header{Name: root + "/" + name, Typeflag: tar.TypeReg, Mode: 0o755, Size: int64(len(data))}); err != nil {
				t.Fatal(err)
			}
			if _, err := archive.Write(data); err != nil {
				t.Fatal(err)
			}
		}
		if err := archive.Close(); err != nil {
			t.Fatal(err)
		}
		if err := compressed.Close(); err != nil {
			t.Fatal(err)
		}
	}
	digest := sha256.Sum256(buffer.Bytes())
	return ReleaseArtifact{
		Version: OfficialReleaseVersion, Platform: platform, FileName: fileName,
		URL:    officialReleasePrefix + OfficialReleaseVersion + "/" + fileName,
		SHA256: hex.EncodeToString(digest[:]),
	}, buffer.Bytes()
}

func testInstaller(root string, artifact ReleaseArtifact, archive []byte) *ReleaseInstaller {
	return &ReleaseInstaller{
		Root: root, Platform: artifact.Platform, Artifacts: map[string]ReleaseArtifact{artifact.Platform: artifact},
		Download: func(_ context.Context, _ ReleaseArtifact, target string) error {
			return os.WriteFile(target, archive, 0o600)
		},
	}
}

// installFakeRelease installs a darwin/arm64 release with header-only
// binaries and returns the installation root.
func installFakeRelease(t *testing.T) string {
	t.Helper()
	artifact, archive := testArtifact(t, "darwin/arm64", "lumi-aarch64-apple-darwin.tar.gz",
		map[string][]byte{"lumi": machO, "lumid": machO, "LICENSE": []byte("MIT")})
	root := filepath.Join(t.TempDir(), "lumi")
	if _, err := testInstaller(root, artifact, archive).Install(context.Background()); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestReleaseInstallerInstallsBothBinaries(t *testing.T) {
	for _, item := range []struct{ platform, fileName, suffix string }{
		{"darwin/arm64", "lumi-aarch64-apple-darwin.tar.gz", ""},
		{"windows/amd64", "lumi-x86_64-pc-windows-msvc.zip", ".exe"},
	} {
		t.Run(item.platform, func(t *testing.T) {
			pe := []byte{'M', 'Z', 0, 0}
			binary := machO
			if item.suffix != "" {
				binary = pe
			}
			artifact, archive := testArtifact(t, item.platform, item.fileName,
				map[string][]byte{"lumi" + item.suffix: binary, "lumid" + item.suffix: binary, "LICENSE": []byte("MIT")})
			root := filepath.Join(t.TempDir(), "lumi")
			version, err := testInstaller(root, artifact, archive).Install(context.Background())
			if err != nil {
				t.Fatalf("install: %v", err)
			}
			if version != OfficialReleaseVersion {
				t.Fatalf("version = %q", version)
			}
			current, err := LoadCurrent(root)
			if err != nil {
				t.Fatalf("load current: %v", err)
			}
			lumi, lumid, err := current.Binaries(root)
			if err != nil {
				t.Fatal(err)
			}
			if filepath.Base(lumi) != "lumi"+item.suffix || filepath.Base(lumid) != "lumid"+item.suffix || current.Platform != item.platform {
				t.Fatalf("current = %+v", current)
			}
			if _, err := os.Stat(filepath.Join(root, "install.json")); !os.IsNotExist(err) {
				t.Fatalf("install journal remains: %v", err)
			}
		})
	}
}

func TestReleaseInstallerRejectsDigestMismatchAndMissingBinaries(t *testing.T) {
	artifact, archive := testArtifact(t, "darwin/arm64", "lumi-aarch64-apple-darwin.tar.gz", map[string][]byte{"lumi": machO, "lumid": machO})
	tampered := artifact
	tampered.SHA256 = strings.Repeat("0", 64)
	if _, err := testInstaller(filepath.Join(t.TempDir(), "lumi"), tampered, archive).Install(context.Background()); err == nil {
		t.Fatal("a tampered archive was accepted")
	}
	incomplete, archive := testArtifact(t, "darwin/arm64", "lumi-aarch64-apple-darwin.tar.gz", map[string][]byte{"lumi": machO})
	if _, err := testInstaller(filepath.Join(t.TempDir(), "lumi"), incomplete, archive).Install(context.Background()); err == nil || !strings.Contains(err.Error(), "lumid") {
		t.Fatalf("an archive without lumid = %v", err)
	}
	escaping, archive := testArtifact(t, "darwin/arm64", "lumi-aarch64-apple-darwin.tar.gz", map[string][]byte{"lumi": machO, "lumid": machO, "../evil": machO})
	if _, err := testInstaller(filepath.Join(t.TempDir(), "lumi"), escaping, archive).Install(context.Background()); err == nil {
		t.Fatal("an archive entry outside its root was accepted")
	}
}

func TestOfficialCatalogNamesExactReleaseURLs(t *testing.T) {
	for platform, artifact := range officialReleaseArtifacts {
		if artifact.Platform != platform {
			t.Errorf("%s names platform %s", platform, artifact.Platform)
		}
		if err := validateReleaseArtifact(artifact); err != nil {
			t.Errorf("%s: %v", platform, err)
		}
	}
	for _, platform := range []string{"darwin/arm64", "windows/amd64"} {
		if !ReleaseAvailable(platform) {
			t.Errorf("the pinned release lacks Desktop platform %s", platform)
		}
	}
}

func TestReconcileOfficialReleaseCompletesPromotedTarget(t *testing.T) {
	artifact, archive := testArtifact(t, "darwin/arm64", "lumi-aarch64-apple-darwin.tar.gz", map[string][]byte{"lumi": machO, "lumid": machO})
	// Reconciliation trusts the embedded catalog, so temporarily install the
	// test digest there as well and restore it before the test returns.
	original, had := officialReleaseArtifacts[artifact.Platform]
	officialReleaseArtifacts[artifact.Platform] = artifact
	t.Cleanup(func() {
		if had {
			officialReleaseArtifacts[artifact.Platform] = original
		} else {
			delete(officialReleaseArtifacts, artifact.Platform)
		}
	})
	root := filepath.Join(t.TempDir(), "lumi")
	if _, err := testInstaller(root, artifact, archive).Install(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, "current.json")); err != nil {
		t.Fatal(err)
	}
	journal := InstallJournal{
		Phase: "promoting", Version: artifact.Version, Platform: artifact.Platform,
		TargetHash: artifact.SHA256, Target: safeVersionName(artifact.Version),
	}
	if err := writeJournal(root, journal); err != nil {
		t.Fatal(err)
	}
	if err := ReconcileOfficialReleaseInstall(root); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if _, err := LoadCurrent(root); err != nil {
		t.Fatalf("load reconciled current: %v", err)
	}
}

func TestProbeLumiBinaryValidatesExecutableHeaderWithoutRunningIt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lumid")
	if err := os.WriteFile(path, machO, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := probeLumiBinary(context.Background(), path); err != nil {
		t.Fatalf("probe Mach-O: %v", err)
	}
	if err := os.WriteFile(path, []byte("not an executable"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := probeLumiBinary(context.Background(), path); err == nil {
		t.Fatal("invalid executable header was accepted")
	}
}
