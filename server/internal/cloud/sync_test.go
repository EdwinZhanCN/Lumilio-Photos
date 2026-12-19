package cloud

import (
	"errors"
	"testing"
)

func TestCursorDecisions(t *testing.T) {
	for _, from := range CursorTable.States() {
		if to, err := DecideSavePage(from); err != nil || to != CursorSaved {
			t.Errorf("save-page from %s: %v, %v", from, to, err)
		}
		to, err := DecideBindReset(from, false)
		if err != nil || to != CursorAbsent {
			t.Errorf("bind-reset from %s: %v, %v", from, to, err)
		}
		to, err = DecideBindReset(from, true)
		if !errors.Is(err, ErrImportRunning) || to != from {
			t.Errorf("bind-reset while active from %s: %v, %v", from, to, err)
		}
	}
	if CursorOf(false) != CursorAbsent || CursorOf(true) != CursorSaved {
		t.Error("CursorOf")
	}
}

func TestSyncFileDecisions(t *testing.T) {
	if SyncFileOf(false, false) != FileAbsent || SyncFileOf(false, true) != FileAbsent ||
		SyncFileOf(true, true) != FileSynced || SyncFileOf(true, false) != FileSyncedDeduped {
		t.Error("SyncFileOf")
	}
	for _, from := range SyncFileTable.States() {
		for _, asset := range []bool{true, false} {
			to, err := DecideMaterialized(from, asset)
			want := FileSyncedDeduped
			if asset {
				want = FileSynced
			}
			if err != nil || to != want {
				t.Errorf("materialized from %s asset=%v: %v, %v", from, asset, to, err)
			}
		}
	}
	// list-check: the stored etag decides, and a missing row downloads.
	for _, c := range []struct {
		from           SyncFileState
		stored, listed string
		want           bool
	}{
		{FileAbsent, "", "", true},
		{FileAbsent, "a", "a", true},
		{FileSynced, "a", "a", false},
		{FileSynced, "a", "b", true},
		{FileSyncedDeduped, "a", "a", false},
		{FileSyncedDeduped, "a", "b", true},
		{FileSynced, "", "", false},
	} {
		if got := NeedsDownload(c.from, c.stored, c.listed); got != c.want {
			t.Errorf("%+v = %v", c, got)
		}
	}
}
