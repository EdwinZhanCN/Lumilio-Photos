package duplicate

import (
	"errors"
	"fmt"
	"math/bits"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/table"
	"lumilio.dev/server/internal/kernel/table/tabletest"
)

// The table is compared with its machine file cell by cell (DESIGN 5.3).
func TestTableConformsToMachineFile(t *testing.T) { tabletest.Conform(t, Table) }

// Every cell of the dismiss column, by its outcome: Absent (no row, or a row
// outside the scope) and the resolved rows refuse, pending is dismissed.
func TestDismissCells(t *testing.T) {
	for _, c := range []struct {
		name    string
		visible bool
		status  State
		want    error
		reason  string
	}{
		{"absent", false, Pending, ErrNotFound, reasonNotFound},
		{"pending", true, Pending, nil, ""},
		{"merged", true, Merged, ErrAlreadyResolved, reasonResolved},
		{"dismissed", true, Dismissed, ErrAlreadyResolved, reasonResolved},
	} {
		to, err := DecideDismiss(c.visible, c.status)
		if c.want == nil {
			if err != nil || to != Dismissed {
				t.Errorf("%s: %s, %v", c.name, to, err)
			}
			continue
		}
		from := c.status
		if !c.visible {
			from = Absent
		}
		if reason, ok := RefusedFor(err, from, EvDismiss); !errors.Is(err, c.want) || !ok || reason != c.reason {
			t.Errorf("%s: %v, want the refusal %q of %s x dismiss", c.name, err, c.reason, from)
		}
	}
}

func members(n uint64, sizes ...int64) []Member {
	var out []Member
	for i, s := range sizes {
		out = append(out, Member{Asset: id.Nth(n + uint64(i)), Role: RoleCandidate, FileSize: s})
	}
	return out
}

// pendingFacts is a pending group of three members (10 largest) the scope
// sees, with a Delete registered and the keeper active.
func pendingFacts() MergeFacts {
	return MergeFacts{Visible: true, Status: Pending, Method: MethodPHash, Members: members(10, 30, 20, 10), Trash: true, KeeperActive: true}
}

func TestMergeTakesEveryOtherMemberOrTheNamedOnes(t *testing.T) {
	g, a, b, c := id.Nth(1), id.Nth(10), id.Nth(11), id.Nth(12)
	for _, tc := range []struct {
		named, want []id.ID
	}{
		{nil, []id.ID{b, c}},
		{[]id.ID{c}, []id.ID{c}},
		{[]id.ID{c, b}, []id.ID{c, b}},
	} {
		plan, err := DecideMerge(pendingFacts(), MergeRequest{Group: g, Keeper: a, Duplicates: tc.named})
		if err != nil || !slices.Equal(plan.Duplicates, tc.want) || plan.Keeper != a || plan.Group != g {
			t.Errorf("named %v: %+v, %v", tc.named, plan, err)
		}
		if plan.Policy != DefaultPolicy() {
			t.Errorf("policy %+v is not the default", plan.Policy)
		}
	}
}

// A request without a group or a keeper is refused before any cell: from
// the request alone, it is no outcome (amendment 509), whatever the facts.
func TestMergeRequestAloneIsNoOutcome(t *testing.T) {
	for _, req := range []MergeRequest{{Keeper: id.Nth(10)}, {Group: id.Nth(1)}, {}} {
		for _, f := range []MergeFacts{{}, pendingFacts()} {
			_, err := DecideMerge(f, req)
			if !errors.Is(err, ErrKeeperInvalid) || Refused(err) {
				t.Errorf("%+v over %+v: %v, want ErrKeeperInvalid without a cell", req, f, err)
			}
		}
		if err := CheckRequest(req); !errors.Is(err, ErrKeeperInvalid) {
			t.Errorf("CheckRequest(%+v) = %v", req, err)
		}
	}
	if err := CheckRequest(MergeRequest{Group: id.Nth(1), Keeper: id.Nth(10)}); err != nil {
		t.Error(err)
	}
}

// mergeRefusal is one refusal of the merge column before the Delete: the
// facts and request that make it, applied over pendingFacts.
type mergeRefusal struct {
	name   string
	from   State
	reason string
	as     error
	break_ func(*MergeFacts, *MergeRequest)
}

// mergeRefusals are the refusals before the Delete, in the old order
// (service.go:801-877; amendment 524).
func mergeRefusals() []mergeRefusal {
	return []mergeRefusal{
		{"absent", Absent, reasonNotFound, ErrNotFound, func(f *MergeFacts, _ *MergeRequest) { f.Visible = false }},
		{"merged", Merged, reasonResolved, ErrAlreadyResolved, func(f *MergeFacts, _ *MergeRequest) { f.Status = Merged }},
		{"keeper not a member", Pending, reasonKeeperNotMember, ErrKeeperInvalid, func(_ *MergeFacts, r *MergeRequest) { r.Keeper = id.Nth(99) }},
		{"duplicate not a member", Pending, reasonDuplicateNotMember, ErrKeeperInvalid, func(_ *MergeFacts, r *MergeRequest) { r.Duplicates = []id.ID{id.Nth(11), id.Nth(98)} }},
		{"no duplicate left", Pending, reasonNoDuplicate, ErrKeeperInvalid, func(f *MergeFacts, _ *MergeRequest) { f.Members = f.Members[:1] }},
		{"no trash", Pending, reasonNoTrash, ErrNoTrash, func(f *MergeFacts, _ *MergeRequest) { f.Trash = false }},
		{"keeper inactive", Pending, reasonKeeperInactive, ErrKeeperInvalid, func(f *MergeFacts, _ *MergeRequest) { f.KeeperActive = false }},
	}
}

// Every refusal before the Delete is its cell's, named by its reason. Each
// is made with every later refusal's facts too, so a refusal checked out of
// the old order answers the later one and fails here.
func TestMergeRefusalsInTheOldOrder(t *testing.T) {
	all := mergeRefusals()
	for i, want := range all {
		f, req := pendingFacts(), MergeRequest{Group: id.Nth(1), Keeper: id.Nth(10)}
		for _, later := range all[i:] {
			later.break_(&f, &req)
		}
		_, err := DecideMerge(f, req)
		reason, ok := RefusedFor(err, want.from, EvMerge)
		if !ok || reason != want.reason || !errors.Is(err, want.as) {
			t.Errorf("%s: %v, want the refusal %q of %s x merge", want.name, err, want.reason, want.from)
		}
	}
}

// The duplicates' check reads a named keeper and a stranger alike, and comes
// before the empty check; a dismissed row refuses as a merged one.
func TestMergeRefusalDetails(t *testing.T) {
	req := MergeRequest{Group: id.Nth(1), Keeper: id.Nth(10)}
	for _, named := range [][]id.ID{{id.Nth(10)}, {id.Nth(11), id.Nth(10)}, {id.Nth(97)}} {
		r := req
		r.Duplicates = named
		f := pendingFacts()
		f.Trash, f.KeeperActive = false, false
		if _, err := DecideMerge(f, r); !refusedAs(err, Pending, reasonDuplicateNotMember) {
			t.Errorf("named %v: %v", named, err)
		}
	}
	f := pendingFacts()
	f.Status = Dismissed
	if _, err := DecideMerge(f, req); !refusedAs(err, Dismissed, reasonResolved) || !errors.Is(err, ErrAlreadyResolved) {
		t.Errorf("dismissed: %v", err)
	}
}

func refusedAs(err error, from State, reason string) bool {
	got, ok := RefusedFor(err, from, EvMerge)
	return ok && got == reason
}

// The Delete's refusal is pending x merge's, and it keeps the trash's own
// error for the answer.
func TestRefuseDeleteKeepsTheTrashError(t *testing.T) {
	trashErr := errors.New("repository offline")
	err := RefuseDelete(trashErr)
	if !errors.Is(err, trashErr) || !refusedAs(err, Pending, reasonDeleteRefused) {
		t.Errorf("RefuseDelete = %v", err)
	}
	if RefuseDelete(nil) != nil {
		t.Error("a Delete that succeeded is no refusal")
	}
}

// The write transaction's cells: a replaced group is Absent's second refusal
// (409, E89), a resolved one its 409, a keeper or a duplicate it cannot read
// pending's last refusal (500, E90), and otherwise -> merged.
func TestMergeWriteCells(t *testing.T) {
	ok := WriteFacts{Visible: true, Status: Pending, KeeperActive: true, DuplicatesPresent: true}
	for _, c := range []struct {
		name   string
		mod    func(*WriteFacts)
		from   State
		reason string
		as     error
	}{
		{"replaced by a detection", func(f *WriteFacts) { f.Visible, f.KeeperActive = false, false }, Absent, reasonReplaced, ErrAlreadyResolved},
		{"merged meanwhile", func(f *WriteFacts) { f.Status, f.DuplicatesPresent = Merged, false }, Merged, reasonResolved, ErrAlreadyResolved},
		{"dismissed meanwhile", func(f *WriteFacts) { f.Status = Dismissed }, Dismissed, reasonResolved, ErrAlreadyResolved},
		{"keeper gone", func(f *WriteFacts) { f.KeeperActive = false }, Pending, reasonWriteFailed, ErrMergeFailed},
		{"duplicate gone", func(f *WriteFacts) { f.DuplicatesPresent = false }, Pending, reasonWriteFailed, ErrMergeFailed},
	} {
		f := ok
		c.mod(&f)
		to, err := DecideMergeWrite(f)
		if !refusedAs(err, c.from, c.reason) || !errors.Is(err, c.as) || to != c.from {
			t.Errorf("%s: %s, %v; want the refusal %q of %s x merge", c.name, to, err, c.reason, c.from)
		}
	}
	if to, err := DecideMergeWrite(ok); err != nil || to != Merged {
		t.Errorf("merge: %s, %v", to, err)
	}
}

// Detection deletes a pending row and inserts a pending one, and keeps the
// resolved rows.
func TestDetectCells(t *testing.T) {
	for from, want := range map[State]State{Absent: Pending, Pending: Absent, Merged: Merged, Dismissed: Dismissed} {
		if to, err := DecideDetect(from); err != nil || to != want {
			t.Errorf("%s x detect: %s, %v; want %s", from, to, err, want)
		}
	}
}

// A decision asks only for a refusal its cell names, and only for a state its
// cell takes: anything else is ErrTarget, never a refusal of the table.
func TestRefuseAndTakeHoldTheCell(t *testing.T) {
	for _, c := range []struct {
		from   State
		ev     Event
		reason string
	}{
		{Pending, EvDismiss, reasonNotFound},     // takes the event, refuses nothing
		{Merged, EvMerge, reasonKeeperNotMember}, // refuses, for another reason
		{Absent, EvDismiss, reasonReplaced},      // the merge's second Absent refusal is not the dismiss's
		{Pending, EvMerge, reasonResolved},       // the resolved refusal is not pending's
	} {
		err := refuse(c.from, c.ev, c.reason, ErrNotFound)
		if !errors.Is(err, ErrTarget) || Refused(err) {
			t.Errorf("%s x %s refusing %q: %v", c.from, c.ev, c.reason, err)
		}
	}
	for _, c := range []struct {
		from State
		ev   Event
		want State
	}{{Pending, EvMerge, Dismissed}, {Merged, EvMerge, Merged}, {Absent, EvDismiss, Dismissed}} {
		if _, err := take(c.from, c.ev, c.want); !errors.Is(err, ErrTarget) {
			t.Errorf("%s x %s -> %s: %v", c.from, c.ev, c.want, err)
		}
	}
	// The machine file's order of pending x merge is the order the decisions
	// make (DecideMerge, RefuseDelete, DecideMergeWrite).
	var got []string
	for _, r := range mergeRefusals()[2:] {
		got = append(got, r.reason)
	}
	got = append(got, reasonDeleteRefused, reasonWriteFailed)
	if !slices.Equal(got, pendingMerge) {
		t.Errorf("pending x merge reasons %q, want %q", pendingMerge, got)
	}
	if !slices.Equal(absentMerge, []string{reasonNotFound, reasonReplaced}) {
		t.Errorf("Absent x merge reasons %q", absentMerge)
	}
}

// A policy that selects nothing is the default; one that selects anything is
// kept as it is; faces apply only to a group of method exact.
func TestMergePolicy(t *testing.T) {
	facts := MergeFacts{Visible: true, Status: Pending, Method: MethodPHash, Members: members(10, 3, 2)}
	facts.Trash, facts.KeeperActive = true, true
	req := MergeRequest{Group: id.Nth(1), Keeper: id.Nth(10)}
	plan, _ := DecideMerge(facts, req)
	if plan.Policy != DefaultPolicy() || plan.Faces {
		t.Errorf("empty policy: %+v", plan)
	}
	req.Policy = Policy{Faces: true}
	if plan, _ = DecideMerge(facts, req); plan.Policy != (Policy{Faces: true}) || plan.Faces {
		t.Errorf("faces on a phash group: %+v", plan)
	}
	facts.Method = MethodExact
	if plan, _ = DecideMerge(facts, req); !plan.Faces {
		t.Errorf("faces on an exact group: %+v", plan)
	}
	if got := plan.RecoveredBytes(); got != 2 {
		t.Errorf("recovered %d", got)
	}
}

func rating(v int64) *int64 { return &v }

func TestGatherAndApply(t *testing.T) {
	all := DefaultPolicy()
	cases := []struct {
		name     string
		keeper   Holder
		dups     []Holder
		policy   Policy
		specific string
		want     Outcome
	}{
		{"nothing to merge", Holder{}, []Holder{{}}, all, "", Outcome{}},
		{"the highest rating", Holder{Rating: rating(2)}, []Holder{{Rating: rating(5)}, {Rating: rating(3)}}, all, "",
			Outcome{Rating: rating(5), RatingSet: true}},
		{"a rating onto none", Holder{}, []Holder{{Rating: rating(1)}}, all, "", Outcome{Rating: rating(1), RatingSet: true}},
		{"the keeper's rating stays when higher", Holder{Rating: rating(4)}, []Holder{{Rating: rating(1)}}, all, "", Outcome{}},
		{"a like of a duplicate", Holder{}, []Holder{{Liked: true}}, all, "", Outcome{Liked: true, LikedSet: true}},
		{"a like of the keeper is kept", Holder{Liked: true}, []Holder{{}}, all, "", Outcome{}},
		{"a description onto none", Holder{}, []Holder{{Description: "sunset"}, {Description: "other"}}, all, "",
			Outcome{Specific: `{"description":"sunset"}`, SpecificSet: true}},
		{"a description beside the other keys", Holder{}, []Holder{{Description: "sunset"}}, all, `{"iso":200}`,
			Outcome{Specific: `{"description":"sunset","iso":200}`, SpecificSet: true}},
		{"the keeper's description wins", Holder{Description: "mine"}, []Holder{{Description: "theirs"}}, all, `{"description":"mine"}`, Outcome{}},
		{"a numeric description of the keeper is present", Holder{}, []Holder{{Description: "theirs"}}, all, `{"description":3}`, Outcome{}},
		{"a boolean description of the keeper is present", Holder{}, []Holder{{Description: "theirs"}}, all, `{"description":true}`, Outcome{}},
		{"a null description is absent", Holder{}, []Holder{{Description: "theirs"}}, all, `{"description":null}`,
			Outcome{Specific: `{"description":"theirs"}`, SpecificSet: true}},
		{"every flag off merges nothing", Holder{}, []Holder{{Rating: rating(5), Liked: true, Description: "x"}}, Policy{Albums: true, Tags: true}, "", Outcome{}},
		{"only the rating", Holder{}, []Holder{{Rating: rating(5), Liked: true, Description: "x"}}, Policy{Rating: true}, "",
			Outcome{Rating: rating(5), RatingSet: true}},
	}
	for _, tc := range cases {
		got := Gather(tc.keeper, tc.dups, tc.policy).Apply(tc.keeper, tc.specific)
		same := got.RatingSet == tc.want.RatingSet && got.Liked == tc.want.Liked && got.LikedSet == tc.want.LikedSet &&
			got.Specific == tc.want.Specific && got.SpecificSet == tc.want.SpecificSet &&
			(got.Rating == nil) == (tc.want.Rating == nil) && (got.Rating == nil || *got.Rating == *tc.want.Rating)
		if !same {
			t.Errorf("%s: %+v, want %+v", tc.name, got, tc.want)
		}
	}
}

func TestDescriptionOf(t *testing.T) {
	for in, want := range map[string]string{"": "", "null": "", "[]": "", "{": "", `{"description":3}`: "", `{"description":"a"}`: "a", `{"x":1}`: ""} {
		if got := DescriptionOf(in); got != want {
			t.Errorf("DescriptionOf(%q) = %q, want %q", in, got, want)
		}
	}
	if _, ok := withDescription("[1]", "x"); ok {
		t.Error("a description was set in an array")
	}
}

func TestRecoverable(t *testing.T) {
	g := Group{AssetCount: 3, TotalSize: 60}
	if got := Recoverable(g, members(1, 30, 20, 10)); got != 30 {
		t.Errorf("recoverable %d", got)
	}
	if got := Recoverable(Group{AssetCount: 1, TotalSize: 30}, members(1, 30)); got != 0 {
		t.Errorf("a group of one recovers %d", got)
	}
	if got := Recoverable(Group{AssetCount: 2, TotalSize: 0}, nil); got != 0 {
		t.Errorf("an empty group recovers %d", got)
	}
}

func TestHashOf(t *testing.T) {
	vec := make([]float32, HashBits)
	vec[0], vec[63], vec[5] = 1, 1, 0.5
	h, ok := HashOf(vec)
	if !ok || h != 1|1<<5|1<<63 {
		t.Errorf("HashOf = %x, %v", h, ok)
	}
	if _, ok := HashOf(vec[:63]); ok {
		t.Error("a short vector has a hash")
	}
}

func vector(h uint64) []float32 {
	v := make([]float32, HashBits)
	for i := range v {
		if h>>uint(i)&1 == 1 {
			v[i] = 1
		}
	}
	return v
}

var t0 = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func photo(n uint64, user owner.UserID, h uint64) Candidate {
	return Candidate{Asset: id.Nth(n), Owner: user, FileSize: int64(n) * 10, Upload: t0, Vector: vector(h)}
}

func TestDetectFindsNearPairs(t *testing.T) {
	cands := []Candidate{photo(1, 1, 0xFF00FF00FF00FF00), photo(2, 1, 0xFF00FF00FF00FF01), photo(3, 1, 0x0123456789ABCDEF)}
	drafts := Detect(cands, nil)
	if len(drafts) != 1 {
		t.Fatalf("%d groups", len(drafts))
	}
	d := drafts[0]
	if len(d.Members) != 2 || d.Method != MethodPHash || d.Owner != 1 || d.TotalSize != 30 {
		t.Fatalf("%+v", d)
	}
	if d.Recommended != id.Nth(2) || d.Members[0].Role != RoleKeeper || d.Members[1].Role != RoleCandidate {
		t.Errorf("the largest file is the keeper: %+v", d.Members)
	}
	e := d.Edges
	if len(e) != 1 || e[0].Distance != 1 || e[0].Confidence != 1-1.0/64 || !before(e[0].A, e[0].B) {
		t.Errorf("edges %+v", e)
	}
	if got := Count(drafts); got != (Result{Groups: 1, PHash: 1, AssetsAffected: 2}) {
		t.Errorf("count %+v", got)
	}
}

func TestDetectRefusals(t *testing.T) {
	same := uint64(0xDEADBEEF12345678)
	for _, tc := range []struct {
		name   string
		cands  []Candidate
		stacks map[id.ID]id.ID
	}{
		{"one photo", []Candidate{photo(1, 1, same)}, nil},
		{"two owners", []Candidate{photo(1, 1, same), photo(2, 2, same)}, nil},
		{"one stack", []Candidate{photo(1, 1, same), photo(2, 1, same)}, map[id.ID]id.ID{id.Nth(1): id.Nth(50), id.Nth(2): id.Nth(50)}},
		{"too far", []Candidate{photo(1, 1, same), photo(2, 1, same^0x7F)}, nil},
		{"a vector of another length", []Candidate{photo(1, 1, same), {Asset: id.Nth(2), Owner: 1, Vector: []float32{1, 0}}}, nil},
		{"no vector", []Candidate{photo(1, 1, same), {Asset: id.Nth(2), Owner: 1}}, nil},
	} {
		if d := Detect(tc.cands, tc.stacks); len(d) != 0 {
			t.Errorf("%s: %+v", tc.name, d)
		}
	}
	// Two different stacks do not join them either way round, and a stack of
	// one member and a loose photo are not the same stack.
	cands := []Candidate{photo(1, 1, same), photo(2, 1, same)}
	for _, st := range []map[id.ID]id.ID{
		{id.Nth(1): id.Nth(50), id.Nth(2): id.Nth(51)},
		{id.Nth(1): id.Nth(50)},
	} {
		if d := Detect(cands, st); len(d) != 1 {
			t.Errorf("stacks %v: %d groups", st, len(d))
		}
	}
}

// The recommendation: size, then rating, then the earlier capture time (the
// upload time when unknown), then the lower identifier.
func TestRecommendation(t *testing.T) {
	h := uint64(0xAAAAAAAAAAAAAAAA)
	mk := func(n uint64, mod func(*Candidate)) Candidate {
		c := photo(n, 1, h)
		c.FileSize = 100
		mod(&c)
		return c
	}
	for _, tc := range []struct {
		name string
		c    []Candidate
		want id.ID
	}{
		{"size", []Candidate{mk(1, func(*Candidate) {}), mk(2, func(c *Candidate) { c.FileSize = 101 })}, id.Nth(2)},
		{"rating", []Candidate{mk(1, func(*Candidate) {}), mk(2, func(c *Candidate) { c.Rating = 3 })}, id.Nth(2)},
		{"taken", []Candidate{mk(1, func(c *Candidate) { c.Taken = t0.Add(time.Hour) }), mk(2, func(c *Candidate) { c.Taken = t0 })}, id.Nth(2)},
		{"upload when taken is unknown", []Candidate{mk(1, func(c *Candidate) { c.Upload = t0.Add(time.Hour) }), mk(2, func(c *Candidate) { c.Upload = t0 })}, id.Nth(2)},
		{"identifier", []Candidate{mk(2, func(*Candidate) {}), mk(1, func(*Candidate) {})}, id.Nth(1)},
	} {
		d := Detect(tc.c, nil)
		if len(d) != 1 || d[0].Recommended != tc.want || d[0].Members[0].Asset != tc.want {
			t.Errorf("%s: %+v", tc.name, d)
		}
	}
}

// Invariants of Detect over random photos, in the old server's own terms:
// groups are disjoint, of two members or more, of one owner, every member is in
// an edge, every edge is within the threshold and joins members of its group,
// the keeper is a member and the first one, the total is the members' sizes, and
// the answer does not depend on the order of the input.
func TestDetectInvariants(t *testing.T) {
	rng := rand.New(rand.NewPCG(7, 11))
	for round := range 200 {
		n := 2 + rng.IntN(30)
		base := []uint64{rng.Uint64(), rng.Uint64(), rng.Uint64()}
		var cands []Candidate
		stackOf := map[id.ID]id.ID{}
		for i := range n {
			h := base[rng.IntN(len(base))]
			for range rng.IntN(5) {
				h ^= 1 << uint(rng.IntN(64))
			}
			c := photo(uint64(i+1), owner.UserID(1+rng.IntN(2)), h)
			c.FileSize, c.Rating = int64(rng.IntN(5)), int64(rng.IntN(3))
			if rng.IntN(4) == 0 {
				c.Taken = t0.Add(time.Duration(rng.IntN(5)) * time.Hour)
			}
			cands = append(cands, c)
			if rng.IntN(5) == 0 {
				stackOf[c.Asset] = id.Nth(uint64(100 + rng.IntN(3)))
			}
		}
		drafts := Detect(cands, stackOf)
		byAsset := map[id.ID]Candidate{}
		for _, c := range cands {
			byAsset[c.Asset] = c
		}
		seen := map[id.ID]bool{}
		for _, d := range drafts {
			if len(d.Members) < 2 || d.Method != MethodPHash || len(d.Edges) == 0 {
				t.Fatalf("round %d: group %+v", round, d)
			}
			in := map[id.ID]bool{}
			var total int64
			for _, m := range d.Members {
				if seen[m.Asset] {
					t.Fatalf("round %d: %s is in two groups", round, m.Asset)
				}
				seen[m.Asset], in[m.Asset] = true, true
				total += m.FileSize
				if byAsset[m.Asset].Owner != d.Owner || m.FileSize != byAsset[m.Asset].FileSize {
					t.Fatalf("round %d: member %+v of %+v", round, m, d)
				}
				if (m.Role == RoleKeeper) != (m.Asset == d.Recommended) {
					t.Fatalf("round %d: roles %+v", round, d.Members)
				}
			}
			if total != d.TotalSize || d.Members[0].Asset != d.Recommended {
				t.Fatalf("round %d: total or keeper of %+v", round, d)
			}
			joined := map[id.ID]bool{}
			for _, e := range d.Edges {
				ha, _ := HashOf(byAsset[e.A].Vector)
				hb, _ := HashOf(byAsset[e.B].Vector)
				if !in[e.A] || !in[e.B] || !before(e.A, e.B) || bits.OnesCount64(ha^hb) > PHashThreshold ||
					e.Distance != float64(bits.OnesCount64(ha^hb)) || sameStack(e.A, e.B, stackOf) {
					t.Fatalf("round %d: edge %+v of %+v", round, e, d)
				}
				joined[e.A], joined[e.B] = true, true
			}
			if len(joined) != len(in) {
				t.Fatalf("round %d: a member has no edge: %+v", round, d)
			}
		}
		shuffled := slices.Clone(cands)
		rng.Shuffle(len(shuffled), func(i, j int) { shuffled[i], shuffled[j] = shuffled[j], shuffled[i] })
		if again := Detect(shuffled, stackOf); fmt.Sprint(again) != fmt.Sprint(drafts) {
			t.Fatalf("round %d: the answer depends on the order of the input", round)
		}
	}
}

// Every pair within three bits is found: the old filter loses none up to the
// distance the pigeonhole principle guarantees.
func TestDetectFindsEveryPairWithinThreeBits(t *testing.T) {
	rng := rand.New(rand.NewPCG(3, 5))
	for range 300 {
		h := rng.Uint64()
		g := h
		for range rng.IntN(4) {
			g ^= 1 << uint(rng.IntN(64))
		}
		if bits.OnesCount64(h^g) > 3 {
			continue
		}
		if d := Detect([]Candidate{photo(1, 1, h), photo(2, 1, g)}, nil); len(d) != 1 {
			t.Fatalf("%x and %x (%d bits) are not a group", h, g, bits.OnesCount64(h^g))
		}
	}
}

func TestTableRefusalsAreTables(t *testing.T) {
	for _, s := range Table.States() {
		for _, e := range Table.Events() {
			outs, refusal := Table.Step(s, e)
			if len(outs) == 0 && refusal == nil {
				t.Errorf("%s x %s has no cell", s, e)
			}
			for _, o := range outs {
				if o.Kind == table.To && !slices.Contains(Table.States(), o.State) {
					t.Errorf("%s x %s -> %s", s, e, o.State)
				}
			}
		}
	}
	if !State("pending").Valid() || State("Absent").Valid() || !MethodPHash.Valid() || Method("x").Valid() || !RoleKeeper.Valid() || Role("x").Valid() {
		t.Error("closed sets")
	}
}

func TestNormalizePage(t *testing.T) {
	for _, c := range [][4]int64{{0, 0, 20, 0}, {-3, -9, 20, 0}, {101, 5, 20, 5}, {100, 7, 100, 7}, {1, 0, 1, 0}, {50, 40, 50, 40}} {
		if l, o := NormalizePage(c[0], c[1]); l != c[2] || o != c[3] {
			t.Errorf("NormalizePage(%d, %d) = %d, %d", c[0], c[1], l, o)
		}
	}
}

// vectorOf is the stored 0/1 vector of a hash.
func vectorOf(h uint64) []float32 {
	v := make([]float32, HashBits)
	for i := range v {
		v[i] = float32(h >> i & 1)
	}
	return v
}

// Two hashes that differ in every 16-bit chunk are still found up to the
// threshold, and not beyond it.
func TestDetectFindsPairsThatDifferInEveryChunk(t *testing.T) {
	const base = uint64(0x0123_4567_89ab_cdef)
	for _, c := range []struct {
		diff uint64
		dist float64
	}{
		{0x0001_0001_0001_0001, 4},
		{0x0003_0001_0001_0001, 5},
		{0x8001_0001_0001_8001, 6},
		{0x0007_0001_0001_0001, 6},
		{0x0003_0003_0003_0001, 7},
	} {
		got := Detect([]Candidate{
			{Asset: id.Nth(1), Owner: 1, Vector: vectorOf(base)}, {Asset: id.Nth(2), Owner: 1, Vector: vectorOf(base ^ c.diff)},
		}, nil)
		if c.dist > PHashThreshold {
			if len(got) != 0 {
				t.Errorf("%x: %d groups at distance %v", c.diff, len(got), c.dist)
			}
			continue
		}
		if len(got) != 1 || len(got[0].Edges) != 1 || got[0].Edges[0].Distance != c.dist {
			t.Errorf("%x: %+v, want one group at distance %v", c.diff, got, c.dist)
		}
	}
}

// near reports exactly the pairs a comparison of every two hashes finds, each
// once.
func TestNearIsExact(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	hashes := make([]uint64, 3000)
	for i := range hashes {
		if i == 0 || r.IntN(3) == 0 {
			hashes[i] = r.Uint64()
			continue
		}
		// Up to nine flips of an earlier hash: pairs on both sides of the threshold.
		hashes[i] = hashes[r.IntN(i)]
		for range r.IntN(10) {
			hashes[i] ^= 1 << r.IntN(HashBits)
		}
	}
	type pair struct{ i, j int }
	got := map[pair]int{}
	near(hashes, func(i, j, dist int) {
		if _, again := got[pair{i, j}]; again {
			t.Fatalf("%d and %d are found twice", i, j)
		}
		got[pair{i, j}] = dist
	})
	want := 0
	for j := range hashes {
		for i := range j {
			dist := bits.OnesCount64(hashes[i] ^ hashes[j])
			if dist > PHashThreshold {
				continue
			}
			want++
			if d, ok := got[pair{i, j}]; !ok || d != dist {
				t.Errorf("%d and %d at distance %d: found %v at %d", i, j, dist, ok, d)
			}
		}
	}
	if len(got) != want || want == 0 {
		t.Errorf("%d pairs, want %d", len(got), want)
	}
}

func BenchmarkNear(b *testing.B) {
	r := rand.New(rand.NewPCG(3, 4))
	hashes := make([]uint64, 100_000)
	for i := range hashes {
		for _, bit := range r.Perm(HashBits)[:HashBits/2] { // a median threshold sets half the bits
			hashes[i] |= 1 << bit
		}
	}
	for b.Loop() {
		near(hashes, func(int, int, int) {})
	}
}
