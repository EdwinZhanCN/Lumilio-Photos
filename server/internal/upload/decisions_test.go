package upload

import (
	"errors"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"lumilio.dev/server/internal/kernel/table"
)

var req = SessionRequest{Repository: "r1", User: "7", Filename: `C:\photos\a.jpg`, TotalSize: 100, TotalChunks: 4}

func manifest(status string) *ManifestFacts {
	return &ManifestFacts{Repository: "r1", User: "7", Filename: "a.jpg", TotalSize: 100, TotalChunks: 4, Status: status}
}

// implicitReq is the request of an implicit create: a single part, total size
// 0 and one chunk (legacy: service.go:531).
var implicitReq = SessionRequest{Repository: "r1", User: "7", Filename: "b.jpg", TotalSize: 0, TotalChunks: 1}

func implicitManifest(status string) *ManifestFacts {
	return &ManifestFacts{Repository: "r1", User: "7", Filename: "b.jpg", TotalSize: 0, TotalChunks: 1, Status: status}
}

func TestPortableFilename(t *testing.T) {
	for in, want := range map[string]string{`C:\photos\a.jpg`: "a.jpg", "a/b/c.png": "c.png", "x.jpg": "x.jpg", "": "."} {
		if got := PortableFilename(in); got != want {
			t.Errorf("PortableFilename(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDecideResumeCells(t *testing.T) {
	other := *manifest("uploading")
	other.TotalSize = 99
	cases := []struct {
		name string
		f    ResumeFacts
		want Resume
		err  error
	}{
		{"no session, no manifest", ResumeFacts{State: SessionNone, Request: req}, Resume{ResumeFresh, SessionPending}, nil},
		{"restore pending", ResumeFacts{State: SessionNone, Request: req, Manifest: manifest("pending")}, Resume{ResumeRestore, SessionPending}, nil},
		{"restore uploading", ResumeFacts{State: SessionNone, Request: req, Manifest: manifest("uploading")}, Resume{ResumeRestore, SessionUploading}, nil},
		{"merging manifest restores uploading (amendment 112)", ResumeFacts{State: SessionNone, Request: req, Manifest: manifest("merging")}, Resume{ResumeRestore, SessionUploading}, nil},
		{"manifest of another size is not restored", ResumeFacts{State: SessionNone, Request: req, Manifest: &other}, Resume{ResumeFresh, SessionPending}, nil},
		{"implicit create restores uploading (amendment 501)", ResumeFacts{State: SessionNone, Request: implicitReq, Manifest: implicitManifest("uploading"), Implicit: true}, Resume{ResumeRestore, SessionUploading}, nil},
		{"implicit create restores pending (amendment 501)", ResumeFacts{State: SessionNone, Request: implicitReq, Manifest: implicitManifest("pending"), Implicit: true}, Resume{ResumeRestore, SessionPending}, nil},
		{"implicit create of a chunked session's manifest is fresh", ResumeFacts{State: SessionNone, Request: implicitReq, Manifest: manifest("uploading"), Implicit: true}, Resume{ResumeFresh, SessionPending}, nil},
		{"implicit create without a manifest is fresh", ResumeFacts{State: SessionNone, Request: implicitReq, Implicit: true}, Resume{ResumeFresh, SessionPending}, nil},
		{"implicit create of an ended id is fresh", ResumeFacts{State: SessionEnded, Request: implicitReq, Manifest: implicitManifest("uploading"), Implicit: true}, Resume{ResumeFresh, SessionPending}, nil},
		{"ended is never restored (amendment 113)", ResumeFacts{State: SessionEnded, Request: req, Manifest: manifest("uploading")}, Resume{ResumeFresh, SessionPending}, nil},
		{"live pending is replaced, never restored over", ResumeFacts{State: SessionPending, Request: req, Manifest: manifest("uploading")}, Resume{ResumeFresh, SessionPending}, nil},
		{"live uploading is returned", ResumeFacts{State: SessionUploading, Request: req, Manifest: manifest("pending")}, Resume{ResumeLive, SessionUploading}, nil},
		{"live merging is returned", ResumeFacts{State: SessionMerging, Request: req}, Resume{ResumeLive, SessionMerging}, nil},
		{"claimed none is busy", ResumeFacts{State: SessionNone, Request: req, Claimed: true}, Resume{}, ErrBusy},
		{"claimed ended is busy", ResumeFacts{State: SessionEnded, Request: req, Claimed: true}, Resume{}, ErrBusy},
		{"claimed implicit is busy", ResumeFacts{State: SessionNone, Request: req, Claimed: true, Implicit: true}, Resume{}, ErrBusy},
	}
	for _, c := range cases {
		got, err := DecideResume(c.f)
		if c.err != nil {
			if !errors.Is(err, c.err) || !Refused(err) {
				t.Errorf("%s: err = %v, want %v with the table's refusal", c.name, err, c.err)
			}
			continue
		}
		if err != nil || got != c.want {
			t.Errorf("%s: got %+v, %v; want %+v", c.name, got, err, c.want)
		}
	}
	// implicit-create over a live session refuses (not applicable).
	for _, s := range []SessionState{SessionPending, SessionUploading, SessionMerging} {
		if _, err := DecideResume(ResumeFacts{State: s, Request: req, Implicit: true}); !Refused(err) {
			t.Errorf("implicit-create in %v: %v, want a refusal", s, err)
		}
	}
}

// Property: whatever the facts, DecideResume either errs or returns a state
// its cell names, and a restore happens only for an id neither live nor ended
// and never when claimed.
func TestDecideResumeProperty(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 1))
	states := SessionTable.States()
	statuses := []string{"pending", "uploading", "merging", "failed", ""}
	for i := 0; i < 5000; i++ {
		f := ResumeFacts{State: states[rng.IntN(len(states))], Request: req, Claimed: rng.IntN(2) == 0, Implicit: rng.IntN(2) == 0}
		if f.Implicit && rng.IntN(2) == 0 {
			f.Request = implicitReq
		}
		if rng.IntN(3) > 0 {
			m := manifest(statuses[rng.IntN(len(statuses))])
			if rng.IntN(2) == 0 {
				m = implicitManifest(statuses[rng.IntN(len(statuses))])
			}
			if rng.IntN(3) == 0 {
				m.TotalChunks++
			}
			f.Manifest = m
		}
		got, err := DecideResume(f)
		if err != nil {
			continue
		}
		ev := SessionOnCreateOrResume
		if f.Implicit {
			ev = SessionOnImplicitCreate
		}
		if Take(SessionTable, f.State, ev, got.State) != nil {
			t.Fatalf("%+v: state %v is not a cell outcome", f, got.State)
		}
		if got.Kind == ResumeRestore && (f.State != SessionNone || f.Claimed || f.Manifest == nil || !f.Manifest.Matches(f.Request)) {
			t.Fatalf("%+v: restored", f)
		}
		// A matching manifest of an id neither live nor ended is always restored,
		// by either event (amendments 113, 501).
		if got.Kind != ResumeRestore && f.State == SessionNone && f.Manifest != nil && f.Manifest.Matches(f.Request) {
			t.Fatalf("%+v: a matching manifest was not restored (%+v)", f, got)
		}
		if got.Kind == ResumeRestore && got.State != f.Manifest.RestoredState() {
			t.Fatalf("%+v: restored as %v, the manifest reads %v", f, got.State, f.Manifest.RestoredState())
		}
		if f.Claimed && (f.State == SessionNone || f.State == SessionEnded) {
			t.Fatalf("%+v: a claimed id was accepted", f)
		}
	}
}

func TestExpireAfter(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	// Only a session idle for longer than the timeout takes the event.
	for _, c := range []struct {
		idle time.Duration
		want bool
	}{
		{SessionIdleTimeout + time.Second, true},
		{SessionIdleTimeout, false}, // not longer than
		{time.Minute, false},
		{24 * time.Hour, true},
	} {
		if got := Idle(now.Add(-c.idle), now); got != c.want {
			t.Errorf("Idle(%v) = %v, want %v", c.idle, got, c.want)
		}
	}
	// Every state takes expire through its cell, no pair exempt: pending and
	// uploading end, merging is skipped (stays merging), and the pseudo-states
	// stay; the answer is a cell outcome.
	want := map[SessionState]SessionState{
		SessionNone: SessionNone, SessionPending: SessionEnded, SessionUploading: SessionEnded,
		SessionMerging: SessionMerging, SessionEnded: SessionEnded,
	}
	for _, s := range sessionStates {
		got, err := ExpireAfter(s)
		if err != nil || got != want[s] {
			t.Errorf("ExpireAfter(%v) = %v, %v; want %v", s, got, err, want[s])
		}
		if err := Take(SessionTable, s, SessionOnExpire, got); err != nil {
			t.Errorf("ExpireAfter(%v) -> %v is not a cell outcome: %v", s, got, err)
		}
	}
}

func TestSweep(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	old := now.Add(-StagingMaxAge - time.Second)
	if !SweepMayRemove(SweepFacts{Newest: old, Now: now}) {
		t.Error("an idle, unowned directory is removable")
	}
	for name, f := range map[string]SweepFacts{
		"live":    {Live: true, Newest: old, Now: now},
		"pending": {Pending: true, Newest: old, Now: now},
		"claimed": {Claimed: true, Newest: old, Now: now},
		"young":   {Newest: now.Add(-StagingMaxAge), Now: now},
	} {
		if SweepMayRemove(f) {
			t.Errorf("%s directory is removable", name)
		}
	}
	for _, c := range []struct {
		s       SessionState
		removed bool
		want    SessionState
	}{
		{SessionNone, true, SessionEnded}, {SessionNone, false, SessionNone},
		{SessionPending, true, SessionPending}, {SessionEnded, true, SessionEnded}, {SessionMerging, false, SessionMerging},
	} {
		got, err := SweepResult(c.s, c.removed)
		if err != nil || got != c.want {
			t.Errorf("SweepResult(%v, %v) = %v, %v", c.s, c.removed, got, err)
		}
		if err := Take(SessionTable, c.s, SessionOnStagingSweep, got); err != nil {
			t.Errorf("SweepResult(%v, %v) = %v is not a cell outcome: %v", c.s, c.removed, got, err)
		}
	}
}

func TestMergeEventAndAfter(t *testing.T) {
	if MergeEvent(true, false) != SessionOnMergeOk || MergeEvent(false, true) != SessionOnMergeBusy || MergeEvent(false, false) != SessionOnMergeFailed {
		t.Error("MergeEvent")
	}
	if to, err := SessionAfter(SessionMerging, SessionOnMergeBusy); err != nil || to != SessionUploading {
		t.Errorf("merging x merge-busy = %v, %v (INV-13: the session is kept)", to, err)
	}
	if to, err := SessionAfter(SessionMerging, SessionOnMergeOk); err != nil || to != SessionEnded {
		t.Errorf("merging x merge-ok = %v, %v", to, err)
	}
	if _, err := SessionAfter(SessionPending, SessionOnMergeOk); !Refused(err) {
		t.Errorf("pending x merge-ok = %v, want a refusal", err)
	}
	if _, err := SessionAfter(SessionNone, SessionOnCreateOrResume); !errors.Is(err, ErrTarget) {
		t.Errorf("a cell of several outcomes: %v", err)
	}
}

func TestKeptChunks(t *testing.T) {
	sizes := ChunkSizes{0: 10, 1: 10, 2: 5, 3: 7}
	disk := map[int]int64{0: 10, 1: 9, 2: 5} // 1 truncated, 3 missing
	kept, bytes, err := KeptChunks([]int{2, 0, 1, 3, 2, -1}, sizes, func(i int) (int64, bool) { s, ok := disk[i]; return s, ok })
	if err != nil || !slices.Equal(kept, []int{0, 2}) || bytes != 15 {
		t.Errorf("kept %v, %d bytes, %v", kept, bytes, err)
	}
	kept, bytes, err = KeptChunks(nil, nil, nil)
	if err != nil || kept != nil || bytes != 0 {
		t.Errorf("no chunks: %v %d %v", kept, bytes, err)
	}
}

// upload-chunk crash-restart, cell by cell (amendment 501): a recorded index
// is staged-recorded when kept and absent when dropped; absent and removed
// stay; no state becomes staged-recorded that was not recorded.
func TestChunkAfterRestart(t *testing.T) {
	for _, c := range []struct {
		from ChunkState
		kept bool
		want ChunkState
		err  bool
	}{
		{ChunkStagedRecorded, true, ChunkStagedRecorded, false},
		{ChunkStagedRecorded, false, ChunkAbsent, false},
		{ChunkRegisteredForMerge, true, ChunkStagedRecorded, false},
		{ChunkRegisteredForMerge, false, ChunkAbsent, false},
		{ChunkMerged, true, ChunkStagedRecorded, false},
		{ChunkMerged, false, ChunkAbsent, false},
		{ChunkAbsent, false, ChunkAbsent, false},
		{ChunkAbsent, true, ChunkAbsent, true},
		{ChunkRemoved, true, ChunkRemoved, true},
		{ChunkRemoved, false, ChunkRemoved, true},
	} {
		got, err := ChunkAfterRestart(c.from, c.kept)
		if c.err {
			if !errors.Is(err, ErrTarget) {
				t.Errorf("%v kept=%v: %v, %v; want ErrTarget", c.from, c.kept, got, err)
			}
			continue
		}
		if err != nil || got != c.want {
			t.Errorf("%v kept=%v: %v, %v; want %v", c.from, c.kept, got, err, c.want)
		}
	}
	// KeptChunks keeps exactly the indexes whose restart step is staged-recorded.
	sizes := ChunkSizes{0: 4, 1: 4}
	kept, _, err := KeptChunks([]int{0, 1}, sizes, func(i int) (int64, bool) { return 4, i == 0 })
	if err != nil || !slices.Equal(kept, []int{0}) {
		t.Errorf("kept %v, %v", kept, err)
	}
}

func TestHasAllChunks(t *testing.T) {
	for _, c := range []struct {
		reg   []int
		total int
		want  bool
	}{
		{[]int{0, 1, 2}, 3, true}, {[]int{2, 0, 1}, 3, true}, {[]int{0, 1}, 3, false}, {[]int{0, 1, 1}, 3, false},
		{[]int{0, 1, 3}, 3, false}, {nil, 0, false}, {[]int{-1, 0, 1}, 3, false}, {[]int{0}, 1, true},
	} {
		if got := HasAllChunks(c.reg, c.total); got != c.want {
			t.Errorf("HasAllChunks(%v, %d) = %v", c.reg, c.total, got)
		}
	}
	// Property: a permutation of 0..n-1 is complete; dropping or repeating one is not.
	rng := rand.New(rand.NewPCG(2, 2))
	for i := 0; i < 500; i++ {
		n := 1 + rng.IntN(12)
		p := rng.Perm(n)
		if !HasAllChunks(p, n) {
			t.Fatalf("permutation %v of %d", p, n)
		}
		if HasAllChunks(p[1:], n) || (n > 1 && HasAllChunks(append(slices.Clone(p[1:]), p[1]), n)) {
			t.Fatalf("incomplete %v of %d accepted", p, n)
		}
	}
}

func TestDecideReceive(t *testing.T) {
	if to, ev, err := DecideReceive(ChunkAbsent, false); err != nil || to != ChunkStagedRecorded || ev != ChunkOnReceive {
		t.Errorf("absent: %v %v %v", to, ev, err)
	}
	if _, _, err := DecideReceive(ChunkAbsent, true); !errors.Is(err, ErrChunkClaimed) || !Refused(err) {
		t.Errorf("claimed: %v", err)
	}
	for _, s := range []ChunkState{ChunkStagedRecorded, ChunkRegisteredForMerge} {
		if to, ev, err := DecideReceive(s, false); err != nil || to != s || ev != ChunkOnReceiveDuplicate {
			t.Errorf("%v: %v %v %v", s, to, ev, err)
		}
	}
	for _, s := range []ChunkState{ChunkMerged, ChunkRemoved} {
		if _, _, err := DecideReceive(s, false); !Refused(err) {
			t.Errorf("%v: %v, want a refusal", s, err)
		}
	}
}

func TestStagingVerdictAndPending(t *testing.T) {
	for _, code := range FailureCodes {
		want := StagingOnQuarantine
		if code != FailUnsupportedMedia {
			if VerdictFor(code, true) != StagingOnComplete {
				t.Errorf("%s with a recorded entry is not complete", code)
			}
		}
		if VerdictFor(code, false) != want {
			t.Errorf("%s without an entry is not quarantine", code)
		}
		if !ValidFailureCode(code) {
			t.Errorf("%s invalid", code)
		}
	}
	if VerdictFor(FailUnsupportedMedia, true) != StagingOnQuarantine {
		t.Error("unsupported_media is quarantined whatever the Repository holds")
	}
	if ValidFailureCode("nope") {
		t.Error("an unknown code is valid")
	}
	pending := map[StagingState]bool{StagingPrepared: true, StagingCommitting: true, StagingCommitted: true}
	for _, s := range StagingTable.States() {
		if s.Pending() != pending[s] {
			t.Errorf("%v.Pending() = %v", s, s.Pending())
		}
		// Terminal: the only events a terminal state takes are idempotent or none.
		if s.Terminal() {
			for _, ev := range StagingTable.Events() {
				outs, _ := StagingTable.Step(s, ev)
				for _, o := range outs {
					if o.Kind == table.To && o.State != s && ev != StagingOnRepositoryDeleted {
						t.Errorf("terminal %v x %v leaves to %v", s, ev, o.State)
					}
				}
			}
		}
	}
	// amendment 102: the move failure code.
	for _, c := range []struct {
		src, tgt, same bool
		code           string
		finished       bool
	}{
		{true, true, true, "", true}, {false, true, true, "", true}, {true, true, false, FailTargetConflict, false},
		{false, true, false, FailTargetConflict, false}, {false, false, false, FailSourceMissing, false},
		{true, false, false, FailStagingCommitFailed, false},
	} {
		code, fin := MoveFailureCode(c.src, c.tgt, c.same)
		if code != c.code || fin != c.finished {
			t.Errorf("MoveFailureCode(%v,%v,%v) = %q, %v", c.src, c.tgt, c.same, code, fin)
		}
	}
}

// The batch metadata guard (amendment 521), cell by cell: every state of the
// table with a matching and with a mismatching part. A live session refuses a
// mismatch with ErrMetadataMismatch and the cell's refusal; (no session) and
// (ended) answer the cell's not-applicable refusal alone, whatever the part.
func TestDecideMetadataCells(t *testing.T) {
	session := SessionMeta{Repository: "r1", User: "7", Filename: "a.jpg", TotalChunks: 4}
	match := SessionMeta{Repository: "r1", User: "7", Filename: `C:\photos\a.jpg`, TotalChunks: 4}
	other := match
	other.TotalChunks = 3
	type want uint8
	const (
		pass      want = iota + 1 // no event: nil
		guard                     // ErrMetadataMismatch with the cell's refusal
		notApplic                 // the cell's refusal alone
	)
	cases := []struct {
		s    SessionState
		part SessionMeta
		want want
	}{
		{SessionNone, match, notApplic}, {SessionNone, other, notApplic},
		{SessionPending, match, pass}, {SessionPending, other, guard},
		{SessionUploading, match, pass}, {SessionUploading, other, guard},
		{SessionMerging, match, pass}, {SessionMerging, other, guard},
		{SessionEnded, match, notApplic}, {SessionEnded, other, notApplic},
	}
	seen := map[SessionState]int{}
	for _, c := range cases {
		seen[c.s]++
		err := DecideMetadata(MetadataFacts{State: c.s, Session: session, Part: c.part})
		var r *table.Refusal
		switch c.want {
		case pass:
			if err != nil {
				t.Errorf("%v, matching part: %v, want nil", c.s, err)
			}
		case guard:
			if !errors.Is(err, ErrMetadataMismatch) || !errors.As(err, &r) ||
				r.State != string(c.s) || r.Event != string(SessionOnMetadataMismatch) || r.Reason != metadataMismatchReason {
				t.Errorf("%v, mismatching part: %v, want ErrMetadataMismatch with the cell's refusal", c.s, err)
			}
		case notApplic:
			if errors.Is(err, ErrMetadataMismatch) || !errors.As(err, &r) ||
				r.State != string(c.s) || r.Event != string(SessionOnMetadataMismatch) || r.Reason != "not-applicable" {
				t.Errorf("%v: %v, want the cell's not-applicable refusal alone", c.s, err)
			}
		}
	}
	// Every state of the table is a row of the cases, twice.
	for _, s := range SessionTable.States() {
		if seen[s] != 2 {
			t.Errorf("state %v has %d cases, want 2", s, seen[s])
		}
	}
	if err := DecideMetadata(MetadataFacts{State: "bogus", Session: session, Part: match}); !errors.Is(err, ErrInvalid) {
		t.Errorf("a state outside the table: %v, want ErrInvalid", err)
	}
}

// Each of the four facts the guard compares is enough for a mismatch on its
// own, and the part's filename is compared portable (legacy: service.go:534).
func TestDecideMetadataFields(t *testing.T) {
	session := SessionMeta{Repository: "r1", User: "7", Filename: "a.jpg", TotalChunks: 4}
	base := SessionMeta{Repository: "r1", User: "7", Filename: "dir/a.jpg", TotalChunks: 4}
	for name, edit := range map[string]func(*SessionMeta){
		"repository": func(m *SessionMeta) { m.Repository = "r2" },
		"user":       func(m *SessionMeta) { m.User = "8" },
		"chunks":     func(m *SessionMeta) { m.TotalChunks = 1 },
		"filename":   func(m *SessionMeta) { m.Filename = `C:\photos\b.jpg` },
	} {
		part := base
		edit(&part)
		for _, s := range []SessionState{SessionPending, SessionUploading, SessionMerging} {
			if err := DecideMetadata(MetadataFacts{State: s, Session: session, Part: part}); !errors.Is(err, ErrMetadataMismatch) {
				t.Errorf("%s differs in %v: %v, want ErrMetadataMismatch", name, s, err)
			}
			if err := DecideMetadata(MetadataFacts{State: s, Session: session, Part: base}); err != nil {
				t.Errorf("%s: the base part in %v: %v, want nil", name, s, err)
			}
		}
	}
}
