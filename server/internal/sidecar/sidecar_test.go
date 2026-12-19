package sidecar

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"lumilio.dev/server/internal/kernel/id"
)

var epoch = time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)

// rng is a small deterministic generator for the property tests (xorshift64*).
type rng struct{ s uint64 }

func newRNG(seed uint64) *rng { return &rng{s: seed*2685821657736338717 + 88172645463325252} }

func (r *rng) next() uint64 {
	r.s ^= r.s >> 12
	r.s ^= r.s << 25
	r.s ^= r.s >> 27
	return r.s * 2685821657736338717
}

func (r *rng) n(m int) int { return int(r.next() % uint64(m)) }

func (r *rng) record() Record {
	hash := make([]byte, 64)
	for i := range hash {
		hash[i] = "0123456789abcdef"[r.n(16)]
	}
	rec := Record{
		Content:   Content{HashAlgorithm: HashAlgorithm, ContentHash: string(hash), Size: int64(r.n(1 << 20))},
		UpdatedAt: epoch.Add(time.Duration(r.n(1<<30)) * time.Microsecond),
	}
	if r.n(3) > 0 {
		v := r.n(MaxRating + 1)
		rec.Rating = &v
	}
	rec.Liked = r.n(2) == 0
	for i, k := 0, r.n(5); i < k; i++ {
		rec.Tags = append(rec.Tags, []string{"a", "b", "ü", "trip 2024", "x/y", "\"q\""}[r.n(6)])
	}
	return rec
}

// Property: Decode(Encode(r)) is r with its tags canonical and its time in UTC
// and Encode is idempotent over that (INV-55).
func TestEncodeDecodeRoundTrips(t *testing.T) {
	r := newRNG(1)
	for i := 0; i < 500; i++ {
		rec := r.record()
		a, err := Encode(rec)
		if err != nil {
			t.Fatalf("encode %+v: %v", rec, err)
		}
		got, err := Decode(a)
		if err != nil {
			t.Fatalf("decode %s: %v", a, err)
		}
		if !got.UpdatedAt.Equal(rec.UpdatedAt) || got.Content != rec.Content || got.Liked != rec.Liked || !sameRating(got.Rating, rec.Rating) {
			t.Fatalf("round trip changed %+v into %+v", rec, got)
		}
		if !sort.StringsAreSorted(got.Tags) || len(got.Tags) > len(rec.Tags) {
			t.Fatalf("tags not canonical: %v from %v", got.Tags, rec.Tags)
		}
		b, err := Encode(got)
		if err != nil || !bytes.Equal(a, b) {
			t.Fatalf("encode is not stable:\n%s\n%s", a, b)
		}
		if !bytes.HasSuffix(a, []byte("}\n")) || !strings.Contains(string(a), "\n  \"format\": 1,") {
			t.Fatalf("not two-space indented with a final newline: %q", a)
		}
	}
}

// INV-55, INV-58: the file holds the user facts and the identity of the bytes
// and nothing else, whatever the record holds.
func TestEncodeIsClosed(t *testing.T) {
	r := newRNG(2)
	want := []string{"content_hash", "format", "hash_algorithm", "liked", "rating", "size", "tags", "updated_at"}
	for i := 0; i < 50; i++ {
		b, err := Encode(r.record())
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]json.RawMessage
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		var keys []string
		for k := range m {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		if !slices.Equal(keys, want) {
			t.Fatalf("keys %v, want %v", keys, want)
		}
	}
}

func sameRating(a, b *int) bool { return (a == nil) == (b == nil) && (a == nil || *a == *b) }

func TestEncodeRefusesWhatNoReaderAccepts(t *testing.T) {
	base := newRNG(3).record()
	bad := map[string]func(*Record){
		"no algorithm": func(r *Record) { r.HashAlgorithm = "" },
		"upper hash":   func(r *Record) { r.ContentHash = "ABC" },
		"empty hash":   func(r *Record) { r.ContentHash = "" },
		"size":         func(r *Record) { r.Size = -1 },
		"rating high":  func(r *Record) { v := MaxRating + 1; r.Rating = &v },
		"rating low":   func(r *Record) { v := -1; r.Rating = &v },
		"empty tag":    func(r *Record) { r.Tags = []string{"a", ""} },
		"no time":      func(r *Record) { r.UpdatedAt = time.Time{} },
	}
	for name, mut := range bad {
		r := base
		mut(&r)
		if _, err := Encode(r); !errors.Is(err, ErrFormat) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A newer format is refused, not guessed; fields a later build adds are read
// past (contract/repository-format.md 8.1).
func TestDecodeFormats(t *testing.T) {
	good, _ := Encode(newRNG(4).record())
	for name, in := range map[string]string{
		"format 2":  strings.Replace(string(good), `"format": 1`, `"format": 2`, 1),
		"no format": strings.Replace(string(good), `"format": 1,`, ``, 1),
		"not json":  "{",
		"empty":     "",
		"array":     "[]",
	} {
		if _, err := Decode([]byte(in)); !errors.Is(err, ErrFormat) {
			t.Errorf("%s: %v", name, err)
		}
	}
	extra := strings.Replace(string(good), `"format": 1,`, `"format": 1, "future": {"x": 1},`, 1)
	if _, err := Decode([]byte(extra)); err != nil {
		t.Errorf("a later build's field: %v", err)
	}
}

func TestFactsEmpty(t *testing.T) {
	zero, five := 0, 5
	for _, tc := range []struct {
		f    Facts
		want bool
	}{
		{Facts{}, true},
		{Facts{Rating: &zero}, true},
		{Facts{Rating: &five}, false},
		{Facts{Liked: true}, false},
		{Facts{Tags: []string{"a"}}, false},
	} {
		if got := tc.f.Empty(); got != tc.want {
			t.Errorf("%+v: %v", tc.f, got)
		}
	}
}

// ---------------------------------------------------------------------------
// Derivation, cell by cell

func row(rev, applied int64, retry time.Time) *OutboxRow {
	return &OutboxRow{Asset: id.Nth(1), Revision: rev, Applied: applied, RetryAfter: retry}
}

func TestOutboxOf(t *testing.T) {
	future, past := epoch.Add(time.Minute), epoch.Add(-time.Minute)
	for _, tc := range []struct {
		name string
		f    OutboxFacts
		want OutboxState
	}{
		{"no row", OutboxFacts{Now: epoch}, OutboxAbsent},
		{"applied", OutboxFacts{Row: row(3, 3, time.Time{}), Now: epoch, StaleActive: true}, OutboxPublished},
		{"retry in the future", OutboxFacts{Row: row(3, 2, future), Now: epoch, StaleActive: true}, OutboxDeferred},
		{"retry passed, active stale", OutboxFacts{Row: row(3, 2, past), Now: epoch, StaleActive: true}, OutboxDue},
		{"retry now is passed", OutboxFacts{Row: row(3, 2, epoch), Now: epoch, StaleActive: true}, OutboxDue},
		{"no entry at all", OutboxFacts{Row: row(3, 2, time.Time{}), Now: epoch, NoEntries: true}, OutboxDue},
		{"only inactive stale", OutboxFacts{Row: row(3, 2, time.Time{}), Now: epoch, StaleInactive: true}, OutboxWaiting},
		{"both stale", OutboxFacts{Row: row(3, 2, time.Time{}), Now: epoch, StaleActive: true, StaleInactive: true}, OutboxDue},
		{"all current, not acknowledged", OutboxFacts{Row: row(3, 2, time.Time{}), Now: epoch}, OutboxDue},
	} {
		if got := OutboxOf(tc.f); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestEntryOf(t *testing.T) {
	a, b := id.Nth(1), id.Nth(2)
	bind := EntryBinding{Asset: a, Path: "x/y.jpg", Revision: 4}
	rec := func(asset id.ID, path string, rev int64, skip Skip) *EntryRow {
		return &EntryRow{Entry: id.Nth(9), Asset: asset, Path: path, Revision: rev, Skip: skip}
	}
	for _, tc := range []struct {
		name string
		row  *EntryRow
		want EntryState
	}{
		{"none", nil, EntryAbsent},
		{"same", rec(a, "x/y.jpg", 4, ""), EntryCurrent},
		{"newer revision", rec(a, "x/y.jpg", 5, ""), EntryCurrent},
		{"older revision", rec(a, "x/y.jpg", 3, ""), EntryStale},
		{"another asset", rec(b, "x/y.jpg", 4, ""), EntryStale},
		{"renamed", rec(a, "x/z.jpg", 4, ""), EntryStale},
		{"name too long", rec(a, "x/y.jpg", 4, SkipNameTooLong), EntrySkippedNameTooLong},
		{"obstructed", rec(a, "x/y.jpg", 4, SkipPathObstructed), EntrySkippedObstructed},
		{"skip decides over a lower revision", rec(a, "x/y.jpg", 1, SkipNameTooLong), EntrySkippedNameTooLong},
		{"skip decides over another asset", rec(b, "x/y.jpg", 1, SkipPathObstructed), EntrySkippedObstructed},
		{"skipped name too long at another path", rec(a, "x/z.jpg", 4, SkipNameTooLong), EntryStale},
		{"skipped obstructed at another path", rec(a, "x/z.jpg", 4, SkipPathObstructed), EntryStale},
	} {
		if got := EntryOf(tc.row, bind); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestRemovalOf(t *testing.T) {
	future, past := epoch.Add(time.Minute), epoch.Add(-time.Minute)
	r := func(retry time.Time) *RemovalRow { return &RemovalRow{Path: "a", RetryAfter: retry} }
	for _, tc := range []struct {
		name   string
		row    *RemovalRow
		active bool
		want   RemovalState
	}{
		{"none", nil, true, RemovalAbsent},
		{"none, inactive", nil, false, RemovalAbsent},
		{"queued", r(time.Time{}), true, RemovalQueued},
		{"past retry", r(past), true, RemovalQueued},
		{"future retry", r(future), true, RemovalDeferred},
		{"inactive", r(time.Time{}), false, RemovalParked},
		{"inactive beats retry", r(future), false, RemovalParked},
	} {
		if got := RemovalOf(tc.row, tc.active, epoch); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}

// ---------------------------------------------------------------------------
// Decisions, cell by cell

func TestDecideAck(t *testing.T) {
	for _, tc := range []struct {
		from    OutboxState
		ok      bool
		want    OutboxState
		refused bool
	}{
		{OutboxAbsent, true, OutboxAbsent, true},
		{OutboxAbsent, false, OutboxAbsent, true},
		{OutboxDue, true, OutboxPublished, false},
		{OutboxDue, false, OutboxDue, false},
		{OutboxDeferred, true, OutboxPublished, false},
		{OutboxDeferred, false, OutboxDeferred, false},
		{OutboxWaiting, true, OutboxWaiting, false},
		{OutboxWaiting, false, OutboxWaiting, false},
		{OutboxPublished, true, OutboxPublished, true},
		{OutboxPublished, false, OutboxPublished, true},
	} {
		got, err := DecideAck(tc.from, tc.ok)
		if Refused(err) != tc.refused || (err != nil && !tc.refused) || got != tc.want {
			t.Errorf("ack %v ok=%v: %v, %v", tc.from, tc.ok, got, err)
		}
	}
}

func TestDecideDefer(t *testing.T) {
	for _, tc := range []struct {
		from    OutboxState
		matches bool
		want    OutboxState
		refused bool
	}{
		{OutboxAbsent, true, OutboxAbsent, true},
		{OutboxDue, true, OutboxDeferred, false},
		{OutboxDue, false, OutboxDue, false},
		{OutboxDeferred, true, OutboxDeferred, false},
		{OutboxDeferred, false, OutboxDeferred, false},
		{OutboxWaiting, true, OutboxDeferred, false},
		{OutboxWaiting, false, OutboxWaiting, false},
		{OutboxPublished, true, OutboxPublished, true},
	} {
		got, err := DecideDefer(tc.from, tc.matches)
		if Refused(err) != tc.refused || (err != nil && !tc.refused) || got != tc.want {
			t.Errorf("defer %v matches=%v: %v, %v", tc.from, tc.matches, got, err)
		}
	}
}

func TestDecideRestoredAndRequeue(t *testing.T) {
	future := epoch.Add(time.Minute)
	for _, tc := range []struct {
		name            string
		f               OutboxFacts
		from            OutboxState
		restored, queue OutboxState
		queueRefused    bool
	}{
		{"absent", OutboxFacts{Now: epoch}, OutboxAbsent, OutboxAbsent, OutboxAbsent, true},
		{"due", OutboxFacts{Row: row(3, 2, time.Time{}), Now: epoch, StaleActive: true, EntriesActive: true},
			OutboxDue, OutboxDue, OutboxDue, false},
		{"deferred", OutboxFacts{Row: row(3, 2, future), Now: epoch, StaleActive: true, EntriesActive: true},
			OutboxDeferred, OutboxDeferred, OutboxDeferred, false},
		{"waiting", OutboxFacts{Row: row(3, 2, time.Time{}), Now: epoch, StaleInactive: true, EntriesInactive: true},
			OutboxWaiting, OutboxWaiting, OutboxWaiting, false},
		// a published row is re-queued and derived again (amendment 493)
		{"published, an active entry", OutboxFacts{Row: row(3, 3, time.Time{}), Now: epoch, EntriesActive: true},
			OutboxPublished, OutboxDue, OutboxDue, false},
		{"published, active and inactive entries", OutboxFacts{Row: row(3, 3, time.Time{}), Now: epoch, EntriesActive: true, EntriesInactive: true},
			OutboxPublished, OutboxDue, OutboxDue, false},
		{"published, no entry", OutboxFacts{Row: row(3, 3, time.Time{}), Now: epoch, NoEntries: true},
			OutboxPublished, OutboxDue, OutboxDue, false},
		{"published, only inactive entries", OutboxFacts{Row: row(3, 3, time.Time{}), Now: epoch, EntriesInactive: true},
			OutboxPublished, OutboxWaiting, OutboxWaiting, false},
		// E7 derives a due or waiting row again after the bump (amendment
		// 442); E6 leaves it as it was
		{"due, up to date, only inactive entries", OutboxFacts{Row: row(3, 2, time.Time{}), Now: epoch, EntriesInactive: true},
			OutboxDue, OutboxDue, OutboxWaiting, false},
		{"waiting, an active entry up to date", OutboxFacts{Row: row(3, 2, time.Time{}), Now: epoch, StaleInactive: true, EntriesActive: true, EntriesInactive: true},
			OutboxWaiting, OutboxWaiting, OutboxDue, false},
	} {
		if from := OutboxOf(tc.f); from != tc.from {
			t.Fatalf("%s: facts derive %v, want %v", tc.name, from, tc.from)
		}
		if got, err := DecideRestored(tc.f); err != nil || got != tc.restored {
			t.Errorf("restored %s: %v, %v", tc.name, got, err)
		}
		got, err := DecideRequeue(tc.f)
		if Refused(err) != tc.queueRefused || (err != nil && !tc.queueRefused) || got != tc.queue {
			t.Errorf("requeue %s: %v, %v", tc.name, got, err)
		}
	}
	// a published row with a retry time in the future derives deferred after
	// the bump, which the cell does not name: a defect of the caller
	f := OutboxFacts{Row: row(3, 3, future), Now: epoch, EntriesActive: true}
	if _, err := DecideRestored(f); !errors.Is(err, ErrTarget) {
		t.Errorf("restored, published with a future retry: %v, want ErrTarget", err)
	}
	if _, err := DecideRequeue(f); !errors.Is(err, ErrTarget) {
		t.Errorf("requeue, published with a future retry: %v, want ErrTarget", err)
	}
}

// Property: Bumped moves the revision past the applied one and records it as
// the restore's, so OutboxOf(Bumped(f)) is never published. DecideRestored
// and DecideRequeue answer the derivation their cell asks for (E6: the state
// after the bump for a published row, else the state as it is; E7: the state
// after the bump for every row; amendments 442, 493), and refuse only where
// the cell does not name that state: the error branch is what holds the cell.
func TestBumpedIsBehind(t *testing.T) {
	r := newRNG(7)
	for i := 0; i < 2000; i++ {
		f := OutboxFacts{Now: epoch, NoEntries: r.n(2) == 0, StaleActive: r.n(2) == 0, StaleInactive: r.n(2) == 0,
			EntriesActive: r.n(2) == 0, EntriesInactive: r.n(2) == 0}
		if r.n(6) == 0 {
			if g := Bumped(f); g.Row != nil || g != f {
				t.Fatalf("%+v: no row bumped to %+v", f, g)
			}
			continue
		}
		rev := int64(1 + r.n(5))
		applied := int64(r.n(int(rev) + 1))
		var retry time.Time
		if r.n(2) == 0 {
			retry = epoch.Add(time.Duration(r.n(3)-1) * time.Minute)
		}
		f.Row = row(rev, applied, retry)
		before := *f.Row
		g := Bumped(f)
		if *f.Row != before {
			t.Fatalf("%+v: Bumped changed its argument's row", f)
		}
		if g.Row.Revision != rev+1 || g.Row.Restored != rev+1 || g.Row.Applied >= g.Row.Revision || g.Row.RetryAfter != retry {
			t.Fatalf("%+v: bumped row %+v", f, *g.Row)
		}
		if g.StaleActive != f.EntriesActive || g.StaleInactive != f.EntriesInactive {
			t.Fatalf("%+v: bumped facts %+v", f, g)
		}
		if OutboxOf(g) == OutboxPublished {
			t.Fatalf("%+v: published after the bump", f)
		}
		from := OutboxOf(f)
		restored := from
		if from == OutboxPublished {
			restored = OutboxOf(g)
		}
		decidesTheDerivation(t, f, "restored", OutboxE6RestoreFromSidecar, DecideRestored, restored)
		decidesTheDerivation(t, f, "requeue", OutboxE7RequeueCatalogWins, DecideRequeue, OutboxOf(g))
	}
	// a row never queued: E6 stays, E7 refuses
	none := OutboxFacts{Now: epoch, EntriesActive: true}
	decidesTheDerivation(t, none, "restored", OutboxE6RestoreFromSidecar, DecideRestored, OutboxAbsent)
	decidesTheDerivation(t, none, "requeue", OutboxE7RequeueCatalogWins, DecideRequeue, OutboxAbsent)
}

// decidesTheDerivation holds decide's answer over f to want, the derivation
// computed here: a nil error must give want, and an error is allowed only when
// the cell names no such outcome (ErrTarget, or the cell's refusal when it has
// no outcome at all).
func decidesTheDerivation(t *testing.T, f OutboxFacts, name string, ev OutboxEvent, decide func(OutboxFacts) (OutboxState, error), want OutboxState) {
	t.Helper()
	from := OutboxOf(f)
	got, err := decide(f)
	outs, _ := OutboxTable.Step(from, ev)
	if err == nil {
		if got != want {
			t.Fatalf("%s %+v: %v, want %v", name, f, got, want)
		}
		return
	}
	if names(outs, want) {
		t.Fatalf("%s %+v: %v refused, but the cell names %v", name, f, err, want)
	}
	if (len(outs) == 0 && !Refused(err)) || (len(outs) > 0 && !errors.Is(err, ErrTarget)) {
		t.Fatalf("%s %+v: %v", name, f, err)
	}
}

// No store steps E6 of the removal machine: its state is derived on read. So
// the cell's check is against the derivation: for every row and every change
// of its Repository's reachability, the state read after the change is among
// the outcomes of the cell of the state read before (amendment 493).
func TestRemovalE6IsTheDerivation(t *testing.T) {
	future, past := epoch.Add(time.Minute), epoch.Add(-time.Minute)
	reachability := []string{"active", "offline", "identity_error", "recovery_required", "maintenance"}
	for _, retry := range []time.Time{{}, past, future} {
		rw := &RemovalRow{Path: "a", RetryAfter: retry}
		for _, before := range reachability {
			for _, after := range reachability {
				if before == after {
					continue
				}
				from := RemovalOf(rw, before == "active", epoch)
				to := RemovalOf(rw, after == "active", epoch)
				outs, refusal := RemovalTable.Step(from, RemovalE6RepositoryInactiveOrActive)
				if refusal != nil {
					t.Fatalf("retry %v, %s -> %s: %v refuses: %v", retry, before, after, from, refusal)
				}
				named := false
				for _, o := range outs {
					named = named || o.State == to
				}
				if !named {
					t.Errorf("retry %v, %s -> %s: %v x E6 does not name %v", retry, before, after, from, to)
				}
			}
		}
	}
}

func TestDecideRecord(t *testing.T) {
	// the late record of an older revision is refused wherever a row exists
	for _, from := range []EntryState{EntryCurrent, EntryStale, EntrySkippedNameTooLong, EntrySkippedObstructed} {
		if _, err := DecideRecord(from, "", true, true, EntryCurrent); !Refused(err) {
			t.Errorf("%v: older revision not refused: %v", from, err)
		}
	}
	// the first record has no revision to lose to
	if to, err := DecideRecord(EntryAbsent, "", true, true, EntryCurrent); err != nil || to != EntryCurrent {
		t.Errorf("first insert: %v, %v", to, err)
	}
	// an entry or Asset deleted since the drain read it writes nothing and
	// leaves the record in whatever state it was in
	for _, from := range entryStates {
		for _, skip := range []Skip{"", SkipNameTooLong, SkipPathObstructed} {
			if to, err := DecideRecord(from, skip, false, false, EntryCurrent); err != nil || to != from {
				t.Errorf("deleted, %v skip %q: %v, %v", from, skip, to, err)
			}
		}
	}
	// a written record takes the state it has against the binding
	for _, from := range entryStates {
		for skip, wants := range map[Skip][]EntryState{
			"":                 {EntryCurrent, EntryStale},
			SkipNameTooLong:    {EntrySkippedNameTooLong, EntryStale},
			SkipPathObstructed: {EntrySkippedObstructed, EntryStale},
		} {
			for _, want := range wants {
				if to, err := DecideRecord(from, skip, true, false, want); err != nil || to != want {
					t.Errorf("%v skip %q -> %v: %v, %v", from, skip, want, to, err)
				}
			}
		}
	}
	if _, err := DecideRecord(EntryAbsent, Skip("other"), true, false, EntryCurrent); !errors.Is(err, ErrTarget) {
		t.Errorf("an unknown skip: %v", err)
	}
}

func TestDecideRemoval(t *testing.T) {
	for _, tc := range []struct {
		from             RemovalState
		fenced           bool
		complete, defer_ RemovalState
		completeRefused  bool
		deferRefused     bool
		write            bool
	}{
		{RemovalAbsent, true, RemovalAbsent, RemovalAbsent, true, true, false},
		{RemovalQueued, true, RemovalAbsent, RemovalDeferred, false, false, true},
		{RemovalQueued, false, RemovalQueued, RemovalQueued, false, false, false},
		{RemovalDeferred, true, RemovalAbsent, RemovalDeferred, false, false, true},
		{RemovalDeferred, false, RemovalAbsent, RemovalDeferred, false, false, false},
		{RemovalParked, true, RemovalAbsent, RemovalParked, false, false, true},
		{RemovalParked, false, RemovalParked, RemovalParked, false, false, false},
	} {
		c, cerr := DecideRemovalComplete(tc.from, tc.fenced)
		d, write, derr := DecideRemovalDefer(tc.from, tc.fenced)
		if c != tc.complete || Refused(cerr) != tc.completeRefused || d != tc.defer_ || Refused(derr) != tc.deferRefused || write != tc.write {
			t.Errorf("%v fenced=%v: complete %v %v, defer %v %v write=%v", tc.from, tc.fenced, c, cerr, d, derr, write)
		}
	}
}

// Property: for every random set of facts, the derived state is one the
// machine names, and a row published is never due, deferred or waiting.
func TestOutboxOfIsTotalOverRandomFacts(t *testing.T) {
	r := newRNG(5)
	for i := 0; i < 2000; i++ {
		f := OutboxFacts{Now: epoch, NoEntries: r.n(2) == 0, StaleActive: r.n(2) == 0, StaleInactive: r.n(2) == 0}
		if r.n(6) > 0 {
			rev := int64(1 + r.n(5))
			applied := int64(r.n(int(rev) + 1))
			var retry time.Time
			if r.n(2) == 0 {
				retry = epoch.Add(time.Duration(r.n(3)-1) * time.Minute)
			}
			f.Row = row(rev, applied, retry)
		}
		got := OutboxOf(f)
		known := false
		for _, s := range outboxStates {
			known = known || s == got
		}
		if !known {
			t.Fatalf("%+v: %v", f, got)
		}
		if f.Row != nil && (f.Row.Applied >= f.Row.Revision) != (got == OutboxPublished) {
			t.Fatalf("%+v: %v", f, got)
		}
		if f.Row == nil && got != OutboxAbsent {
			t.Fatalf("%+v: %v", f, got)
		}
	}
}

// The bytes of a sidecar are those of contract/repository-format.md 8.1 and of
// the old writer: field order, two-space indentation, a final newline, tags
// sorted and unique, the time in UTC.
func TestEncodeGolden(t *testing.T) {
	five := 5
	rec := Record{
		Content:   Content{HashAlgorithm: HashAlgorithm, ContentHash: "00ff", Size: 1234},
		Facts:     Facts{Rating: &five, Liked: true, Tags: []string{"b", "a", "b", "ü"}},
		UpdatedAt: time.Date(2026, 3, 4, 5, 6, 7, 123456000, time.FixedZone("x", 3600)),
	}
	got, err := Encode(rec)
	if err != nil {
		t.Fatal(err)
	}
	want := `{
  "format": 1,
  "hash_algorithm": "blake3-v1",
  "content_hash": "00ff",
  "size": 1234,
  "rating": 5,
  "liked": true,
  "tags": [
    "a",
    "b",
    "ü"
  ],
  "updated_at": "2026-03-04T04:06:07.123456Z"
}
`
	if string(got) != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
	empty, err := Encode(Record{Content: rec.Content, UpdatedAt: rec.UpdatedAt})
	if err != nil || !strings.Contains(string(empty), "\"rating\": null,") || !strings.Contains(string(empty), "\"tags\": []") {
		t.Fatalf("%s %v", empty, err)
	}
}
