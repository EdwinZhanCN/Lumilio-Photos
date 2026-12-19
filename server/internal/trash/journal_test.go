package trash

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/kernel/id"
)

// Invariant: every (status, phase) pair a row can hold is one state of its
// machine, and the partition is exact: no pair is two states.
func TestOperationStatePartition(t *testing.T) {
	statuses := []string{StatusRunning, StatusCompleted, StatusRolledBack, "failed", ""}
	phases := []string{PhasePrepared, PhaseFilesystemApplied, PhaseCatalogCommitted, PhaseCompleted, PhaseFailed, "rollback_required", ""}
	wantTrash := map[[2]string]TrashOpState{
		{StatusRunning, PhasePrepared}:          TrashOpPrepared,
		{StatusRunning, PhaseFilesystemApplied}: TrashOpFilesystemApplied,
		{StatusCompleted, PhaseCompleted}:       TrashOpCompleted,
		{StatusRolledBack, PhaseFailed}:         TrashOpRolledBack,
	}
	wantRestore := map[[2]string]RestoreOpState{
		{StatusRunning, PhasePrepared}:          RestoreOpPrepared,
		{StatusRunning, PhaseFilesystemApplied}: RestoreOpFilesystemApplied,
		{StatusRunning, PhaseCatalogCommitted}:  RestoreOpCatalogCommitted,
		{StatusCompleted, PhaseCompleted}:       RestoreOpCompleted,
		{StatusRolledBack, PhaseFailed}:         RestoreOpRolledBack,
	}
	for _, s := range statuses {
		for _, p := range phases {
			got, err := TrashOpStateOf(s, p)
			want, ok := wantTrash[[2]string{s, p}]
			if (err == nil) != ok || (ok && got != want) {
				t.Errorf("trash (%s, %s): %v, %v", s, p, got, err)
			}
			rgot, err := RestoreOpStateOf(s, p)
			rwant, ok := wantRestore[[2]string{s, p}]
			if (err == nil) != ok || (ok && rgot != rwant) {
				t.Errorf("restore (%s, %s): %v, %v", s, p, rgot, err)
			}
			row := OperationRow{Status: s, Phase: p}
			if row.Running() != (s == StatusRunning) {
				t.Errorf("Running of %s", s)
			}
		}
	}
}

func TestDecideBegin(t *testing.T) {
	a, e := id.Nth(1), id.Nth(2)
	got, err := DecideBeginDelete(BeginFacts{})
	if err != nil || got != TrashOpPrepared {
		t.Fatalf("a new request: %v, %v", got, err)
	}
	if got, err := DecideBeginRestore(BeginFacts{}); err != nil || got != RestoreOpPrepared {
		t.Fatalf("a new restore: %v, %v", got, err)
	}
	if _, err := DecideBeginDelete(BeginFacts{GoneAssets: []id.ID{a}}); !errors.Is(err, ErrAssetGone) || !Refused(err) {
		t.Fatalf("a purged Asset: %v", err)
	}
	if _, err := DecideBeginRestore(BeginFacts{GoneAssets: []id.ID{a}}); !errors.Is(err, ErrAssetGone) {
		t.Fatalf("a purged Asset of a restore: %v", err)
	}
	if _, err := DecideBeginDelete(BeginFacts{BusyEntries: []id.ID{e}}); !errors.Is(err, ErrJournalRunning) || !Refused(err) {
		t.Fatalf("an entry a running restore names: %v", err)
	}
	if _, err := DecideBeginRestore(BeginFacts{BusyEntries: []id.ID{e}}); !errors.Is(err, ErrJournalRunning) {
		t.Fatalf("an entry a running restore names, for a restore: %v", err)
	}
	// A request id a row has is refused in every state of that row, and a row of
	// the other kind is read as the state of its status.
	rows := []OperationRow{
		{Kind: KindTrashAssets, Status: StatusRunning, Phase: PhasePrepared},
		{Kind: KindTrashAssets, Status: StatusRunning, Phase: PhaseFilesystemApplied},
		{Kind: KindTrashAssets, Status: StatusCompleted, Phase: PhaseCompleted},
		{Kind: KindTrashAssets, Status: StatusRolledBack, Phase: PhaseFailed},
		{Kind: KindRestoreAssets, Status: StatusRunning, Phase: PhasePrepared},
		{Kind: KindRestoreAssets, Status: StatusRunning, Phase: PhaseCatalogCommitted},
		{Kind: KindRestoreAssets, Status: StatusCompleted, Phase: PhaseCompleted},
		{Kind: KindRestoreAssets, Status: StatusRolledBack, Phase: PhaseFailed},
	}
	for _, r := range rows {
		if _, err := DecideBeginDelete(BeginFacts{Existing: &r}); !errors.Is(err, ErrRequestExists) || !Refused(err) {
			t.Errorf("delete begin over %v/%v/%v: %v", r.Kind, r.Status, r.Phase, err)
		}
		if _, err := DecideBeginRestore(BeginFacts{Existing: &r}); !errors.Is(err, ErrRequestExists) || !Refused(err) {
			t.Errorf("restore begin over %v/%v/%v: %v", r.Kind, r.Status, r.Phase, err)
		}
	}
	bad := OperationRow{Status: "failed", Phase: "rollback_required"}
	if _, err := DecideBeginDelete(BeginFacts{Existing: &bad}); err == nil || errors.Is(err, ErrRequestExists) {
		t.Errorf("a row in no state is an error, not a refusal: %v", err)
	}
	if _, err := DecideBeginRestore(BeginFacts{Existing: &bad}); err == nil || errors.Is(err, ErrRequestExists) {
		t.Errorf("a row in no state is an error, not a refusal (restore): %v", err)
	}
}

// Every decision of a journal write goes through the table: for each source
// state, the decision agrees with the cell.
func TestJournalDecisionsFollowTheirCells(t *testing.T) {
	for _, from := range TrashOpTable.States() {
		for _, f := range []DeleteFailure{AllRestored, SomeKept, RepositoryUnavailable} {
			ev, to, err := DecideDeleteFailure(from, f)
			outs, _ := TrashOpTable.Step(from, ev)
			if want := named(outs, TrashOpRolledBack); (err == nil) != want || (err == nil && to != TrashOpRolledBack) {
				t.Errorf("delete failure %d from %s: %v, %v (cell names rolled_back: %v)", f, from, to, err, want)
			}
		}
		_, err := DecideAdvanceDelete(from)
		outs, _ := TrashOpTable.Step(from, TrashOpOnE6AdvanceFilesystemApplied)
		if (err == nil) != named(outs, TrashOpFilesystemApplied) {
			t.Errorf("advance delete from %s: %v", from, err)
		}
		for _, by := range []By{ByRun, ByRecover} {
			ev, to, err := DecideCommitTrash(from, by)
			outs, _ := TrashOpTable.Step(from, ev)
			if (err == nil) != named(outs, TrashOpCompleted) || (err == nil && to != TrashOpCompleted) {
				t.Errorf("commit trash by %d from %s: %v", by, from, err)
			}
			if by == ByRun && (ev != TrashOpOnE7CatalogCommit) || by == ByRecover && ev != TrashOpOnE10Recover {
				t.Errorf("commit trash by %d raises %s", by, ev)
			}
		}
	}
	if _, _, err := DecideDeleteFailure(TrashOpPrepared, 0); !errors.Is(err, ErrInvalid) {
		t.Errorf("an unknown failure: %v", err)
	}
	// What the table says about the live path: a request commits only from
	// filesystem_applied, a recovery from prepared too.
	if _, _, err := DecideCommitTrash(TrashOpPrepared, ByRun); err == nil {
		t.Error("a request does not commit before it advanced")
	}
	if _, _, err := DecideCommitTrash(TrashOpPrepared, ByRecover); err != nil {
		t.Errorf("recovery commits a prepared journal: %v", err)
	}
	for _, from := range RestoreOpTable.States() {
		for _, unavailable := range []bool{false, true} {
			ev, to, err := DecideRestoreFailure(from, unavailable)
			outs, _ := RestoreOpTable.Step(from, ev)
			if (err == nil) != named(outs, RestoreOpRolledBack) || (err == nil && to != RestoreOpRolledBack) {
				t.Errorf("restore failure from %s: %v", from, err)
			}
		}
		_, err := DecideAdvanceRestore(from)
		outs, _ := RestoreOpTable.Step(from, RestoreOpOnR5AdvanceFilesystemApplied)
		if (err == nil) != named(outs, RestoreOpFilesystemApplied) {
			t.Errorf("advance restore from %s: %v", from, err)
		}
		for _, by := range []By{ByRun, ByRecover} {
			ev, _, err := DecideCommitRestore(from, by)
			outs, _ := RestoreOpTable.Step(from, ev)
			if (err == nil) != named(outs, RestoreOpCatalogCommitted) {
				t.Errorf("commit restore by %d from %s: %v", by, from, err)
			}
			ev, _, err = DecideFinishRestore(from, by)
			outs, _ = RestoreOpTable.Step(from, ev)
			if (err == nil) != named(outs, RestoreOpCompleted) {
				t.Errorf("finish restore by %d from %s: %v", by, from, err)
			}
		}
	}
	if AuditResult(ByRun) != "succeeded" || AuditResult(ByRecover) != "recovered" {
		t.Error("audit results")
	}
	// A settled journal takes no event: every settled state refuses all of them.
	for _, from := range []TrashOpState{TrashOpCompleted, TrashOpRolledBack} {
		if _, _, err := DecideCommitTrash(from, ByRecover); !Refused(err) {
			t.Errorf("a settled Delete journal %s takes a commit: %v", from, err)
		}
	}
}

// The decision table of recovery, row by row (trash-assets-operation, by
// phase; restore-assets-operation, by phase).
func TestRecoveryDecisionTables(t *testing.T) {
	type ev = Evidence
	cases := []struct {
		name  string
		e     ev
		trash Verdict
		rest  Verdict
	}{
		{"nothing anywhere", ev{}, Verdict{RemoveRecord: true}, Verdict{}},
		{"only at the original name", ev{AtOriginal: true}, Verdict{RemoveRecord: true}, Verdict{Moved: true}},
		{"only in the trash", ev{AtTrash: true}, Verdict{Moved: true}, Verdict{}},
		{"both names, one file", ev{AtTrash: true, AtOriginal: true, Same: true}, Verdict{Moved: true, DropDuplicate: true}, Verdict{Moved: true, DropDuplicate: true}},
		{"both names, two files", ev{AtTrash: true, AtOriginal: true}, Verdict{Moved: true}, Verdict{}},
		{"repository gone", ev{RepositoryGone: true, AtTrash: true, AtOriginal: true, Same: true}, Verdict{Skipped: true}, Verdict{Skipped: true}},
		{"same without both names means nothing", ev{Same: true}, Verdict{RemoveRecord: true}, Verdict{}},
	}
	for _, c := range cases {
		if got := DecideTrashMove(c.e); got != c.trash {
			t.Errorf("trash, %s: %+v, want %+v", c.name, got, c.trash)
		}
		if got := DecideRestoreMove(c.e); got != c.rest {
			t.Errorf("restore, %s: %+v, want %+v", c.name, got, c.rest)
		}
	}
	// Invariants over all sixteen evidences: a file is never lost (a move that
	// is not moved never removes a record that has a file), and a duplicate is
	// dropped only when the two names are one file.
	for bits := range 16 {
		e := Evidence{RepositoryGone: bits&1 != 0, AtTrash: bits&2 != 0, AtOriginal: bits&4 != 0, Same: bits&8 != 0}
		v := DecideTrashMove(e)
		if v.RemoveRecord && (e.AtTrash || e.RepositoryGone) {
			t.Errorf("a Delete record removed with its file in the trash: %+v", e)
		}
		if v.DropDuplicate && (!e.AtTrash || !e.AtOriginal || !e.Same) {
			t.Errorf("a Delete dropped a name that is not a duplicate: %+v", e)
		}
		r := DecideRestoreMove(e)
		if r.RemoveRecord {
			t.Errorf("a Restore removes records only when it finishes: %+v", e)
		}
		if r.DropDuplicate && (!e.AtTrash || !e.AtOriginal || !e.Same) {
			t.Errorf("a Restore dropped a name that is not a duplicate: %+v", e)
		}
		if r.Moved && (!e.AtOriginal || (e.AtTrash && !e.Same)) {
			t.Errorf("a Restore counted a move whose file is not at the restored path alone or doubled: %+v", e)
		}
	}
	if RemoveRestoreRecord(true) || !RemoveRestoreRecord(false) {
		t.Error("a Restore record goes only when no file is at the trash path")
	}
	c := Tally([]Verdict{{Moved: true}, {Skipped: true}, {}, {Moved: true, DropDuplicate: true}})
	if c.Files != 2 || c.NotMoved != 2 {
		t.Errorf("tally %+v", c)
	}
	if c := Tally(nil); c != (Counts{}) {
		t.Errorf("tally of nothing %+v", c)
	}
}

func TestRetentionDerivation(t *testing.T) {
	now := t0
	day := 24 * time.Hour
	row := func(age time.Duration, hold Hold) *Retention {
		return &Retention{Entry: id.Nth(1), TrashedAt: now.Add(-age), Hold: hold}
	}
	cases := []struct {
		name string
		r    *Retention
		days int
		want RetentionState
	}{
		{"no row", nil, 30, RetentionNone},
		{"fresh", row(day, ""), 30, RetentionRetained},
		{"exactly at the cutoff is not yet due", row(30*day, ""), 30, RetentionRetained},
		{"a tick past the cutoff", row(30*day+time.Microsecond, ""), 30, RetentionExpired},
		{"held, fresh", row(day, HoldInherited), 30, RetentionHeld},
		{"held, old", row(400*day, HoldInherited), 30, RetentionHeld},
		{"no retention expires nothing", row(900*day, ""), 0, RetentionRetained},
		{"negative retention expires nothing", row(900*day, ""), -3, RetentionRetained},
	}
	for _, c := range cases {
		if got := RetentionStateOf(c.r, now, c.days); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
		if c.r != nil && Expired(*c.r, now, c.days) != (c.want == RetentionExpired) {
			t.Errorf("%s: Expired disagrees with the state", c.name)
		}
	}
	if _, err := RetentionWindow(0); !errors.Is(err, ErrRetention) {
		t.Errorf("no default retention: %v", err)
	}
	if w, err := RetentionWindow(2); err != nil || w != 48*time.Hour {
		t.Errorf("window %v, %v", w, err)
	}
	if _, err := Cutoff(now, -1); !errors.Is(err, ErrRetention) {
		t.Errorf("cutoff of no retention: %v", err)
	}
	if c, _ := Cutoff(now, 1); !c.Equal(now.Add(-day)) {
		t.Errorf("cutoff %v", c)
	}
	if !HoldInherited.Valid() || !Hold("").Valid() || Hold("x").Valid() {
		t.Error("holds")
	}
	if s := row(day, HoldInherited).String(); s == "" {
		t.Error("string")
	}
}

func TestRetentionDecisions(t *testing.T) {
	// H1: only an entry with no row is committed, as retained or, when the
	// request's time is older than the retention at the commit, as expired
	// (amendment 500); every other state the row could derive is no outcome.
	for _, from := range RetentionTable.States() {
		for _, after := range RetentionTable.States() {
			to, err := DecideTrashCommit(from, after)
			switch {
			case from == RetentionNone && (after == RetentionRetained || after == RetentionExpired):
				if err != nil || to != after {
					t.Errorf("H1 from none to %s: %v, %v", after, to, err)
				}
			case from == RetentionNone:
				if !errors.Is(err, ErrTarget) {
					t.Errorf("H1 from none to %s is no outcome of the cell: %v", after, err)
				}
			default:
				if !Refused(err) {
					t.Errorf("H1 from %s: %v", from, err)
				}
			}
		}
	}
	// The written row derives the state H1 leads to: a commit of a request
	// older than the retention is expired at once.
	commit := time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		requested time.Time
		want      RetentionState
	}{
		{commit.Add(-time.Hour), RetentionRetained},
		{commit.Add(-31 * 24 * time.Hour), RetentionExpired},
	} {
		after := RetentionStateOf(&Retention{TrashedAt: tc.requested}, commit, 30)
		if to, err := DecideTrashCommit(RetentionNone, after); err != nil || to != tc.want {
			t.Errorf("H1 of a request at %s: %v, %v (want %s)", tc.requested, to, err, tc.want)
		}
	}
	// H3: a held entry is accepted; the others are refused.
	for _, from := range RetentionTable.States() {
		to, err := DecideAccept(from)
		if from == RetentionHeld {
			if err != nil || to != RetentionRetained {
				t.Errorf("H3 from held: %v, %v", to, err)
			}
			continue
		}
		if !Refused(err) {
			t.Errorf("H3 from %s: %v", from, err)
		}
	}
	// H6 and H7: any trashed entry leaves, whatever its state; no row is refused.
	for _, from := range []RetentionState{RetentionHeld, RetentionRetained, RetentionExpired} {
		if to, err := DecideRestoreRetention(from); err != nil || to != RetentionNone {
			t.Errorf("H6 from %s: %v, %v", from, to, err)
		}
		if to, err := DecidePurgeRetention(from); err != nil || to != RetentionPurged {
			t.Errorf("H7 from %s: %v, %v", from, to, err)
		}
	}
	for _, from := range []RetentionState{RetentionNone, RetentionPurged} {
		if _, err := DecideRestoreRetention(from); !Refused(err) {
			t.Errorf("H6 from %s: %v", from, err)
		}
		if _, err := DecidePurgeRetention(from); !Refused(err) {
			t.Errorf("H7 from %s: %v", from, err)
		}
	}
	// H5: the expiry purges what is expired and leaves it for the next pass.
	if to, err := DecideExpiry(RetentionExpired, true); err != nil || to != RetentionPurged {
		t.Errorf("H5 purged: %v, %v", to, err)
	}
	if to, err := DecideExpiry(RetentionExpired, false); err != nil || to != RetentionExpired {
		t.Errorf("H5 left: %v, %v", to, err)
	}
	if _, err := DecideExpiry(RetentionHeld, true); err == nil {
		t.Error("a held entry is never purged by the expiry pass")
	}
	for _, from := range []RetentionState{RetentionHeld, RetentionRetained} {
		// Neither is listed as expired, so the pass has no step for it: the
		// cell leaves it where it is, which is not what DecideExpiry asks.
		if _, err := DecideExpiry(from, false); !errors.Is(err, ErrTarget) {
			t.Errorf("H5 on %s: %v", from, err)
		}
	}
	// H2.
	if s, err := DecideAdopt(AdoptFacts{}); err != nil || s != RetentionHeld {
		t.Errorf("adopt an unknown record: %v, %v", s, err)
	}
	if _, err := DecideAdopt(AdoptFacts{Running: true}); !errors.Is(err, ErrJournalRunning) || !Refused(err) {
		t.Errorf("adopt a record a running journal names: %v", err)
	}
	for _, known := range []RetentionState{RetentionHeld, RetentionRetained, RetentionExpired} {
		if _, err := DecideAdopt(AdoptFacts{Known: true, KnownAs: known}); !errors.Is(err, ErrEntryKnown) || !Refused(err) {
			t.Errorf("adopt a known trash id (%s): %v", known, err)
		}
	}
}

func TestDecidePurge(t *testing.T) {
	trashed := Candidate{Entry: id.Nth(1), Asset: id.Nth(2), State: asset.EntryTrashed, Revision: 3}
	missing := Candidate{Entry: id.Nth(3), Asset: id.Nth(4), State: asset.EntryMissing, Revision: 5}
	cases := []struct {
		name string
		c    Candidate
		cur  Current
		want error
	}{
		{"trashed, unlinked", trashed, Current{Found: true, State: asset.EntryTrashed, Revision: 3}, nil},
		{"trashed, revision moved on (P12)", trashed, Current{Found: true, State: asset.EntryTrashed, Revision: 9}, ErrEntryChanged},
		{"trashed, restored meanwhile", trashed, Current{Found: true, State: asset.EntryPresent, Revision: 4}, ErrEntryChanged},
		{"trashed, already purged", trashed, Current{}, ErrEntryChanged},
		{"trashed, last entry of an Asset a journal names", trashed, Current{Found: true, State: asset.EntryTrashed, Revision: 3, LastEntry: true, Named: true}, ErrJournalRunning},
		{"trashed, named but not the last entry", trashed, Current{Found: true, State: asset.EntryTrashed, Revision: 3, Named: true}, nil},
		{"trashed, last entry, no journal", trashed, Current{Found: true, State: asset.EntryTrashed, Revision: 3, LastEntry: true}, nil},
		{"missing, unchanged", missing, Current{Found: true, State: asset.EntryMissing, Revision: 5}, nil},
		{"missing, file returned", missing, Current{Found: true, State: asset.EntryPresent, Revision: 6}, ErrEntryChanged},
		{"missing, another revision", missing, Current{Found: true, State: asset.EntryMissing, Revision: 6}, ErrEntryChanged},
		{"missing, journal", missing, Current{Found: true, State: asset.EntryMissing, Revision: 5, LastEntry: true, Named: true}, ErrJournalRunning},
		{"missing, gone", missing, Current{}, ErrEntryChanged},
	}
	for _, c := range cases {
		err := DecidePurge(c.c, c.cur)
		if c.want == nil {
			if err != nil {
				t.Errorf("%s: %v", c.name, err)
			}
			continue
		}
		if !errors.Is(err, c.want) || !Refused(err) {
			t.Errorf("%s: got %v, want a refusal %v", c.name, err, c.want)
		}
	}
	for _, st := range []asset.EntryState{asset.EntryPresent, asset.EntryPendingHash, asset.EntryUnsupported} {
		if err := DecidePurge(Candidate{State: st}, Current{Found: true, State: st}); !errors.Is(err, ErrInvalid) {
			t.Errorf("a %s entry is not purged by an action: %v", st, err)
		}
	}
	// P5 and P6.
	if to, err := DecideUnlink(PurgeTrashedIntact, UnlinkDone); err != nil || to != PurgeUnlinkedPendingPurge {
		t.Errorf("unlink ok: %v, %v", to, err)
	}
	if to, err := DecideUnlink(PurgeTrashedIntact, UnlinkFileKept); err != nil || to != PurgeTrashedIntact {
		t.Errorf("unlink error: %v, %v", to, err)
	}
	// Amendment 500: the file went and the directory or sidecar stayed.
	if to, err := DecideUnlink(PurgeTrashedIntact, UnlinkFileGone); err != nil || to != PurgeUnlinkedPendingPurge {
		t.Errorf("unlink stopped after the file: %v, %v", to, err)
	}
	for _, u := range []Unlinked{UnlinkDone, UnlinkFileKept, UnlinkFileGone} {
		if to, err := DecideUnlink(PurgeUnlinkedPendingPurge, u); err != nil || to != PurgeUnlinkedPendingPurge {
			t.Errorf("unlink again (%d): %v, %v", u, to, err)
		}
		if _, err := DecideUnlink(PurgeMissingEntry, u); !Refused(err) {
			t.Errorf("a missing entry has no disk step (%d): %v", u, err)
		}
	}
	if _, err := DecideUnlink(PurgeTrashedIntact, 0); !errors.Is(err, ErrInvalid) {
		t.Errorf("an unknown unlink end: %v", err)
	}
	if fmt.Sprint(PurgeBatch) != "256" {
		t.Error("batch")
	}
}

func TestDecideRepositoryRemoval(t *testing.T) {
	for _, from := range []RetentionState{RetentionHeld, RetentionRetained, RetentionExpired} {
		if to, err := DecideRepositoryRemoval(from); err != nil || to != RetentionPurged {
			t.Errorf("H9 from %s: %v, %v", from, to, err)
		}
	}
	if to, err := DecideRepositoryRemoval(RetentionNone); err != nil || to != RetentionNone {
		t.Errorf("H9 from none: %v, %v", to, err)
	}
	if to, err := DecideRepositoryRemoval(RetentionPurged); err != nil || to != RetentionPurged {
		t.Errorf("H9 from purged: %v, %v", to, err)
	}
}
