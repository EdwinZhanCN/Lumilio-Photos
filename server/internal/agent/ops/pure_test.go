package ops

import (
	"math/bits"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/cloudwego/eino/schema"

	"lumilio.dev/server/internal/agent"
	agentcompose "lumilio.dev/server/internal/agent/compose"
	"lumilio.dev/server/internal/kernel/id"
)

func nth(n int) []id.ID {
	out := make([]id.ID, n)
	for i := range out {
		out[i] = id.Nth(uint64(i + 1))
	}
	return out
}

// TestClusterHashes: pairs within the threshold that share a 16-bit chunk
// join, transitively; a pair past the threshold, or within it but sharing no
// chunk (the old bucketing), stays apart; groups come in first-member order.
func TestClusterHashes(t *testing.T) {
	const base = uint64(0x1234_5678_9abc_def0)
	near := base ^ 0b111                         // 3 bits off, three chunks shared
	nearer := near ^ (1 << 20)                   // 1 bit from near, 4 from base
	far := base ^ 0xffff_0000                    // 16 bits off
	spread := base ^ (1 | 1<<16 | 1<<32 | 1<<48) // 4 bits off, no chunk shared
	got := clusterHashes([]uint64{far, base, near, spread, nearer}, 6)
	want := [][]int{{0}, {1, 2, 4}, {3}}
	if !slices.EqualFunc(got, want, slices.Equal[[]int]) {
		t.Fatalf("clusters: %v want %v", got, want)
	}
	if got := clusterHashes(nil, 6); len(got) != 0 {
		t.Fatalf("no hashes: %v", got)
	}
}

// TestClusterHashesPartition: for random hashes, the groups partition the
// indices, and every pair within the threshold that shares a chunk is in one
// group (the invariant of the union-find).
func TestClusterHashesPartition(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for range 200 {
		n := r.IntN(12)
		hs := make([]uint64, n)
		seed := r.Uint64()
		for i := range hs {
			hs[i] = seed
			for range r.IntN(10) {
				hs[i] ^= 1 << r.IntN(64)
			}
		}
		groups := clusterHashes(hs, 6)
		of := make([]int, n)
		seen := 0
		for g, members := range groups {
			for _, i := range members {
				of[i] = g
				seen++
			}
		}
		if seen != n {
			t.Fatalf("not a partition of %d: %v", n, groups)
		}
		for i := range hs {
			for j := i + 1; j < n; j++ {
				if bits.OnesCount64(hs[i]^hs[j]) <= 6 && sharesChunk(hs[i], hs[j]) && of[i] != of[j] {
					t.Fatalf("%x and %x apart: %v", hs[i], hs[j], groups)
				}
			}
		}
	}
}

func sharesChunk(a, b uint64) bool {
	for c := range 4 {
		if uint16(a>>(c*16)) == uint16(b>>(c*16)) {
			return true
		}
	}
	return false
}

// TestDedupeByPHash: the earliest keep members of each cluster stay, in ref
// order, and members without a hash are kept.
func TestDedupeByPHash(t *testing.T) {
	ids := nth(5)
	const h = uint64(0xdead_beef_0000_0000)
	hashes := map[id.ID]uint64{ids[0]: h ^ 1, ids[1]: 0x0f0f_0f0f_0f0f_0f0f, ids[2]: h, ids[4]: h ^ 2}
	kept, clusters, removed := dedupeByPHash(ids, hashes, 1)
	if !slices.Equal(kept, []id.ID{ids[0], ids[1], ids[3]}) || clusters != 1 || removed != 2 {
		t.Fatalf("keep 1: %v %d %d", kept, clusters, removed)
	}
	kept, _, removed = dedupeByPHash(ids, hashes, 2)
	if !slices.Equal(kept, []id.ID{ids[0], ids[1], ids[2], ids[3]}) || removed != 1 {
		t.Fatalf("keep 2: %v %d", kept, removed)
	}
	if kept, _, _ := dedupeByPHash(ids, hashes, 0); len(kept) != 3 {
		t.Fatalf("keep 0 is keep 1: %v", kept)
	}
}

// TestKeepQuality: the members at or above the interpolated percentile of the
// scored members, in order; unscored members dropped.
func TestKeepQuality(t *testing.T) {
	ids := nth(5)
	score := map[id.ID]float32{ids[0]: 0.1, ids[1]: 0.9, ids[2]: 0.5, ids[4]: 0.7}
	kept, cut, scored := keepQuality(ids, score, 50)
	if scored != 4 || cut != 0.6 || !slices.Equal(kept, []id.ID{ids[1], ids[4]}) {
		t.Fatalf("p50: %v %v %d", kept, cut, scored)
	}
	kept, _, _ = keepQuality(ids, score, 0)
	if !slices.Equal(kept, []id.ID{ids[0], ids[1], ids[2], ids[4]}) {
		t.Fatalf("p0 keeps every scored member: %v", kept)
	}
	if kept, _, scored := keepQuality(ids, nil, 50); kept != nil || scored != 0 {
		t.Fatalf("nothing scored: %v %d", kept, scored)
	}
}

// TestCombineSnapshots: union in operand order without repeats; intersect and
// diff in the first operand's order.
func TestCombineSnapshots(t *testing.T) {
	ids := nth(5)
	a := agent.Ref{AssetIDs: []id.ID{ids[3], ids[0], ids[1]}}
	b := agent.Ref{AssetIDs: []id.ID{ids[1], ids[4], ids[3]}}
	cases := map[string][]id.ID{
		"union":     {ids[3], ids[0], ids[1], ids[4]},
		"intersect": {ids[3], ids[1]},
		"diff":      {ids[0]},
	}
	for op, want := range cases {
		if got := combineSnapshots(op, []agent.Ref{a, b}); !slices.Equal(got, want) {
			t.Errorf("%s: %v want %v", op, got, want)
		}
	}
	if got := combineSnapshots("intersect", []agent.Ref{a, b, {}}); got == nil || len(got) != 0 {
		t.Errorf("intersect with an empty operand: %#v", got)
	}
}

// TestBucketTimes: the counts sum to the members, labels are days under ~90
// days and months past it, and a single instant is one bucket.
func TestBucketTimes(t *testing.T) {
	day := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	short := []time.Time{day.AddDate(0, 0, 9), day, day.AddDate(0, 0, 5), day.AddDate(0, 0, 1)}
	got := bucketTimes(short, 3)
	if len(got) != 3 || got[0].Bucket != "2026-01-01" || got[0].Count != 2 || got[1].Count != 1 || got[2].Count != 1 || got[1].Bucket != "2026-01-04" {
		t.Fatalf("days: %+v", got)
	}
	long := []time.Time{day, day.AddDate(1, 0, 0)}
	if got := bucketTimes(long, 20); len(got) != maxSampleBuckets || got[0].Bucket != "2026-01" || got[0].Count+got[len(got)-1].Count != 2 {
		t.Fatalf("months: %+v", got)
	}
	if got := bucketTimes([]time.Time{day, day}, 4); len(got) != 1 || got[0].Count != 2 {
		t.Fatalf("one instant: %+v", got)
	}
	if got := bucketTimes(nil, 4); got != nil {
		t.Fatalf("none: %+v", got)
	}
}

// TestSampling: both samplers keep the members' order and take n of them.
func TestSampling(t *testing.T) {
	ids := nth(10)
	if got := sampleSpread(ids, 4); !slices.Equal(got, []id.ID{ids[0], ids[2], ids[5], ids[7]}) {
		t.Fatalf("spread: %v", got)
	}
	reverse := func(n int) []int {
		out := make([]int, n)
		for i := range out {
			out[i] = n - 1 - i
		}
		return out
	}
	if got := sampleRandom(ids, 3, reverse); !slices.Equal(got, []id.ID{ids[7], ids[8], ids[9]}) {
		t.Fatalf("random: %v", got)
	}
	if got := sampleRandom(ids, 20, reverse); !slices.Equal(got, ids) {
		t.Fatalf("more than there are: %v", got)
	}
}

// TestSummarize: the facets the old Build answered from the blocks.
func TestSummarize(t *testing.T) {
	from := time.Date(2025, 3, 1, 0, 0, 0, 0, time.UTC)
	rows := func(kv ...any) agentcompose.Facet {
		f := agentcompose.Facet{OK: true, Rows: []agentcompose.FacetCount{}}
		for i := 0; i < len(kv); i += 2 {
			f.Rows = append(f.Rows, agentcompose.FacetCount{Name: kv[i].(string), Count: int64(kv[i+1].(int))})
		}
		return f
	}
	got := summarize(Facets{Count: 10}, agentcompose.FacetRead{
		Total: 10, Liked: 2, From: from, To: from.AddDate(0, 1, 0), Dated: true, OffsetMinutes: -300, Granularity: "day",
		Histogram: rows("2025-03-01", 10), Types: rows("PHOTO", 9, "VIDEO", 1),
		Places: rows("  ", 3, "Paris", 2), People: agentcompose.Facet{}, Cameras: rows(),
		Ratings: rows("0", 8, "5", 2), Quality: agentcompose.QualityRow{OK: true, Scored: 4, P25: 0.123, P50: 0.55, P75: 0.749, P90: 0.95},
	})
	if got.LikedCount != 2 || got.DateRange == nil || *got.DateRange.OffsetMinutes != -300 || len(got.Histogram) != 1 {
		t.Fatalf("overview: %+v", got)
	}
	if got.Types["PHOTO"] != 9 || got.Types["VIDEO"] != 1 {
		t.Fatalf("types: %+v", got.Types)
	}
	if len(got.TopPlaces) != 1 || got.TopPlaces[0] != (NameCount{Name: "Paris", Count: 2}) {
		t.Fatalf("places: %+v", got.TopPlaces)
	}
	if got.TopPeople != nil || got.Cameras != nil {
		t.Fatalf("a failed or empty facet is left out: %+v %+v", got.TopPeople, got.Cameras)
	}
	if !slices.Equal(got.RatingDist, []int{8, 0, 0, 0, 0, 2}) {
		t.Fatalf("ratings: %v", got.RatingDist)
	}
	if q := got.Quality; q == nil || q.Scored != 4 || q.Unscored != 6 || q.P25 != 0.1 || q.P75 != 0.7 {
		t.Fatalf("quality: %+v", got.Quality)
	}
	if d := ratingDist(rows("0", 5)); d != nil {
		t.Fatalf("only unrated: %v", d)
	}
	empty := summarize(Facets{Count: 3}, agentcompose.FacetRead{Total: 3})
	if empty.DateRange != nil || empty.Histogram != nil || empty.Types != nil || empty.Quality != nil {
		t.Fatalf("nothing read: %+v", empty)
	}
	f, err := facetsOf(0, func() (agentcompose.FacetRead, error) {
		t.Fatal("an empty ref read")
		return agentcompose.FacetRead{}, nil
	})
	if err != nil || f.Count != 0 {
		t.Fatalf("empty ref: %+v %v", f, err)
	}
}

func msgs(texts ...string) []*schema.Message {
	out := make([]*schema.Message, 0, len(texts))
	for _, s := range texts {
		out = append(out, schema.UserMessage(s))
	}
	return out
}

// TestConversations: a history lives ConversationTTL after its last access,
// each read moving that instant; the sweep deletes only the expired ones; a
// replace drops system messages.
func TestConversations(t *testing.T) {
	c := NewConversations()
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	c.Replace(1, "a", append([]*schema.Message{schema.SystemMessage("sys")}, msgs("hi")...), t0)
	c.Replace(2, "a", msgs("bob"), t0)
	c.Replace(1, "b", msgs("later"), t0.Add(time.Hour))
	if got := c.Messages(1, "a", t0.Add(ConversationTTL)); len(got) != 1 || got[0].Content != "hi" {
		t.Fatalf("at the TTL: %+v", got)
	}
	if got := c.Messages(3, "a", t0); got != nil {
		t.Fatalf("another user's thread: %+v", got)
	}
	// 1/a was read at t0+TTL; 2/a not since t0; 1/b written at t0+1h.
	at := t0.Add(ConversationTTL + time.Hour + time.Nanosecond)
	if n := c.Sweep(at); n != 2 {
		t.Fatalf("swept %d, want 2 (2/a and 1/b)", n)
	}
	if got := c.Messages(1, "a", at); len(got) != 1 {
		t.Fatalf("a read history was swept: %+v", got)
	}
	if got := c.Messages(1, "b", at); got != nil {
		t.Fatalf("an expired history was read: %+v", got)
	}
	if got := c.Messages(1, "a", at.Add(ConversationTTL+time.Nanosecond)); got != nil {
		t.Fatalf("past the TTL a read is empty: %+v", got)
	}
}

// TestRegistry: a run is live from its register to its delete; a cancel
// request is seen once made and answers the cancel function once.
func TestRegistry(t *testing.T) {
	r := NewRegistry()
	run := id.Nth(7)
	if r.Live(1, "t", run) || r.CancelRequested(1, "t", run) {
		t.Fatal("an unknown run is live")
	}
	if _, ok := r.RequestCancel(1, "t", run); ok {
		t.Fatal("an unknown run took a cancel")
	}
	r.Register(1, "t", run, nil)
	if !r.Live(1, "t", run) || r.Live(2, "t", run) {
		t.Fatal("registration is the user's")
	}
	if _, ok := r.RequestCancel(1, "t", run); !ok || !r.CancelRequested(1, "t", run) {
		t.Fatal("the cancel request was not kept")
	}
	r.Delete(1, "t", run)
	if r.Live(1, "t", run) {
		t.Fatal("a deleted run is live")
	}
}
