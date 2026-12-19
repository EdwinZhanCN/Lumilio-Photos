package storage

import (
	"testing"
)

func TestAssessDefaultLocation(t *testing.T) {
	reg := DefaultFacts{Registered: true, RegisteredPath: "/data", RegisteredID: "L1", ConfiguredPath: "/data",
		Access: AccessPresent, RootMarker: MarkerValid, RootID: "L1", RepoMarker: MarkerAbsent}
	with := func(f func(*DefaultFacts)) DefaultFacts { c := reg; f(&c); return c }
	cases := []struct {
		name string
		f    DefaultFacts
		want DefaultStorageState
	}{
		{"ready", reg, DefaultStorageReady},
		{"path not canonical", with(func(f *DefaultFacts) { f.PathErr = true }), DefaultStorageUnavailable},
		{"absent registered", with(func(f *DefaultFacts) { f.Access = AccessAbsent }), DefaultStorageOffline},
		{"absent unregistered", with(func(f *DefaultFacts) { f.Access, f.Registered = AccessAbsent, false }), DefaultStorageUnregistered},
		{"denied", with(func(f *DefaultFacts) { f.Access = AccessDenied }), DefaultStorageUnavailable},
		{"path changed", with(func(f *DefaultFacts) { f.ConfiguredPath = "/other" }), DefaultStoragePathChanged},
		{"repository marker beside valid root", with(func(f *DefaultFacts) { f.RepoMarker = MarkerValid }), DefaultStorageRepositoryMarker},
		{"identity mismatch", with(func(f *DefaultFacts) { f.RootID = "L2" }), DefaultStorageIdentityMismatch},
		{"valid root unregistered", with(func(f *DefaultFacts) { f.Registered = false }), DefaultStorageUnregistered},
		{"no marker registered", with(func(f *DefaultFacts) { f.RootMarker = MarkerAbsent }), DefaultStorageMarkerMissing},
		{"no marker unregistered", with(func(f *DefaultFacts) { f.RootMarker, f.Registered = MarkerAbsent, false }), DefaultStorageUnregistered},
		{"repository marker alone", with(func(f *DefaultFacts) { f.RootMarker, f.RepoMarker = MarkerAbsent, MarkerValid }), DefaultStorageRepositoryMarker},
		{"corrupt", with(func(f *DefaultFacts) { f.RootMarker = MarkerCorrupt }), DefaultStorageMarkerInvalid},
		{"newer", with(func(f *DefaultFacts) { f.RootMarker = MarkerUnsupportedVersion }), DefaultStorageMarkerUnsupported},
		{"unknown marker", with(func(f *DefaultFacts) { f.RootMarker = MarkerUnknown }), DefaultStorageUnavailable},
		{"permission denied marker", with(func(f *DefaultFacts) { f.RootMarker = MarkerPermissionDenied }), DefaultStorageUnavailable},
	}
	for _, c := range cases {
		if got := AssessDefaultLocation(c.f); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
	if !DefaultStorageReady.Usable() || DefaultStorageOffline.Usable() {
		t.Fatal("only ready is usable")
	}
}

// Property: the assessment names every state of its table, and its answer to
// a re-assessment of the same facts is the same (a pure function).
func TestAssessDefaultLocationCoversTheTableStates(t *testing.T) {
	seen := map[DefaultStorageState]bool{}
	for _, reg := range []bool{false, true} {
		for _, acc := range []Access{AccessDenied, AccessPresent, AccessAbsent} {
			for _, perr := range []bool{false, true} {
				for _, moved := range []bool{false, true} {
					for _, root := range []MarkerState{MarkerValid, MarkerAbsent, MarkerCorrupt, MarkerUnsupportedVersion, MarkerUnknown} {
						for _, repo := range []MarkerState{MarkerValid, MarkerAbsent} {
							for _, same := range []bool{false, true} {
								f := DefaultFacts{Registered: reg, RegisteredPath: "/a", ConfiguredPath: "/a", Access: acc, PathErr: perr,
									RootMarker: root, RepoMarker: repo, RegisteredID: "x", RootID: "x"}
								if moved {
									f.ConfiguredPath = "/b"
								}
								if !same {
									f.RootID = "y"
								}
								got := AssessDefaultLocation(f)
								if got != AssessDefaultLocation(f) {
									t.Fatal("not a pure function")
								}
								seen[got] = true
							}
						}
					}
				}
			}
		}
	}
	for _, s := range defaultStorageTableStates {
		if !seen[s] {
			t.Errorf("no facts assess to %s", s)
		}
	}
}

func TestClassifyCandidate(t *testing.T) {
	cases := []struct {
		name string
		f    CandidateFacts
		want Candidate
	}{
		{"not a direct child", CandidateFacts{Unavailable: true, RegisteredAtPath: true}, Candidate{Class: CandidateUnavailable}},
		{"registered beats marker", CandidateFacts{RegisteredAtPath: true, Marker: MarkerStatPresent}, Candidate{Class: CandidateRegisteredRepository}},
		{"invalid marker", CandidateFacts{Marker: MarkerStatPresent}, Candidate{Class: CandidateMarkerInvalid}},
		{"id registered elsewhere", CandidateFacts{Marker: MarkerStatPresent, MarkerValid: true, IDRegistered: true}, Candidate{Class: CandidateIdentityError}},
		{"existing", CandidateFacts{Marker: MarkerStatPresent, MarkerValid: true}, Candidate{Class: CandidateExistingRepository, CanOpen: true}},
		{"marker stat error", CandidateFacts{Marker: MarkerStatError}, Candidate{Class: CandidateUnavailable}},
		{"unreadable dir", CandidateFacts{Marker: MarkerStatAbsent, ReadErr: true}, Candidate{Class: CandidateUnavailable}},
		{"empty writable on linux, not a mount", CandidateFacts{Marker: MarkerStatAbsent, Empty: true, Writable: true, Linux: true}, Candidate{Class: CandidateEmptyWritable}},
		{"empty writable mount point", CandidateFacts{Marker: MarkerStatAbsent, Empty: true, Writable: true, Linux: true, MountPoint: true}, Candidate{Class: CandidateEmptyWritable, CanCreate: true}},
		{"empty writable elsewhere", CandidateFacts{Marker: MarkerStatAbsent, Empty: true, Writable: true}, Candidate{Class: CandidateEmptyWritable, CanCreate: true}},
		{"empty not writable", CandidateFacts{Marker: MarkerStatAbsent, Empty: true}, Candidate{Class: CandidateNonemptyUnmarked}},
		{"not empty", CandidateFacts{Marker: MarkerStatAbsent, Writable: true}, Candidate{Class: CandidateNonemptyUnmarked}},
	}
	for _, c := range cases {
		if got := ClassifyCandidate(c.f); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}

func TestRuntimeStatus(t *testing.T) {
	for _, loc := range []bool{false, true} {
		for _, pri := range []bool{false, true} {
			got := RuntimeStatus(RuntimeFacts{HasDefaultLocation: loc, HasPrimary: pri})
			if loc && pri {
				if got != (RuntimeStatusValue{State: RuntimeActive}) {
					t.Errorf("both anchors: %+v", got)
				}
			} else if got.State != RuntimeDegraded || got.Reason != "storage_recovery_required" {
				t.Errorf("loc=%v pri=%v: %+v", loc, pri, got)
			}
		}
	}
}

func TestCapacity(t *testing.T) {
	const gib = 1 << 30
	if got := CapacitySafetyMargin(1 * gib); got != 512<<20 {
		t.Errorf("small volume margin %d", got)
	}
	if got := CapacitySafetyMargin(100 * gib); got != 5*gib {
		t.Errorf("5%% margin %d", got)
	}
	d := DecideCapacity(PathInfo{Writable: true, CapacityKnown: true, TotalBytes: 100 * gib, AvailableBytes: 5 * gib}, 1)
	if d.Allowed || d.RequiredBytes != 5*gib+1 {
		t.Errorf("one byte short must refuse: %+v", d)
	}
	d = DecideCapacity(PathInfo{Writable: true, CapacityKnown: true, TotalBytes: 100 * gib, AvailableBytes: 5*gib + 1}, 1)
	if !d.Allowed {
		t.Errorf("exact fit must allow: %+v", d)
	}
	if d := DecideCapacity(PathInfo{Writable: true, CapacityKnown: true, TotalBytes: 100 * gib, AvailableBytes: ^uint64(0) - 1}, ^uint64(0)); d.Allowed || d.RequiredBytes != ^uint64(0) {
		t.Errorf("overflow must saturate and refuse: %+v", d)
	}
	if d := DecideCapacity(PathInfo{Writable: false, CapacityKnown: true}, 0); d.Allowed {
		t.Errorf("unwritable allowed: %+v", d)
	}
	if d := DecideCapacity(PathInfo{Writable: true}, 1<<60); !d.Allowed {
		t.Errorf("unknown capacity must allow: %+v", d)
	}
}

func TestDecideCapacityPass(t *testing.T) {
	low := PathInfo{Writable: true, CapacityKnown: true, TotalBytes: 1 << 40, AvailableBytes: 1}
	ok := PathInfo{Writable: true, CapacityKnown: true, TotalBytes: 1 << 40, AvailableBytes: 1 << 39}
	cases := []struct {
		a    ActivityState
		info PathInfo
		want CapacityAction
	}{
		{ActivityIdle, low, CapacityPause},
		{ActivityIdle, ok, CapacityLeave},
		{ActivityIdle, PathInfo{}, CapacityPause}, // not writable
		{ActivityPausedLowSpace, ok, CapacityResume},
		{ActivityPausedLowSpace, low, CapacityLeave},
		{ActivityPausedLowSpace, PathInfo{Writable: true}, CapacityLeave}, // unknown size never resumes
		{ActivityPausedManual, ok, CapacityLeave},
		{ActivityPausedMaintenance, ok, CapacityLeave},
	}
	for _, c := range cases {
		if got := DecideCapacityPass(c.a, c.info); got != c.want {
			t.Errorf("%s %+v: %d, want %d", c.a, c.info, got, c.want)
		}
	}
}

// DecideCapacityShort, checked for every row of repository-activity, every
// reachability and every look: the answer is an outcome of the
// capacity-short cell with no error, or, where the cell only refuses, the
// row's own state and the cell's refusal; idle is paused only when active and
// the look pauses (amendment 487). No pair is exempt.
func TestDecideCapacityShortIsACellOutcome(t *testing.T) {
	looks := []CapacityLook{{}, {PreWrite: true, Writable: true}, {PreWrite: true}}
	reaches := []ReachState{ReachActive, ReachOffline, ReachIdentityError, ReachRecoveryRequired, ReachMaintenance}
	for _, a := range activityTableStates {
		for _, r := range reaches {
			for _, look := range looks {
				got, derr := DecideCapacityShort(a, r, look)
				want := a
				if a == ActivityIdle && r == ReachActive && (!look.PreWrite || look.Writable) {
					want = ActivityPausedLowSpace
				}
				if got != want {
					t.Errorf("%s %s %+v: %s, want %s", a, r, look, got, want)
				}
				refused := a == ActivityPausedMaintenance || a == ActivityPausedManual
				if refused != (derr != nil) || (derr != nil && !Refused(derr)) {
					t.Errorf("%s %s %+v: error %v, want a refusal: %v", a, r, look, derr, refused)
				}
				err := Take(ActivityTable, a, ActivityOnCapacityShort, got)
				if refused != (err != nil) {
					t.Errorf("%s %s %+v: the cell takes %s: %v, want refused: %v", a, r, look, got, err, refused)
				}
			}
		}
	}
}

func TestActivityColumnsRoundTrip(t *testing.T) {
	for _, s := range activityTableStates {
		a, r := s.Columns()
		back, err := ActivityOf(a, r)
		if err != nil || back != s {
			t.Errorf("%s -> (%q,%q) -> %s, %v", s, a, r, back, err)
		}
	}
	if s, _ := ActivityOf("paused", "weird"); s != ActivityPausedManual {
		t.Errorf("an unknown pause reason reads as manual, got %s", s)
	}
	if _, err := ActivityOf("sleeping", ""); err == nil {
		t.Error("unknown activity accepted")
	}
}

// The outcomes amendment 487 adds to default-storage-state: each is what the
// assessment answers for the facts before and after the event, and the table
// names it.
func TestAssessDefaultLocationNewOutcomesAreTableCells(t *testing.T) {
	reg := DefaultFacts{Registered: true, RegisteredPath: "/data", RegisteredID: "L1", ConfiguredPath: "/data",
		Access: AccessPresent, RootMarker: MarkerValid, RootID: "L1", RepoMarker: MarkerAbsent}
	with := func(base DefaultFacts, f func(*DefaultFacts)) DefaultFacts { c := base; f(&c); return c }
	repoMarker := with(reg, func(f *DefaultFacts) { f.RootMarker, f.RepoMarker = MarkerAbsent, MarkerValid })
	missing := with(reg, func(f *DefaultFacts) { f.RootMarker = MarkerAbsent })
	mismatch := with(reg, func(f *DefaultFacts) { f.RootID = "L2" })
	offline := with(reg, func(f *DefaultFacts) { f.Access = AccessAbsent })
	moveTo := func(access Access, pathErr bool) func(*DefaultFacts) {
		return func(f *DefaultFacts) { f.ConfiguredPath, f.Access, f.PathErr = "/other", access, pathErr }
	}
	type step struct {
		name   string
		before DefaultFacts
		ev     DefaultStorageEvent
		after  func(*DefaultFacts)
		want   DefaultStorageState
	}
	cases := []step{
		{"repository marker with a matching root marker", repoMarker, DefaultStorageOnMarkerValidMatching,
			func(f *DefaultFacts) { f.RootMarker, f.RootID = MarkerValid, f.RegisteredID }, DefaultStorageRepositoryMarker},
	}
	for _, from := range []struct {
		name string
		f    DefaultFacts
	}{{"ready", reg}, {"marker_missing", missing}, {"identity_mismatch", mismatch}, {"offline", offline}} {
		cases = append(cases,
			step{from.name + ": new path absent", from.f, DefaultStorageOnConfiguredPathChanges, moveTo(AccessAbsent, false), DefaultStorageOffline},
			step{from.name + ": new path unreadable", from.f, DefaultStorageOnConfiguredPathChanges, moveTo(AccessDenied, false), DefaultStorageUnavailable},
			step{from.name + ": new path not canonical", from.f, DefaultStorageOnConfiguredPathChanges, moveTo(AccessPresent, true), DefaultStorageUnavailable},
		)
	}
	for _, c := range cases {
		from := AssessDefaultLocation(c.before)
		got := AssessDefaultLocation(with(c.before, c.after))
		if got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
		if err := Take(DefaultStorageTable, from, c.ev, got); err != nil {
			t.Errorf("%s: %s --%s--> %s is not in the table: %v", c.name, from, c.ev, got, err)
		}
	}
}

// The outcomes amendment 487 adds to repository-candidate-class.
func TestClassifyCandidateNewOutcomesAreTableCells(t *testing.T) {
	existing := CandidateFacts{Marker: MarkerStatPresent, MarkerValid: true}
	identity := CandidateFacts{Marker: MarkerStatPresent, MarkerValid: true, IDRegistered: true}
	invalid := CandidateFacts{Marker: MarkerStatPresent}
	notLoadable := func(f CandidateFacts) CandidateFacts { f.MarkerValid = false; return f }
	statError := func(f CandidateFacts) CandidateFacts { f.Marker = MarkerStatError; return f }
	cases := []struct {
		name          string
		before, after CandidateFacts
		ev            CandidateEvent
		want          CandidateClass
	}{
		{"existing: marker stat'ed but not loadable", existing, notLoadable(existing), CandidateOnUnreadable, CandidateMarkerInvalid},
		{"existing: marker stat error", existing, statError(existing), CandidateOnUnreadable, CandidateUnavailable},
		{"identity_error: marker stat'ed but not loadable", identity, notLoadable(identity), CandidateOnUnreadable, CandidateMarkerInvalid},
		{"identity_error: marker stat error", identity, statError(identity), CandidateOnUnreadable, CandidateUnavailable},
		{"marker_invalid: still not loadable", invalid, notLoadable(invalid), CandidateOnUnreadable, CandidateMarkerInvalid},
		{"marker_invalid: marker stat error", invalid, statError(invalid), CandidateOnUnreadable, CandidateUnavailable},
		{"nonempty_unmarked: empties but not writable", CandidateFacts{Marker: MarkerStatAbsent},
			CandidateFacts{Marker: MarkerStatAbsent, Empty: true}, CandidateOnDirectoryEmpties, CandidateNonemptyUnmarked},
		{"nonempty_unmarked: empties writable", CandidateFacts{Marker: MarkerStatAbsent, Writable: true},
			CandidateFacts{Marker: MarkerStatAbsent, Empty: true, Writable: true}, CandidateOnDirectoryEmpties, CandidateEmptyWritable},
	}
	for _, c := range cases {
		from, got := ClassifyCandidate(c.before).Class, ClassifyCandidate(c.after).Class
		if got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
		if err := Take(CandidateTable, from, c.ev, got); err != nil {
			t.Errorf("%s: %s --%s--> %s is not in the table: %v", c.name, from, c.ev, got, err)
		}
	}
}
