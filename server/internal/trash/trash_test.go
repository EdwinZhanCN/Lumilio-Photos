package trash

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
)

var t0 = time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)

func seqIDs(start uint64) func() id.ID {
	n := start
	return func() id.ID { n++; return id.Nth(n) }
}

func entry(n uint64, asst uint64, state asset.EntryState, repo uint64, path string) EntryFacts {
	return EntryFacts{
		Entry: id.Nth(n), Repository: id.Nth(repo), Asset: id.Nth(asst), Content: id.Nth(n + 5000),
		Path: path, Size: 10, MtimeNS: 20, State: state,
	}
}

// Invariant (INV-26): DecideDelete returns a whole plan or one refusal, never
// part of one. Over random selections every present file is exactly one move
// with its own trash id, and a refusal is the first Asset in order that cannot
// be moved.
func TestDecideDeleteIsWholeOrNothing(t *testing.T) {
	rng := rand.New(rand.NewPCG(7, 11))
	states := []asset.EntryState{asset.EntryPresent, asset.EntryPresent, asset.EntryTrashed, asset.EntryMissing, asset.EntryUnsupported, asset.EntryPendingHash}
	for round := range 300 {
		var f DeleteFacts
		f.NewID = seqIDs(100000)
		f.DeletedAt = t0
		next := uint64(1)
		for a := range rng.IntN(5) + 1 {
			af := AssetFacts{Asset: id.Nth(uint64(900 + a))}
			for range rng.IntN(4) {
				next++
				af.Entries = append(af.Entries, entry(next, uint64(900+a), states[rng.IntN(len(states))], uint64(rng.IntN(3)+1), fmt.Sprintf("d/f%d.jpg", next)))
			}
			f.Assets = append(f.Assets, af)
		}
		plan, err := DecideDelete(f)
		// The refusal the first impossible Asset gives, by the rules of the legacy loop.
		var want *Rejection
	outer:
		for _, a := range f.Assets {
			present, trashed := 0, 0
			for _, e := range a.Entries {
				switch e.State {
				case asset.EntryPendingHash:
					want = &Rejection{Reason: ReasonFileChanged, Asset: a.Asset}
					break outer
				case asset.EntryPresent:
					present++
				case asset.EntryTrashed:
					trashed++
				case asset.EntryNone, asset.EntryMissing, asset.EntryUnsupported, asset.EntryGone:
				}
			}
			if present == 0 && trashed == 0 {
				want = &Rejection{Reason: ReasonAssetMissing, Asset: a.Asset}
				break
			}
		}
		if want != nil {
			var got *Rejection
			if !errors.As(err, &got) || !errors.Is(err, ErrRejected) || got.Reason != want.Reason || got.Asset != want.Asset {
				t.Fatalf("round %d: want rejection %+v, got %v", round, want, err)
			}
			if !plan.Empty() || plan.AssetIDs != nil || plan.Keys != nil {
				t.Fatalf("round %d: a refusal came with a plan %+v", round, plan)
			}
			continue
		}
		if err != nil {
			t.Fatalf("round %d: %v", round, err)
		}
		presentEntries := map[id.ID]bool{}
		for _, a := range f.Assets {
			for _, e := range a.Entries {
				if e.State == asset.EntryPresent {
					presentEntries[e.Entry] = true
				}
			}
		}
		if len(plan.Moves) != len(presentEntries) || len(plan.Keys) != 2*len(plan.Moves) {
			t.Fatalf("round %d: %d moves and %d keys for %d present files", round, len(plan.Moves), len(plan.Keys), len(presentEntries))
		}
		trashIDs := map[id.ID]bool{}
		for _, m := range plan.Moves {
			if !presentEntries[m.EntryID] || trashIDs[m.TrashID] || m.TrashID.IsZero() {
				t.Fatalf("round %d: move %+v is not a distinct present file", round, m)
			}
			trashIDs[m.TrashID] = true
		}
		if !slices.IsSortedFunc(plan.Repositories, func(a, b id.ID) int { return strings.Compare(a.String(), b.String()) }) {
			t.Fatalf("round %d: repositories not ordered %v", round, plan.Repositories)
		}
		for _, a := range plan.AssetIDs {
			found := false
			for _, m := range plan.Moves {
				found = found || m.AssetID == a
			}
			if !found {
				t.Fatalf("round %d: Asset %s is in the plan with no move", round, a)
			}
		}
	}
}

func TestDecideDeleteCases(t *testing.T) {
	asst := id.Nth(900)
	trashedOnly := DeleteFacts{NewID: seqIDs(1), Assets: []AssetFacts{{Asset: asst, Entries: []EntryFacts{entry(1, 900, asset.EntryTrashed, 1, "a.jpg")}}}}
	plan, err := DecideDelete(trashedOnly)
	if err != nil || !plan.Empty() || len(plan.AssetIDs) != 0 {
		t.Fatalf("an Asset already in the trash changes nothing: %+v, %v", plan, err)
	}
	if _, err := DecideDelete(DeleteFacts{}); err == nil {
		t.Fatal("no source of trash ids is a defect")
	}
	var rej *Rejection
	pending := DeleteFacts{NewID: seqIDs(1), Assets: []AssetFacts{{Asset: asst, Entries: []EntryFacts{
		entry(1, 900, asset.EntryPresent, 1, "a.jpg"), entry(2, 900, asset.EntryPendingHash, 2, "b.jpg")}}}}
	_, err = DecideDelete(pending)
	if !errors.As(err, &rej) || rej.Reason != ReasonFileChanged || rej.Path != "b.jpg" || rej.Repository != id.Nth(2) {
		t.Fatalf("a pending_hash file is a changed file: %v", err)
	}
	if got := rej.Actions(); len(got) != 1 || got[0] != "rescan" {
		t.Errorf("actions of file_changed: %v", got)
	}
	if got := (&Rejection{Reason: ReasonRepositoryOffline}).Actions(); len(got) != 1 || got[0] != "reconnect" {
		t.Errorf("actions of repository_offline: %v", got)
	}
	if got := (&Rejection{Reason: ReasonMoveFailed}).Actions(); got == nil || len(got) != 0 {
		t.Errorf("actions of move_failed must be an empty list: %#v", got)
	}
	missing := DeleteFacts{NewID: seqIDs(1), Assets: []AssetFacts{{Asset: asst, Entries: []EntryFacts{entry(1, 900, asset.EntryMissing, 1, "a.jpg")}}}}
	if _, err := DecideDelete(missing); !errors.As(err, &rej) || rej.Reason != ReasonAssetMissing {
		t.Fatalf("an Asset with no file to move: %v", err)
	}
	if !strings.Contains(rej.Error(), "asset_missing") || !errors.Is(rej, ErrRejected) {
		t.Errorf("rejection text %q", rej.Error())
	}
}

func TestPayloadAndMoveNames(t *testing.T) {
	p := DeletePlan{AssetIDs: []id.ID{id.Nth(1)}, DeletedAt: t0, Moves: []TrashMove{{Path: "a/b/c.jpg"}}}
	pl := p.Payload()
	if pl.DeletedAt != t0 || len(pl.Moves) != 1 || pl.Moves[0].Name() != "c.jpg" {
		t.Fatalf("payload %+v", pl)
	}
	if (RestoreMove{OriginalPath: "x/y.png", RestoredPath: "x/y.png"}).Renamed() || !(RestoreMove{OriginalPath: "x/y.png", RestoredPath: "x/y (restored).png"}).Renamed() {
		t.Fatal("Renamed compares the two paths")
	}
	if (RestoreMove{OriginalPath: "x/y.png"}).Name() != "y.png" {
		t.Fatal("name is the base of the original path")
	}
}

func TestSameTupleAndDecideStat(t *testing.T) {
	c1, c2 := int64(5), int64(6)
	f1, f2 := "dev:1", "dev:2"
	base := asset.Stat{Size: 10, MtimeNS: 20}
	cases := []struct {
		name         string
		rec, obs     asset.Stat
		same         bool
		observedFlag bool
	}{
		{"equal", base, base, true, true},
		{"size", base, asset.Stat{Size: 11, MtimeNS: 20}, false, true},
		{"mtime", base, asset.Stat{Size: 10, MtimeNS: 21}, false, true},
		{"ctime recorded and equal", asset.Stat{Size: 10, MtimeNS: 20, CtimeNS: &c1}, asset.Stat{Size: 10, MtimeNS: 20, CtimeNS: &c1}, true, true},
		{"ctime recorded and differs", asset.Stat{Size: 10, MtimeNS: 20, CtimeNS: &c1}, asset.Stat{Size: 10, MtimeNS: 20, CtimeNS: &c2}, false, true},
		{"ctime recorded, none observed", asset.Stat{Size: 10, MtimeNS: 20, CtimeNS: &c1}, base, false, true},
		{"ctime not recorded", base, asset.Stat{Size: 10, MtimeNS: 20, CtimeNS: &c2}, true, true},
		{"file id differs", asset.Stat{Size: 10, MtimeNS: 20, FileID: &f1}, asset.Stat{Size: 10, MtimeNS: 20, FileID: &f2}, false, true},
		{"file id equal", asset.Stat{Size: 10, MtimeNS: 20, FileID: &f1}, asset.Stat{Size: 10, MtimeNS: 20, FileID: &f1}, true, true},
	}
	m := TrashMove{AssetID: id.Nth(1), RepositoryID: id.Nth(2), Path: "a.jpg"}
	for _, c := range cases {
		if got := SameTuple(c.rec, c.obs); got != c.same {
			t.Errorf("%s: SameTuple = %v", c.name, got)
		}
		err := DecideStat(m, c.rec, Observed{Regular: true, Stat: c.obs}, nil)
		if (err == nil) != c.same {
			t.Errorf("%s: DecideStat = %v", c.name, err)
		}
	}
	for _, err := range []error{
		DecideStat(m, base, Observed{Regular: false, Stat: base}, nil),
		DecideStat(m, base, Observed{}, errors.New("stat failed")),
	} {
		var rej *Rejection
		if !errors.As(err, &rej) || rej.Reason != ReasonFileChanged || rej.Path != "a.jpg" {
			t.Errorf("a file that is not the recorded regular file is file_changed: %v", err)
		}
	}
}

// Invariant (INV-28): the restored name is the original when free, else the
// first free sibling, and never a taken name.
func TestRestoreTargetIsFirstFree(t *testing.T) {
	cases := map[string]string{
		"a/b.jpg":    "a/b (restored).jpg",
		"b.jpg":      "b (restored).jpg",
		"a/noext":    "a/noext (restored)",
		"a/b.tar.gz": "a/b.tar (restored).gz",
	}
	for orig, second := range cases {
		if got := RestoreCandidate(orig, 0); got != orig {
			t.Errorf("attempt 0 of %q is %q", orig, got)
		}
		if got := RestoreCandidate(orig, 1); got != second {
			t.Errorf("attempt 1 of %q is %q, want %q", orig, got, second)
		}
	}
	if got := RestoreCandidate("a/b.jpg", 2); got != "a/b (restored 2).jpg" {
		t.Errorf("attempt 2: %q", got)
	}
	if got := RestoreCandidate("a/b.jpg", 17); got != "a/b (restored 17).jpg" {
		t.Errorf("attempt 17: %q", got)
	}
	rng := rand.New(rand.NewPCG(3, 5))
	for round := range 200 {
		taken := map[string]bool{}
		k := rng.IntN(30)
		for a := range k {
			taken[RestoreCandidate("d/x.png", a)] = rng.IntN(5) != 0 || a == 0
		}
		// Make the first free attempt well defined.
		first := -1
		for a := range MaxRestoreAttempts {
			if !taken[RestoreCandidate("d/x.png", a)] {
				first = a
				break
			}
		}
		got, err := RestoreTarget("d/x.png", func(c string) (bool, error) { return taken[c], nil })
		if err != nil || got != RestoreCandidate("d/x.png", first) || taken[got] {
			t.Fatalf("round %d: got %q, %v; first free is attempt %d", round, got, err, first)
		}
	}
	_, err := RestoreTarget("d/x.png", func(string) (bool, error) { return true, nil })
	if !errors.Is(err, ErrNoFreeName) {
		t.Fatalf("every name taken: %v", err)
	}
	calls := 0
	_, err = RestoreTarget("d/x.png", func(string) (bool, error) { calls++; return false, errors.New("not a media path") })
	if err == nil || calls != 1 {
		t.Fatalf("a candidate's own error ends the search: %v after %d calls", err, calls)
	}
}

func TestDecideRestore(t *testing.T) {
	a1, a2 := id.Nth(901), id.Nth(902)
	tr := []TrashedEntry{
		{Entry: id.Nth(1), Repository: id.Nth(7), Asset: a1, TrashID: id.Nth(11), Path: "a.jpg"},
		{Entry: id.Nth(2), Repository: id.Nth(8), Asset: a1, TrashID: id.Nth(12), Path: "a.jpg"},
	}
	plan, err := DecideRestore(RestoreFacts{Assets: []id.ID{a1}, Trashed: tr})
	if err != nil || len(plan.Entries) != 2 || len(plan.Repositories) != 2 || len(plan.Keys) != 4 {
		t.Fatalf("plan %+v, %v", plan, err)
	}
	var rej *Rejection
	if _, err := DecideRestore(RestoreFacts{Assets: []id.ID{a1, a2}, Trashed: tr}); !errors.As(err, &rej) || rej.Reason != ReasonNotTrashed || rej.Asset != a2 {
		t.Fatalf("an Asset with nothing in the trash: %v", err)
	}
}

func TestClaimKeys(t *testing.T) {
	repo := id.Nth(3)
	keys := []string{EntryKey(id.Nth(1)), TrashKey(id.Nth(1)), AssetKey(id.Nth(1)), RebuildKey(repo), TargetKey(repo, "A/B.jpg")}
	seen := map[string]bool{}
	for _, k := range keys {
		if seen[k] {
			t.Fatalf("keys of different kinds collide: %q", k)
		}
		seen[k] = true
	}
	if TargetKey(repo, "A/B.JPG") != TargetKey(repo, "a/b.jpg") {
		t.Error("target keys compare case-insensitively")
	}
	if TargetKey(repo, "a") == TargetKey(id.Nth(4), "a") {
		t.Error("target keys are per Repository")
	}
}

func TestUniqueIDs(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	for range 100 {
		var in []id.ID
		for range rng.IntN(20) {
			in = append(in, id.Nth(uint64(rng.IntN(8))))
		}
		out := UniqueIDs(in)
		for i, v := range out {
			if v.IsZero() || (i > 0 && out[i-1].String() >= v.String()) {
				t.Fatalf("not unique, ordered and non-nil: %v", out)
			}
		}
		for _, v := range in {
			if !v.IsZero() && !slices.Contains(out, v) {
				t.Fatalf("%v lost from %v", v, out)
			}
		}
	}
}

func TestAuthorizeSelection(t *testing.T) {
	user := Caller{User: 1, Signed: true}
	admin := Caller{User: 2, Signed: true, Admin: true}
	repo := id.Nth(5)
	assets := []id.ID{id.Nth(1)}
	cases := []struct {
		name string
		c    Caller
		s    Selection
		want error
	}{
		{"no confirm", user, Selection{Assets: assets}, ErrConfirm},
		{"selection", user, Selection{Assets: assets, Confirm: true}, nil},
		{"neither", user, Selection{Confirm: true}, ErrChoose},
		{"both", admin, Selection{Assets: assets, Repository: repo, Confirm: true}, ErrChoose},
		{"repository by a user", user, Selection{Repository: repo, Confirm: true}, ErrAdminRequired},
		{"repository by nobody", Caller{}, Selection{Repository: repo, Confirm: true}, ErrAdminRequired},
		{"repository by an admin", admin, Selection{Repository: repo, Confirm: true}, nil},
		{"empty trash of the scope", user, Selection{Empty: true, Confirm: true}, nil},
		{"empty trash with a selection", user, Selection{Empty: true, Assets: assets, Confirm: true}, ErrChoose},
		{"empty trash of a repository by a user", user, Selection{Empty: true, Repository: repo, Confirm: true}, ErrAdminRequired},
		// The old handler tested the pointer and parsed the id after the admin
		// check, so a malformed id is a Repository request that a user is refused.
		{"repository named but not parsed, by a user", user, Selection{HasRepository: true, Confirm: true}, ErrAdminRequired},
		{"repository named but not parsed, by an admin", admin, Selection{HasRepository: true, Confirm: true}, nil},
		{"repository named but not parsed, with a selection", admin, Selection{HasRepository: true, Assets: assets, Confirm: true}, ErrChoose},
		{"confirm is checked first", Caller{}, Selection{Repository: repo, Assets: assets}, ErrConfirm},
	}
	for _, c := range cases {
		if got := AuthorizeSelection(c.c, c.s); !errors.Is(got, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
	if err := RequireSelection(Selection{Repository: repo}); !errors.Is(err, ErrSelectionRequired) {
		t.Errorf("delete-permanently takes no Repository: %v", err)
	}
	if err := RequireSelection(Selection{HasRepository: true}); !errors.Is(err, ErrSelectionRequired) {
		t.Errorf("delete-permanently takes no Repository, parsed or not: %v", err)
	}
	if err := RequireSelection(Selection{Assets: assets}); err != nil {
		t.Errorf("delete-permanently takes a selection: %v", err)
	}
	if Actor(Caller{User: 7, Signed: true}) != "web:user:7" || Actor(Caller{}) != "web:user" {
		t.Error("actor strings")
	}
	_ = owner.UserID(0)
}
