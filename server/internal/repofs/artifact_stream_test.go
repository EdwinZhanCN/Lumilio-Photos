package repofs_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/native/hostfs"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/repofstest"
)

var streamArt = repofs.ArtifactID{SourceFence: "content-2", Stage: "transcode", PipelineVersion: "asset-v1", Name: "web.mp4"}

const streamName = ".lumilio/cache/artifacts/content-2/transcode/asset-v1/web.mp4"

// withScratch runs fn with a scratch file holding data.
func withScratch(t *testing.T, data string, fn func(f hostfs.File)) {
	t.Helper()
	err := hostfs.Scratch{Dir: t.TempDir()}.With(".mp4", func(f hostfs.File) error {
		if err := os.WriteFile(f.Path(), []byte(data), 0o600); err != nil {
			return err
		}
		fn(f)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func noTemps(t *testing.T, f *repofstest.Fixture) {
	t.Helper()
	for name := range repofstest.Snapshot(t, f.Dir) {
		if strings.HasPrefix(name, ".lumilio/work/tmp/") {
			t.Errorf("leftover temp %s", name)
		}
	}
}

func TestPublishFile(t *testing.T) {
	f := repofstest.New(t, "", "")
	af := f.Gen.Artifacts
	big := strings.Repeat("0123456789abcdef", 10000) // longer than the comparison chunk
	withScratch(t, big, func(src hostfs.File) {
		adopted, err := af.PublishFile(f.Repo, streamArt, src)
		if err != nil || adopted {
			t.Fatalf("first: %v %v", adopted, err)
		}
		node := repofstest.Snapshot(t, f.Dir)[streamName]
		if node.Content != big || node.Mode != mode(0o644) {
			t.Errorf("published %d bytes, mode %v", len(node.Content), node.Mode)
		}
		adopted, err = af.PublishFile(f.Repo, streamArt, src)
		if err != nil || !adopted {
			t.Errorf("identical bytes: %v %v", adopted, err)
		}
	})
	withScratch(t, big[:len(big)-1]+"X", func(src hostfs.File) { // differs in the last byte only
		adopted, err := af.PublishFile(f.Repo, streamArt, src)
		if err != nil || !adopted {
			t.Errorf("other bytes: %v %v", adopted, err)
		}
	})
	withScratch(t, big[:len(big)-1], func(src hostfs.File) { // a prefix of the published file
		adopted, err := af.PublishFile(f.Repo, streamArt, src)
		if err != nil || !adopted {
			t.Errorf("shorter bytes: %v %v", adopted, err)
		}
	})
	if repofstest.Snapshot(t, f.Dir)[streamName].Content != big {
		t.Error("an artifact was replaced")
	}
	noTemps(t, f)
}

func TestPublishFileRefusals(t *testing.T) {
	f := repofstest.New(t, "", "")
	af := f.Gen.Artifacts
	err := hostfs.Scratch{Dir: t.TempDir()}.With(".mp4", func(src hostfs.File) error {
		if _, err := af.PublishFile(f.Repo, streamArt, src); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("no file written: %v", err)
		}
		if err := os.Mkdir(src.Path(), 0o700); err != nil {
			return err
		}
		if _, err := af.PublishFile(f.Repo, streamArt, src); !errors.Is(err, repofs.ErrEntryUnsupported) {
			t.Errorf("a directory: %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	noTemps(t, f)
	if _, ok := repofstest.Snapshot(t, f.Dir)[streamName]; ok {
		t.Error("something was published")
	}
}

func TestPublishFileWithoutLinks(t *testing.T) {
	f := repofstest.New(t, "", "", repofstest.WithLink(func(*os.Root, string, string) error { return errors.New("no links") }))
	withScratch(t, "bytes", func(src hostfs.File) {
		if adopted, err := f.Gen.Artifacts.PublishFile(f.Repo, streamArt, src); err != nil || adopted {
			t.Fatalf("%v %v", adopted, err)
		}
	})
	if repofstest.Snapshot(t, f.Dir)[streamName].Content != "bytes" {
		t.Error("the rename fallback did not publish")
	}
	noTemps(t, f)
}

func TestPublishCopy(t *testing.T) {
	f := repofstest.New(t, repofs.StrategyFlat, "")
	af := f.Gen.Artifacts
	orig := strings.Repeat("original-", 9000)
	f.Write(t, "inbox/clip.mp4", orig, 0o644)
	src := media(t, "inbox/clip.mp4")
	size := int64(len(orig))
	before := repofstest.Snapshot(t, f.Dir)["inbox/clip.mp4"]

	adopted, err := af.PublishCopy(f.Repo, streamArt, src, size)
	if err != nil || adopted {
		t.Fatalf("first: %v %v", adopted, err)
	}
	if n := repofstest.Snapshot(t, f.Dir)[streamName]; n.Content != orig || n.Mode != mode(0o644) {
		t.Errorf("published %d bytes, mode %v", len(n.Content), n.Mode)
	}
	if adopted, err = af.PublishCopy(f.Repo, streamArt, src, size); err != nil || !adopted {
		t.Errorf("identical bytes: %v %v", adopted, err)
	}
	// the same name with other bytes: another original of the same size
	f.Write(t, "inbox/other.mp4", strings.Repeat("different", 9000), 0o644)
	if adopted, err = af.PublishCopy(f.Repo, streamArt, media(t, "inbox/other.mp4"), size); err != nil || !adopted {
		t.Errorf("other bytes: %v %v", adopted, err)
	}
	if got := repofstest.Snapshot(t, f.Dir); got["inbox/clip.mp4"] != before || got[streamName].Content != orig {
		t.Error("the original or the artifact changed")
	}
	noTemps(t, f)
}

func TestPublishCopySourceChanged(t *testing.T) {
	f := repofstest.New(t, repofs.StrategyFlat, "")
	af := f.Gen.Artifacts
	f.Write(t, "inbox/clip.mp4", "twelve bytes", 0o644)
	before := repofstest.Snapshot(t, f.Dir)
	for _, size := range []int64{11, 13, 0, -1} {
		adopted, err := af.PublishCopy(f.Repo, streamArt, media(t, "inbox/clip.mp4"), size)
		if !errors.Is(err, repofs.ErrSourceChanged) || adopted {
			t.Errorf("size %d: %v %v", size, adopted, err)
		}
	}
	// nothing published, work/tmp empty, the original byte for byte
	after := repofstest.Snapshot(t, f.Dir)
	if _, ok := after[streamName]; ok {
		t.Error("something was published")
	}
	if len(after) != len(before) || after["inbox/clip.mp4"] != before["inbox/clip.mp4"] {
		t.Errorf("tree changed: %v", repofstest.Names(after))
	}
	noTemps(t, f)
	if _, err := os.Stat(filepath.Join(f.Dir, ".lumilio/cache/artifacts/content-2")); err == nil {
		t.Error("an artifact directory was made for a refused source")
	}
}

func TestPublishCopyRefusals(t *testing.T) {
	f := repofstest.New(t, repofs.StrategyFlat, "")
	af := f.Gen.Artifacts
	if err := os.Mkdir(filepath.Join(f.Dir, "inbox", "dir.mp4"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := af.PublishCopy(f.Repo, streamArt, media(t, "inbox/dir.mp4"), 0); !errors.Is(err, repofs.ErrEntryUnsupported) {
		t.Errorf("a directory: %v", err)
	}
	if _, err := af.PublishCopy(f.Repo, streamArt, media(t, "inbox/missing.mp4"), 1); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a missing file: %v", err)
	}
	if _, err := af.PublishCopy(f.Repo, streamArt, mustPrivate(t, ".lumilio/cache/CACHEDIR.TAG"), 1); !errors.Is(err, repofs.ErrPathNamespace) {
		t.Errorf("a private path: %v", err)
	}
	if err := os.Symlink("/etc/hostname", filepath.Join(f.Dir, "inbox", "link.mp4")); err != nil {
		t.Fatal(err)
	}
	if _, err := af.PublishCopy(f.Repo, streamArt, media(t, "inbox/link.mp4"), 1); err == nil {
		t.Error("a link out of the Repository was copied")
	}
	noTemps(t, f)
}

func TestStreamingPublishesAfterFenceClose(t *testing.T) {
	f := repofstest.New(t, repofs.StrategyFlat, "")
	f.Write(t, "inbox/clip.mp4", "abc", 0o644)
	before := repofstest.Snapshot(t, f.Dir)
	if err := f.Fence.Close(wait.Deadline{}); err != nil {
		t.Fatal(err)
	}
	withScratch(t, "abc", func(src hostfs.File) {
		if _, err := f.Gen.Artifacts.PublishFile(f.Repo, streamArt, src); !errors.Is(err, repofs.ErrStopped) {
			t.Errorf("PublishFile: %v", err)
		}
	})
	if _, err := f.Gen.Artifacts.PublishCopy(f.Repo, streamArt, media(t, "inbox/clip.mp4"), 3); !errors.Is(err, repofs.ErrStopped) {
		t.Errorf("PublishCopy: %v", err)
	}
	after := repofstest.Snapshot(t, f.Dir)
	if len(after) != len(before) {
		t.Errorf("a fenced call touched the disk: %v", repofstest.Names(after))
	}
}

// takenCall is one of the three calls, answering for a taken artifact name.
type takenCall struct {
	name string
	run  func(t *testing.T, f *repofstest.Fixture) (adopted bool, err error)
}

func takenCalls() []takenCall {
	const body = "candidate bytes"
	return []takenCall{
		{"Publish", func(t *testing.T, f *repofstest.Fixture) (bool, error) {
			return f.Gen.Artifacts.Publish(f.Repo, streamArt, []byte(body))
		}},
		{"PublishFile", func(t *testing.T, f *repofstest.Fixture) (adopted bool, err error) {
			withScratch(t, body, func(src hostfs.File) { adopted, err = f.Gen.Artifacts.PublishFile(f.Repo, streamArt, src) })
			return adopted, err
		}},
		{"PublishCopy", func(t *testing.T, f *repofstest.Fixture) (bool, error) {
			f.Write(t, "inbox/clip.mp4", body, 0o644)
			return f.Gen.Artifacts.PublishCopy(f.Repo, streamArt, media(t, "inbox/clip.mp4"), int64(len(body)))
		}},
	}
}

// TestArtifactTakenName is DESIGN 11 A3-A5 for the three calls, with and
// without hard links (the rename fallback).
func TestArtifactTakenName(t *testing.T) {
	failLink := func(*os.Root, string, string) error { return errors.New("no links") }
	for _, links := range []bool{true, false} {
		for _, c := range takenCalls() {
			var opts []repofstest.Option
			if !links {
				opts = append(opts, repofstest.WithLink(failLink))
			}
			label := c.name
			if !links {
				label += "/nolink"
			}
			mk := func(t *testing.T) *repofstest.Fixture {
				f := repofstest.New(t, repofs.StrategyFlat, "", opts...)
				if err := os.MkdirAll(filepath.Dir(filepath.Join(f.Dir, streamName)), 0o755); err != nil {
					t.Fatal(err)
				}
				return f
			}
			at := func(f *repofstest.Fixture) string { return filepath.Join(f.Dir, streamName) }
			t.Run(label+"/other bytes", func(t *testing.T) {
				f := mk(t)
				f.Write(t, streamName, "someone else's artifact", 0o644)
				if adopted, err := c.run(t, f); err != nil || !adopted {
					t.Errorf("%v %v", adopted, err)
				}
				if repofstest.Snapshot(t, f.Dir)[streamName].Content != "someone else's artifact" {
					t.Error("the artifact changed")
				}
				noTemps(t, f)
			})
			t.Run(label+"/directory", func(t *testing.T) {
				f := mk(t)
				if err := os.Mkdir(at(f), 0o755); err != nil {
					t.Fatal(err)
				}
				if adopted, err := c.run(t, f); !errors.Is(err, repofs.ErrImmutableConflict) || adopted {
					t.Errorf("%v %v", adopted, err)
				}
				noTemps(t, f)
			})
			t.Run(label+"/empty file", func(t *testing.T) {
				f := mk(t)
				if err := os.WriteFile(at(f), nil, 0o644); err != nil {
					t.Fatal(err)
				}
				if adopted, err := c.run(t, f); !errors.Is(err, repofs.ErrImmutableConflict) || adopted {
					t.Errorf("%v %v", adopted, err)
				}
				noTemps(t, f)
			})
			t.Run(label+"/symlink to artifact", func(t *testing.T) {
				f := mk(t)
				f.Write(t, ".lumilio/cache/real.bin", "private bytes", 0o644)
				if err := os.Symlink("../../../../real.bin", at(f)); err != nil {
					t.Fatal(err)
				}
				if adopted, err := c.run(t, f); err != nil || !adopted {
					t.Errorf("%v %v", adopted, err)
				}
				noTemps(t, f)
			})
			t.Run(label+"/dangling symlink", func(t *testing.T) {
				f := mk(t)
				if err := os.Symlink("nowhere", at(f)); err != nil {
					t.Fatal(err)
				}
				if adopted, err := c.run(t, f); !errors.Is(err, fs.ErrNotExist) || adopted {
					t.Errorf("%v %v", adopted, err)
				}
				noTemps(t, f)
			})
		}
	}
}

// TestPublishCopyWrongSizeOverTakenName is A1: the candidate is consumed
// before the name is examined.
func TestPublishCopyWrongSizeOverTakenName(t *testing.T) {
	f := repofstest.New(t, repofs.StrategyFlat, "")
	f.Write(t, "inbox/clip.mp4", "twelve bytes", 0o644)
	if _, err := f.Gen.Artifacts.Publish(f.Repo, streamArt, []byte("first")); err != nil {
		t.Fatal(err)
	}
	adopted, err := f.Gen.Artifacts.PublishCopy(f.Repo, streamArt, media(t, "inbox/clip.mp4"), 5)
	if !errors.Is(err, repofs.ErrSourceChanged) || adopted {
		t.Errorf("%v %v", adopted, err)
	}
	noTemps(t, f)
}

// TestPublishCopyChangedDuringCopy reaches the length check after the copy: the
// source grows between the open-time check and the copy.
func TestPublishCopyChangedDuringCopy(t *testing.T) {
	f := repofstest.New(t, repofs.StrategyFlat, "")
	f.Write(t, "inbox/clip.mp4", "twelve bytes", 0o644)
	grow := func() {
		h, err := os.OpenFile(filepath.Join(f.Dir, "inbox/clip.mp4"), os.O_WRONLY|os.O_APPEND, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = h.Close() }()
		if _, err := h.WriteString("+"); err != nil {
			t.Fatal(err)
		}
	}
	adopted, err := f.Gen.Artifacts.PublishCopyOpened(f.Repo, streamArt, media(t, "inbox/clip.mp4"), 12, grow)
	if !errors.Is(err, repofs.ErrSourceChanged) || adopted {
		t.Errorf("%v %v", adopted, err)
	}
	if _, ok := repofstest.Snapshot(t, f.Dir)[streamName]; ok {
		t.Error("something was published")
	}
	noTemps(t, f)
}
