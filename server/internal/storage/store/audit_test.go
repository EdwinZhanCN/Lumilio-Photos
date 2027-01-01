package store_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/storage/store"
)

func TestAuditDefaultsAndRoundTrip(t *testing.T) {
	d := open(t)
	uid := int64(register(t, d, "alice"))
	rec := write(t, d, audit.Record(storage.AuditInput{Action: " rename ", ActorUserID: &uid, TargetID: "r1", OldPath: "/a", NewPath: "/b",
		Details: map[string]any{"k": "v"}}))
	if rec.Actor != "server" || rec.TargetType != "runtime_config" || rec.Source != "server" || rec.ConfirmationType != "none" || rec.Result != "succeeded" || rec.Action != "rename" {
		t.Fatalf("defaults = %+v", rec.AuditInput)
	}
	got := read(t, d, audit.List(store.Filter{}))
	if len(got) != 1 || got[0].EventID != rec.EventID || got[0].OldPath != "/a" || got[0].NewPath != "/b" || got[0].TargetID != "r1" ||
		got[0].ActorUserID == nil || *got[0].ActorUserID != uid || string(got[0].DetailsJSON) != `{"k":"v"}` || !got[0].OccurredAt.Equal(rec.OccurredAt) {
		t.Fatalf("round trip = %+v", got)
	}
	// The source follows the actor.
	for actor, want := range map[string]string{"web:admin": "web", "desktop_host:1": "desktop_host", "startup recovery": "recovery", "test-x": "test", "": "server"} {
		r := write(t, d, audit.Record(storage.AuditInput{Actor: actor, Action: "a"}))
		if r.Source != want {
			t.Errorf("actor %q: source %s, want %s", actor, r.Source, want)
		}
	}
}

func TestAuditInvalidWritesNothing(t *testing.T) {
	d := open(t)
	bad := []storage.AuditInput{
		{Action: "a", Result: "exploded"},
		{Action: "a", TargetType: "volume"},
		{Action: "a", Source: "cli"},
		{Action: ""},
		{Action: strings.Repeat("x", 101)},
		{Action: "a", Actor: strings.Repeat("x", 201)},
	}
	for i, in := range bad {
		writeErr(t, d, audit.Record(in), storage.ErrAuditInvalid)
		if n := count(t, d, "SELECT COUNT(*) FROM lifecycle_audit_events"); n != 0 {
			t.Fatalf("case %d wrote %d rows", i, n)
		}
	}
}

func TestAuditEveryResultIsItsMachineState(t *testing.T) {
	d := open(t)
	for result, want := range map[string]storage.AuditState{"succeeded": storage.AuditSucceeded, "failed": storage.AuditFailed, "rejected": storage.AuditRejected, "recovered": storage.AuditRecovered} {
		write(t, d, audit.Record(storage.AuditInput{Action: "a", Result: result}))
		if got, _ := storage.AuditStateOf(result); got != want {
			t.Errorf("%s -> %s, want %s", result, got, want)
		}
	}
}

func TestAuditListPagingAndFilter(t *testing.T) {
	d := open(t)
	for i := 0; i < 5; i++ {
		d.SetNow(epoch.Add(time.Duration(i) * time.Second))
		tt, tid := "repository", "r1"
		if i%2 == 1 {
			tt, tid = "storage_location", "l1"
		}
		write(t, d, audit.Record(storage.AuditInput{Action: fmt.Sprintf("a%d", i), TargetType: tt, TargetID: tid}))
	}
	all := read(t, d, audit.List(store.Filter{}))
	if len(all) != 5 || all[0].Action != "a4" || all[4].Action != "a0" {
		t.Fatalf("newest first: %v", actions(all))
	}
	if page := read(t, d, audit.List(store.Filter{Limit: 2, Offset: 1})); len(page) != 2 || page[0].Action != "a3" {
		t.Fatalf("page = %v", actions(page))
	}
	if got := read(t, d, audit.List(store.Filter{Limit: 5000})); len(got) != 5 {
		t.Fatalf("a limit past 200 falls back to 100: %d rows", len(got))
	}
	if got := read(t, d, audit.List(store.Filter{TargetType: "repository", TargetID: "r1"})); fmt.Sprint(actions(got)) != "[a4 a2 a0]" {
		t.Fatalf("filtered = %v", actions(got))
	}
	for _, f := range []store.Filter{{TargetType: "repository"}, {TargetID: "r1"}} {
		if _, err := catalogtestRead(t, d, audit.List(f)); !errors.Is(err, store.ErrFilter) {
			t.Fatalf("%+v: %v", f, err)
		}
	}
}

func actions(rs []storage.AuditRecord) []string {
	var out []string
	for _, r := range rs {
		out = append(out, r.Action)
	}
	return out
}

// Nothing in the store updates or deletes an audit row (U7: no code path);
// the table refuses every modify attempt of an existing row.
// The store has no write that changes or deletes an audit row: every other
// write path leaves the rows already recorded as they were.
func TestAuditRowsAreNeverRewritten(t *testing.T) {
	d := open(t)
	snapshot := func() map[string]string {
		m := map[string]string{}
		for _, r := range read(t, d, audit.List(store.Filter{})) {
			m[r.EventID] = fmt.Sprintf("%+v", r)
		}
		return m
	}
	loc := defaultLocation(t, d)
	p := primary(t, d, loc)
	b := begin(t, d, "a1", storage.KindCreateRepository, `{}`)
	write(t, d, ops.UndoFailed(b.Row.OperationID, storage.PhaseFilesystemApplied, nil, errors.New("x"), false))
	c := begin(t, d, "a2", storage.KindRenameRepository, `{}`)
	write(t, d, ops.Complete(c.Row.OperationID, nil, false))
	a := createAction(t, d, "a3", storage.HostActionOpenRepository)
	write(t, d, acts.Finish(a.ActionID, false, nil, "invalid_path", "x"))
	write(t, d, audit.Record(storage.AuditInput{Action: "manual"}))
	before := snapshot()
	if len(before) < 3 {
		t.Fatalf("%d audit rows recorded", len(before))
	}
	// Every write path that can be driven again.
	write(t, d, ops.UndoFailed(b.Row.OperationID, storage.PhaseCatalogCommitted, nil, errors.New("y"), true))
	write(t, d, ops.Fail(c.Row.OperationID, nil, errors.New("z"), false))
	write(t, d, acts.Finish(a.ActionID, false, nil, "other", "y"))
	write(t, d, acts.ExpirePending())
	write(t, d, acts.RecoverInterrupted())
	write(t, d, repos.BeginMaintenance(p.ID))
	write(t, d, locs.SetMountFingerprint(loc.ID, "fp"))
	after := snapshot()
	for eid, row := range before {
		if after[eid] != row {
			t.Fatalf("row %s changed or went:\nbefore %s\nafter  %s", eid, row, after[eid])
		}
	}
}

// An event names its target as the target's row did when it was written, or as
// the caller says when the row is gone, and its actor as the user is called now.
func TestAuditNamesItsTargetAndActor(t *testing.T) {
	d := open(t)
	uid := int64(register(t, d, "alice"))
	loc := defaultLocation(t, d)
	p := primary(t, d, loc)
	for _, in := range []storage.AuditInput{
		{Action: "repo", TargetType: "repository", TargetID: p.ID.String(), TargetName: "stale", ActorUserID: &uid},
		{Action: "location", TargetType: "storage_location", TargetID: loc.ID.String()},
		{Action: "gone", TargetType: "repository", TargetID: "r-gone", TargetName: "Old phone"},
		{Action: "assets", TargetType: "asset"},
	} {
		write(t, d, audit.Record(in))
	}
	want := map[string][2]string{"repo": {p.Name, "alice"}, "location": {loc.Name, ""}, "gone": {"Old phone", ""}, "assets": {"", ""}}
	for _, r := range read(t, d, audit.List(store.Filter{})) {
		if got := [2]string{r.TargetName, r.ActorName}; got != want[r.Action] {
			t.Errorf("%s is named %q, want %q", r.Action, got, want[r.Action])
		}
	}
	if got := read(t, d, audit.List(store.Filter{TargetType: "repository", TargetID: p.ID.String()})); len(got) != 1 || got[0].ActorName != "alice" {
		t.Errorf("filtered = %+v", got)
	}
}
