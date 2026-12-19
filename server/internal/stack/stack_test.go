package stack

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/table"
	"lumilio.dev/server/internal/kernel/table/tabletest"
)

// The table is compared with its machine file cell by cell (DESIGN 5.3).
func TestTableConformsToMachineFile(t *testing.T) { tabletest.Conform(t, Table) }

// Invariant: take answers want only when the cell names it, the cell's
// refusal when it does not and the cell refuses, and ErrTarget otherwise;
// never from on a shortcut. refuse answers the cell's refusal or ErrTarget.
// Every pair is tried, none exempt.
func TestTakeNeverLeavesTheCell(t *testing.T) {
	sentinel := errors.New("sentinel")
	for _, from := range Table.States() {
		for _, ev := range Table.Events() {
			outs, refusal := Table.Step(from, ev)
			member := map[State]bool{}
			for _, o := range outs {
				if o.Kind == table.To {
					member[o.State] = true
				}
			}
			for _, want := range Table.States() {
				to, err := take(from, ev, want)
				switch {
				case member[want]:
					if err != nil || to != want {
						t.Errorf("%s x %s -> %s: got %s, %v", from, ev, want, to, err)
					}
				case refusal != nil:
					if !Refused(err) {
						t.Errorf("%s x %s -> %s: got %s, %v, not the cell's refusal", from, ev, want, to, err)
					}
				default:
					if !errors.Is(err, ErrTarget) {
						t.Errorf("%s x %s -> %s: got %s, %v, not ErrTarget", from, ev, want, to, err)
					}
				}
			}
			err := refuse(from, ev, sentinel)
			if refusal != nil && (!errors.Is(err, sentinel) || !Refused(err)) {
				t.Errorf("refuse(%s, %s) = %v, want the sentinel over the cell's refusal", from, ev, err)
			}
			if refusal == nil && (!errors.Is(err, ErrTarget) || errors.Is(err, sentinel)) {
				t.Errorf("refuse(%s, %s) = %v, want ErrTarget: the cell does not refuse", from, ev, err)
			}
		}
	}
}

func TestKindOf(t *testing.T) {
	for _, s := range Table.States() {
		if got := StateOf(KindOf(s)); got != s {
			t.Errorf("StateOf(KindOf(%s)) = %s", s, got)
		}
	}
}

func TestKindStates(t *testing.T) {
	for k, want := range map[Kind]State{KindManual: Manual, KindBurst: Burst, "": Absent} {
		if got := StateOf(k); got != want {
			t.Errorf("StateOf(%q) = %s, want %s", k, got, want)
		}
	}
	if !KindManual.Valid() || !KindBurst.Valid() || Kind("panorama").Valid() {
		t.Error("Kind.Valid is not the closed set")
	}
}

func TestInitialRelation(t *testing.T) {
	cases := []struct {
		name, mime string
		want       asset.Relation
	}{
		{"IMG_0001.NEF", "", asset.RelRawOriginal},
		{"IMG_0001.dng", "image/x-adobe-dng", asset.RelRawOriginal},
		{"IMG_0001.JPG", "", asset.RelJPEGOriginal},
		{"IMG_0001.jpeg", "", asset.RelJPEGOriginal},
		{"IMG_0001", " image/JPEG ", asset.RelJPEGOriginal},
		{"IMG_0001.HEIC", "image/heic", asset.RelOriginal},
		{"clip.mp4", "video/mp4", asset.RelOriginal},
		{"song.mp3", "audio/mpeg", asset.RelOriginal},
	}
	for _, c := range cases {
		if got := InitialRelation(c.name, c.mime); got != c.want {
			t.Errorf("InitialRelation(%q, %q) = %s, want %s", c.name, c.mime, got, c.want)
		}
	}
	for _, r := range []asset.Relation{InitialRelation("a.cr3", ""), InitialRelation("a.jpg", ""), InitialRelation("a.png", "")} {
		if !r.Valid() {
			t.Errorf("relation %q is outside the schema's set", r)
		}
	}
}

func TestMergeRelation(t *testing.T) {
	for name, want := range map[string]asset.Relation{
		"a.cr3": asset.RelRawOriginal, "a.jpg": asset.RelJPEGOriginal,
		"a-2.png": asset.RelEditedVersion, "a-2.jpg": asset.RelJPEGOriginal, "a.png": asset.RelAlternative, "a-b.png": asset.RelAlternative,
	} {
		if got := MergeRelation(name); got != want {
			t.Errorf("MergeRelation(%q) = %s, want %s", name, got, want)
		}
	}
}

var (
	base = time.Date(2026, 7, 13, 12, 0, 0, 0, time.UTC)
	repo = id.Nth(900)
)

func cand(n int, name string, taken time.Time) Candidate {
	return Candidate{Asset: id.Nth(uint64(100 + n)), Item: id.Nth(uint64(200 + n)), Owner: 7, Filename: name, Taken: taken, Component: n}
}

func TestClustersDoNotTreatNumericSequenceAsEdits(t *testing.T) {
	cs := []Candidate{cand(0, "scan-001.jpg", base), cand(1, "scan-002.jpg", base.Add(time.Second)), cand(2, "scan-003.jpg", base.Add(2*time.Second))}
	if got := Clusters(cs); len(got) != 0 {
		t.Fatalf("a numeric sequence merged as edits: %+v", got)
	}
}

func TestClustersRequireTheUnsuffixedAnchor(t *testing.T) {
	cs := []Candidate{cand(0, "portrait.jpg", base), cand(1, "portrait-1.jpg", base.Add(time.Second)), cand(2, "portrait-2.jpg", base.Add(2*time.Second))}
	got := Clusters(cs)
	if len(got) != 1 || !got[0].HasAnchoredIteration || len(got[0].Members) != 3 || !got[0].Merges() {
		t.Fatalf("anchored edits: %+v", got)
	}
	if got := Clusters(cs[1:]); len(got) != 0 {
		t.Fatalf("iterations without their original clustered: %+v", got)
	}
}

func TestClustersKeepANumericRawJPEGPair(t *testing.T) {
	got := Clusters([]Candidate{cand(0, "DSC-001.CR3", base), cand(1, "DSC-001.JPG", base.Add(time.Second))})
	if len(got) != 1 || got[0].BaseName != "dsc-001" || len(got[0].Members) != 2 || !got[0].Merges() {
		t.Fatalf("raw+jpeg pair: %+v", got)
	}
	if MergeTarget(got[0].Members).Filename != "DSC-001.JPG" {
		t.Errorf("the merge target is not the JPEG: %+v", MergeTarget(got[0].Members))
	}
}

func TestClustersSplitOnTheGapAndByOwner(t *testing.T) {
	a, b := cand(0, "x.cr3", base), cand(1, "x.jpg", base.Add(StructuralGap))
	if got := Clusters([]Candidate{a, b}); len(got) != 1 {
		t.Errorf("a gap of exactly %v splits: %+v", StructuralGap, got)
	}
	b.Taken = base.Add(StructuralGap + time.Nanosecond)
	if got := Clusters([]Candidate{a, b}); len(got) != 0 {
		t.Errorf("a longer gap merges: %+v", got)
	}
	b.Taken, b.Owner = base.Add(time.Second), 8
	if got := Clusters([]Candidate{a, b}); len(got) != 0 {
		t.Errorf("two owners' files merge: %+v", got)
	}
	// a JPEG alone is not merged: no RAW, no anchored edit
	j := Clusters([]Candidate{cand(0, "y.jpg", base), cand(1, "y.jpg", base.Add(time.Second))})
	if len(j) != 1 || j[0].Merges() {
		t.Errorf("two plain JPEGs merge: %+v", j)
	}
}

// B22: the edited-version rule is decided on capture times only. A file whose
// capture time is not read joins nothing, whatever its upload time.
func TestDecideEditedPairUsesCaptureTimesOnly(t *testing.T) {
	orig, edit := cand(0, "X.jpg", base), cand(1, "X-2.jpg", base.Add(time.Second))
	if !DecideEditedPair(orig, edit) {
		t.Error("an original and its edit one second apart are not a pair")
	}
	far := edit
	far.Taken = base.Add(time.Minute)
	if DecideEditedPair(orig, far) {
		t.Error("an original and an edit a minute apart are a pair")
	}
	unread := edit
	unread.Taken = time.Time{}
	if DecideEditedPair(orig, unread) {
		t.Error("a file with no capture time is paired")
	}
	other := cand(2, "Y-2.jpg", base)
	if DecideEditedPair(orig, other) {
		t.Error("unrelated names are a pair")
	}
	foreign := edit
	foreign.Owner = 9
	if DecideEditedPair(orig, foreign) {
		t.Error("two owners' files are a pair")
	}
}

func TestDecideMerge(t *testing.T) {
	p, err := DecideMerge(nil)
	if err != nil || p.Skip || p.Keep != nil {
		t.Errorf("no membership: %+v, %v", p, err)
	}
	one := StackPosition{Stack: id.Nth(1), State: Burst, Position: 3}
	p, err = DecideMerge([]StackPosition{one})
	if err != nil || p.Skip || p.Keep == nil || *p.Keep != one {
		t.Errorf("one membership: %+v, %v", p, err)
	}
	p, err = DecideMerge([]StackPosition{one, {Stack: id.Nth(2), State: Manual}})
	if err != nil || !p.Skip || p.To != Burst {
		t.Errorf("two stacks: %+v, %v", p, err)
	}
}

func burstOf(n int, name string, taken time.Time, burstID string) BurstCandidate {
	return BurstCandidate{
		Item: id.Nth(uint64(300 + n)), Owner: 7, Repository: repo, Filename: name, Taken: taken,
		Upload: taken.Add(time.Hour), Camera: "Example Camera", BurstID: burstID,
	}
}

func TestBurstClustersPreferExactMetadata(t *testing.T) {
	got := BurstClusters([]BurstCandidate{
		burstOf(0, "IMG_1001.JPG", base, "burst-a"),
		burstOf(1, "IMG_1030.JPG", base.Add(3*time.Second), "burst-a"),
	})
	if len(got) != 1 || len(got[0].Members) != 2 || got[0].GroupKey != "exif:7:burst-a" {
		t.Fatalf("exact burst: %+v", got)
	}
}

func TestBurstClustersConservativeFilenameFallback(t *testing.T) {
	cs := []BurstCandidate{
		burstOf(0, "IMG_1001.JPG", base, ""),
		burstOf(1, "IMG_1002.JPG", base.Add(250*time.Millisecond), ""),
		burstOf(2, "IMG_1003.JPG", base.Add(500*time.Millisecond), ""),
	}
	got := BurstClusters(cs)
	if len(got) != 1 || len(got[0].Members) != 3 {
		t.Fatalf("fallback burst: %+v", got)
	}
	if want := fmt.Sprintf("time:7:example camera:img_:%d", base.UnixMilli()); got[0].GroupKey != want {
		t.Errorf("group key %q, want %q", got[0].GroupKey, want)
	}
	if got := BurstClusters(cs[:2]); len(got) != 0 {
		t.Errorf("two timestamp-only frames stack: %+v", got)
	}
	cs[2].Filename = "IMG_1005.JPG"
	if got := BurstClusters(cs); len(got) != 0 {
		t.Errorf("non-consecutive names stack: %+v", got)
	}
	noCamera := []BurstCandidate{burstOf(0, "IMG_1.JPG", base, ""), burstOf(1, "IMG_2.JPG", base, ""), burstOf(2, "IMG_3.JPG", base, "")}
	for i := range noCamera {
		noCamera[i].Camera = " "
	}
	if got := BurstClusters(noCamera); len(got) != 0 {
		t.Errorf("frames of no camera stack: %+v", got)
	}
}

func TestFilenameSequence(t *testing.T) {
	prefix, n, ok := filenameSequence("IMG_0042.CR3")
	if !ok || prefix != "img_" || n != 42 {
		t.Fatalf("IMG_0042.CR3: %q %d %v", prefix, n, ok)
	}
	if _, _, ok := filenameSequence("vacation.jpg"); ok {
		t.Error("a name without a number qualifies")
	}
	if _, _, ok := filenameSequence("0042.jpg"); ok {
		t.Error("a name that is only a number qualifies")
	}
}

// Property: every candidate is in at most one cluster, clusters are in group
// key order, and the members of a cluster share an owner.
func TestBurstClustersPartition(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for range 300 {
		var cs []BurstCandidate
		for i := range r.IntN(25) {
			name := fmt.Sprintf("IMG_%04d.JPG", 1000+r.IntN(40))
			bid := ""
			if r.IntN(3) == 0 {
				bid = fmt.Sprintf("b%d", r.IntN(3))
			}
			c := burstOf(i, name, base.Add(time.Duration(r.IntN(30))*300*time.Millisecond), bid)
			c.Owner = owner.UserID(1 + r.IntN(2))
			cs = append(cs, c)
		}
		seen := map[id.ID]bool{}
		var keys []string
		for _, cl := range BurstClusters(cs) {
			keys = append(keys, cl.GroupKey)
			for _, m := range cl.Members {
				if seen[m.Item] {
					t.Fatalf("item %s is in two clusters: %+v", m.Item, cs)
				}
				seen[m.Item] = true
				if m.Owner != cl.Members[0].Owner {
					t.Fatalf("cluster %s mixes owners", cl.GroupKey)
				}
			}
		}
		if !slices.IsSorted(keys) {
			t.Fatalf("clusters out of order: %v", keys)
		}
	}
}

func TestDecideBurst(t *testing.T) {
	two := BurstCluster{GroupKey: "exif:7:a", Members: []BurstCandidate{burstOf(0, "a.jpg", base, "a"), burstOf(1, "b.jpg", base, "a")}}
	p, err := DecideBurst(two, nil)
	if err != nil || p.Action != BurstNew || p.Create.To != Burst || p.Create.Kind != KindBurst || p.Create.GroupKey != "exif:7:a" ||
		p.Create.Cover != two.Members[0].Item || len(p.Create.Members) != 2 || p.Create.Owner != 7 || p.Create.Repository != repo {
		t.Errorf("new exif burst: %+v, %v", p, err)
	}
	short := BurstCluster{GroupKey: "time:7:c:img_:1", Members: two.Members}
	if p, err := DecideBurst(short, nil); err != nil || p.Action != BurstSkip {
		t.Errorf("a two-frame time burst: %+v, %v", p, err)
	}
	if p, err := DecideBurst(BurstCluster{GroupKey: "exif:7:a"}, nil); err != nil || p.Action != BurstSkip {
		t.Errorf("an empty cluster: %+v, %v", p, err)
	}
	// an existing key is extended with every frame, however few
	one := BurstCluster{GroupKey: "time:7:c:img_:1", Members: two.Members[:1]}
	p, err = DecideBurst(one, &Existing{Stack: Burst, ID: id.Nth(5), Next: 4})
	if err != nil || p.Action != BurstExtend || p.Stack != id.Nth(5) || p.First != 4 || len(p.Items) != 1 {
		t.Errorf("extend: %+v, %v", p, err)
	}
	// a stack that is not a burst never matches the key
	if _, err := DecideBurst(one, &Existing{Stack: Manual, ID: id.Nth(5)}); !Refused(err) {
		t.Errorf("a manual stack extended by detection: %v", err)
	}
}

func items(owner owner.UserID, repository id.ID, n int) []Item {
	var out []Item
	for i := range n {
		out = append(out, Item{ID: id.Nth(uint64(400 + i)), Owner: owner, Repository: repository})
	}
	return out
}

func TestDecideCreateManual(t *testing.T) {
	c, err := DecideCreateManual(Absent, items(7, repo, 3))
	if err != nil || c.To != Manual || c.Kind != KindManual || c.Cover != id.Nth(400) || len(c.Members) != 3 || c.Owner != 7 || c.GroupKey != "" {
		t.Fatalf("create: %+v, %v", c, err)
	}
	// fewer than two is the refusal of Absent x create-manual (amendment
	// 502), decided before the memberships, whatever stack a member is in
	for _, st := range Table.States() {
		for _, n := range []int{0, 1} {
			_, err := DecideCreateManual(st, items(7, repo, n))
			if !errors.Is(err, ErrTooFew) || !Refused(err) || errors.Is(err, ErrAlreadyStacked) {
				t.Errorf("%d items, existing %s: %v", n, st, err)
			}
			var r *table.Refusal
			if errors.As(err, &r) && (r.State != string(Absent) || r.Event != string(EvCreateManual)) {
				t.Errorf("%d items: refused by %s x %s, not Absent x create-manual", n, r.State, r.Event)
			}
		}
	}
	for _, st := range []State{Manual, Burst} {
		if _, err := DecideCreateManual(st, items(7, repo, 2)); !errors.Is(err, ErrAlreadyStacked) || !Refused(err) {
			t.Errorf("a member already in a %s stack: %v", st, err)
		}
	}
	// the cell steps alone (DESIGN 5.2 item 7; amendment 502): every item is
	// a member at its position, whatever its scope, and the first decides
	// the stack's; detaching or dissolving is the normalize taken after it
	mixed := items(7, repo, 3)
	mixed[1].Owner, mixed[2].Repository = 8, id.Nth(901)
	c, err = DecideCreateManual(Absent, mixed)
	if err != nil || c.To != Manual || c.Owner != 7 || c.Repository != repo || c.Cover != mixed[0].ID ||
		!slices.Equal(c.Members, []id.ID{mixed[0].ID, mixed[1].ID, mixed[2].ID}) {
		t.Errorf("mixed scopes: %+v, %v", c, err)
	}
	two := items(7, repo, 2)
	two[1].Owner = 8
	if c, err := DecideCreateManual(Absent, two); err != nil || len(c.Members) != 2 || errors.Is(err, ErrScopeDiffers) {
		t.Errorf("a foreign second item is the normalize's to dissolve, not the create's to refuse: %+v, %v", c, err)
	}
	// and the normalize from the state the create left detaches and dissolves
	row := Row{Kind: c.Kind, Owner: c.Owner, Repository: c.Repository, Cover: c.Cover}
	var ms []Member
	for i, it := range mixed {
		ms = append(ms, Member{Item: it.ID, Position: int64(i), Owner: it.Owner, Repository: it.Repository})
	}
	if p, err := DecideNormalize(row, ms); err != nil || p.From != Manual || p.To != Absent || !p.Dissolve ||
		!slices.Equal(p.Detach, []id.ID{mixed[1].ID, mixed[2].ID}) {
		t.Errorf("normalize after a mixed create: %+v, %v", p, err)
	}
}

func members(owner owner.UserID, repository id.ID, positions ...int64) []Member {
	var out []Member
	for i, p := range positions {
		out = append(out, Member{Item: id.Nth(uint64(500 + i)), Position: p, Owner: owner, Repository: repository})
	}
	return out
}

func TestDecideNormalizeCells(t *testing.T) {
	row := Row{ID: id.Nth(1), Kind: KindBurst, Owner: 7, Repository: repo, Cover: id.Nth(500)}

	// already normal: no write
	p, err := DecideNormalize(row, members(7, repo, 0, 1, 2))
	if err != nil || !p.Noop() || p.To != Burst {
		t.Errorf("normal stack: %+v, %v", p, err)
	}
	// gaps are compacted, a missing cover is repaired with the first member
	row2 := row
	row2.Cover = id.Nth(999)
	p, err = DecideNormalize(row2, members(7, repo, 2, 5, 9))
	if err != nil || p.Dissolve || len(p.Positions) != 3 || p.Cover != id.Nth(500) || p.To != Burst {
		t.Errorf("compaction: %+v, %v", p, err)
	}
	// out-of-scope members are detached
	ms := members(7, repo, 0, 1, 2)
	ms[1].Owner = 8
	ms[2].Repository = id.Nth(901)
	p, err = DecideNormalize(row, ms)
	if err != nil || !p.Dissolve || p.To != Absent || len(p.Detach) != 2 {
		t.Errorf("detach: %+v, %v", p, err)
	}
	// fewer than two members dissolve; none at all too
	for _, n := range []int{0, 1} {
		var ps []int64
		for i := range n {
			ps = append(ps, int64(i))
		}
		p, err = DecideNormalize(row, members(7, repo, ps...))
		if err != nil || !p.Dissolve || p.To != Absent {
			t.Errorf("%d members: %+v, %v", n, p, err)
		}
	}
	// no stack: the table refuses
	if _, err := DecideNormalize(Row{}, nil); !Refused(err) {
		t.Errorf("absent stack: %v", err)
	}
	// a stack of no owner keeps members of no owner
	none := Row{ID: id.Nth(2), Kind: KindManual, Cover: id.Nth(500)}
	if p, err := DecideNormalize(none, members(0, id.ID{}, 0, 1)); err != nil || p.Dissolve || !p.Noop() {
		t.Errorf("ownerless stack: %+v, %v", p, err)
	}
}

// Property (INV-22): applying a normalization plan to any set of members
// leaves no stack of fewer than two members, in-scope members only, positions
// 0..n-1 in the original order, a cover that is a member, and normalizing
// again changes nothing.
func TestNormalizeProperty(t *testing.T) {
	r := rand.New(rand.NewPCG(7, 11))
	for range 2000 {
		n := r.IntN(8)
		row := Row{ID: id.Nth(1), Kind: []Kind{KindManual, KindBurst}[r.IntN(2)], Owner: 7, Repository: repo}
		var ms []Member
		pos := int64(0)
		for i := range n {
			pos += int64(r.IntN(3))
			m := Member{Item: id.Nth(uint64(600 + i)), Position: pos, Owner: 7, Repository: repo}
			switch r.IntN(6) {
			case 0:
				m.Owner = 8
			case 1:
				m.Repository = id.Nth(901)
			}
			ms = append(ms, m)
		}
		if n > 0 && r.IntN(2) == 0 {
			row.Cover = ms[r.IntN(n)].Item
		}
		plan, err := DecideNormalize(row, ms)
		if err != nil {
			t.Fatalf("%+v %+v: %v", row, ms, err)
		}
		after, still := applyPlan(row, ms, plan)
		if plan.Dissolve != !still || (plan.To == Absent) != plan.Dissolve {
			t.Fatalf("plan %+v disagrees with its result", plan)
		}
		if !still {
			continue
		}
		if len(after) < 2 {
			t.Fatalf("a stack of %d members survives: %+v", len(after), plan)
		}
		for i, m := range after {
			if m.Position != int64(i) || m.Owner != row.Owner || m.Repository != row.Repository {
				t.Fatalf("member %d not normal: %+v", i, after)
			}
		}
		if !slices.ContainsFunc(after, func(m Member) bool { return m.Item == plan.coverOr(row) }) {
			t.Fatalf("the cover is not a member: %+v", plan)
		}
		again, err := DecideNormalize(Row{ID: row.ID, Kind: row.Kind, Owner: row.Owner, Repository: row.Repository, Cover: plan.coverOr(row)}, after)
		if err != nil || !again.Noop() {
			t.Fatalf("normalizing twice changes %+v: %v", again, err)
		}
	}
}

func (p NormalizePlan) coverOr(row Row) id.ID {
	if p.Cover.IsZero() {
		return row.Cover
	}
	return p.Cover
}

// applyPlan is the plan as the store applies it: detach, dissolve or
// reposition.
func applyPlan(_ Row, ms []Member, p NormalizePlan) ([]Member, bool) {
	var kept []Member
	for _, m := range ms {
		if !slices.Contains(p.Detach, m.Item) {
			kept = append(kept, m)
		}
	}
	if p.Dissolve {
		return nil, false
	}
	for _, rp := range p.Positions {
		for i := range kept {
			if kept[i].Item == rp.Item {
				kept[i].Position = rp.Position
			}
		}
	}
	return kept, true
}

func TestDecideRemoveMember(t *testing.T) {
	for _, k := range []Kind{KindManual, KindBurst} {
		row := Row{ID: id.Nth(1), Kind: k, Owner: 7, Repository: repo, Cover: id.Nth(500)}
		ms := members(7, repo, 0, 1, 2)
		// the stack keeps its state, even when one member is left: the
		// dissolution is normalize's (amendment 502)
		for _, n := range []int{3, 2} {
			p, err := DecideRemoveMember(row, ms[:n], id.Nth(500))
			if err != nil || p.Item != id.Nth(500) || p.To != StateOf(k) {
				t.Errorf("%s: remove from %d: %+v, %v", k, n, p, err)
			}
		}
		// an item that is no member: the old code returned without writing
		if _, err := DecideRemoveMember(row, ms, id.Nth(999)); !Refused(err) {
			t.Errorf("%s: a non-member: %v", k, err)
		}
	}
	// no stack at all
	if _, err := DecideRemoveMember(Row{}, nil, id.Nth(500)); !Refused(err) {
		t.Errorf("no stack: %v", err)
	}
}

func live(n int, owner owner.UserID, typ asset.Type, ident string) LiveRow {
	return LiveRow{Owner: owner, Asset: id.Nth(uint64(700 + n)), Type: typ, Item: id.Nth(uint64(800 + n)), Identifier: ident}
}

func TestLivePairs(t *testing.T) {
	got := LivePairs([]LiveRow{
		live(0, 7, asset.Photo, "A"), live(1, 7, asset.Video, "A"),
		live(2, 7, asset.Photo, "B"), live(3, 7, asset.Photo, "B"), live(4, 7, asset.Video, "B"), // ambiguous
		live(5, 7, asset.Photo, "C"),                               // no motion
		live(6, 8, asset.Photo, "A"), live(7, 8, asset.Video, "A"), // another owner's pair
		live(8, 7, asset.Video, "D\x00"), live(9, 7, asset.Photo, "D\x00"),
	})
	want := []LivePair{
		{Photo: id.Nth(700), Video: id.Nth(701), Identifier: "A"},
		{Photo: id.Nth(706), Video: id.Nth(707), Identifier: "A"},
		{Photo: id.Nth(709), Video: id.Nth(708), Identifier: "D"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("pairs\n got %+v\nwant %+v", got, want)
	}
}

func TestDecideLiveJoin(t *testing.T) {
	one := []StackPosition{{Stack: id.Nth(1), State: Burst}}
	if j, err := DecideLiveJoin(true, 0, nil); err != nil || !j.Skip {
		t.Errorf("same item: %+v, %v", j, err)
	}
	two := []StackPosition{{Stack: id.Nth(1), State: Burst}, {Stack: id.Nth(2), State: Manual}}
	if j, err := DecideLiveJoin(false, 2, two); err != nil || !j.Skip || j.To != Burst {
		t.Errorf("two stacked items: %+v, %v", j, err)
	}
	if j, err := DecideLiveJoin(false, 1, one); err != nil || j.Skip || len(j.Stacks) != 1 {
		t.Errorf("one stacked item: %+v, %v", j, err)
	}
	if j, err := DecideLiveJoin(false, 0, nil); err != nil || j.Skip || len(j.Stacks) != 0 {
		t.Errorf("none stacked: %+v, %v", j, err)
	}
}
