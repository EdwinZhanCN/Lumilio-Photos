//go:build linux

package repofs_test

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"lumilio.dev/server/internal/repofs/repofstest"
)

func TestEntryAndHashRecordCtimeAndFileID(t *testing.T) {
	f := repofstest.New(t, "", "")
	f.Write(t, "inbox/a.jpg", "hello", 0o600)
	full := filepath.Join(f.Dir, "inbox/a.jpg")
	past := time.Unix(1_000_000_000, 0)
	if err := os.Chtimes(full, past, past); err != nil {
		t.Fatal(err)
	}
	var st syscall.Stat_t
	if err := syscall.Lstat(full, &st); err != nil {
		t.Fatal(err)
	}
	wantCtime := int64(st.Ctim.Sec)*1e9 + int64(st.Ctim.Nsec) //nolint:unconvert // width differs by architecture
	wantID := fmt.Sprintf("%d:%d", st.Dev, st.Ino)

	lst, err := f.Scan.Lstat(f.Repo, media(t, "inbox/a.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	es, err := f.Scan.ReadDir(f.Repo, media(t, "inbox"))
	if err != nil || len(es) != 1 {
		t.Fatalf("%+v %v", es, err)
	}
	h, err := f.Scan.Hash(f.Repo, media(t, "inbox/a.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	type pair struct {
		name string
		c    *int64
		id   *string
	}
	for _, p := range []pair{{"Lstat", lst.CtimeNs, lst.FileID}, {"ReadDir", es[0].CtimeNs, es[0].FileID}, {"Hash", h.CtimeNs, h.FileID}} {
		if p.c == nil || p.id == nil {
			t.Fatalf("%s: nil pair", p.name)
		}
		if *p.c != wantCtime || *p.id != wantID {
			t.Errorf("%s: %d %s, want %d %s", p.name, *p.c, *p.id, wantCtime, wantID)
		}
	}
	for name, pr := range map[string]struct {
		c *int64
		m int64
	}{"Lstat": {lst.CtimeNs, lst.MtimeNs}, "ReadDir": {es[0].CtimeNs, es[0].MtimeNs}, "Hash": {h.CtimeNs, h.MtimeNs}} {
		if *pr.c == pr.m {
			t.Errorf("%s: CtimeNs equals MtimeNs %d; test cannot tell them apart", name, pr.m)
		}
	}
	if *lst.FileID != fmt.Sprintf("%d:%d", lst.Identity.Dev, lst.Identity.Ino) {
		t.Errorf("FileID %s does not match Identity %+v", *lst.FileID, lst.Identity)
	}
}

func TestCtimeNeverGoesBackAfterChmod(t *testing.T) {
	f := repofstest.New(t, "", "")
	f.Write(t, "inbox/a.jpg", "hello", 0o600)
	before, err := f.Scan.Lstat(f.Repo, media(t, "inbox/a.jpg"))
	if err != nil || before.CtimeNs == nil {
		t.Fatalf("%+v %v", before, err)
	}
	if err := os.Chmod(filepath.Join(f.Dir, "inbox/a.jpg"), 0o640); err != nil {
		t.Fatal(err)
	}
	after, err := f.Scan.Lstat(f.Repo, media(t, "inbox/a.jpg"))
	if err != nil || after.CtimeNs == nil {
		t.Fatalf("%+v %v", after, err)
	}
	if *after.CtimeNs < *before.CtimeNs {
		t.Errorf("ctime went back: %d -> %d", *before.CtimeNs, *after.CtimeNs)
	}
	if *after.FileID != *before.FileID {
		t.Errorf("file id changed by chmod")
	}
}
