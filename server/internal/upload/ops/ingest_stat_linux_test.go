//go:build linux

package ops_test

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/repofs"
)

// The entry an ingest binds records the ctime and the file id of the final file
// (amendment 471); the checked instant is the bind's own.
func TestIngestedEntryRecordsCtimeAndFileID(t *testing.T) {
	r := newRig(t, repofs.StrategyFlat)
	a := r.accept("photo.jpg", "bytes of a photo")
	r.deliver(a)
	c := r.commit(a.commit)
	if c.Entry.IsZero() {
		t.Fatalf("commit = %+v", c)
	}
	fi, err := os.Lstat(filepath.Join(r.fx.Dir, "inbox/photo.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	st := fi.Sys().(*syscall.Stat_t)
	got, err := catalogtest.Read(t, r.d, entryRead(assetstore.Entries{}.Get, c.Entry))
	if err != nil {
		t.Fatal(err)
	}
	if got.Stat.CtimeNS == nil || *got.Stat.CtimeNS != st.Ctim.Nano() {
		t.Errorf("ctime_ns = %v, want %d", got.Stat.CtimeNS, st.Ctim.Nano())
	}
	if want := fmt.Sprintf("%d:%d", st.Dev, st.Ino); got.Stat.FileID == nil || *got.Stat.FileID != want {
		t.Errorf("file_id = %v, want %s", got.Stat.FileID, want)
	}
	if got.Stat.CheckedNS == 0 {
		t.Error("stat_checked_ns is not set by the bind")
	}
}

// entryRead binds a store getter to one entry as a read, without naming the
// transaction type a test has no business with.
func entryRead[Q, T any](get func(Q, id.ID) (T, error), eid id.ID) func(Q) (T, error) {
	return func(q Q) (T, error) { return get(q, eid) }
}
