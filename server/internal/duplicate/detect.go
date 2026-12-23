package duplicate

import (
	"math/bits"
	"sort"
	"time"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
)

// PHashThreshold is the largest Hamming distance, in bits, between two 64-bit
// perceptual hashes that still counts as visually duplicate (legacy:
// PHashDuplicateThreshold).
const PHashThreshold = 6

// HashBits is the length of a stored perceptual hash vector.
const HashBits = 64

// Candidate is what detection reads of one photo with a stored perceptual hash:
// its facts for the recommendation and the 0/1 vector of the hash.
type Candidate struct {
	Asset    id.ID
	Owner    owner.UserID
	FileSize int64
	// Taken is the zero time when the capture time is unknown.
	Taken  time.Time
	Upload time.Time
	// Rating is 0 for none.
	Rating int64
	Vector []float32
}

// HashOf reconstructs the 64-bit hash from its stored 0/1 vector; ok is false
// for a vector of another length (legacy: phash.FromVector).
func HashOf(vec []float32) (hash uint64, ok bool) {
	if len(vec) != HashBits {
		return 0, false
	}
	for i := range HashBits {
		if vec[i] >= 0.5 {
			hash |= uint64(1) << uint(i)
		}
	}
	return hash, true
}

// Draft is one group detection found, before it has an identifier: the members
// in the order of the recommendation (the recommended keeper first) with their
// roles, and the edges that join them.
type Draft struct {
	Owner       owner.UserID
	Method      Method
	Recommended id.ID
	TotalSize   int64
	Members     []Member
	Edges       []Edge
}

// Result is the count of a detection run (the answer of the detect route).
type Result struct {
	Groups, Exact, PHash, Mixed, AssetsAffected int
}

// Count is the result of a run that found these groups.
func Count(drafts []Draft) Result {
	var r Result
	for _, d := range drafts {
		switch d.Method {
		case MethodExact:
			r.Exact++
		case MethodPHash:
			r.PHash++
		case MethodMixed:
			r.Mixed++
		}
		r.Groups++
		r.AssetsAffected += len(d.Members)
	}
	return r
}

// The hash is compared in chunks of chunkBits bits.
const (
	chunkBits = 16
	chunks    = HashBits / chunkBits
	// chunkRadius is how many bits the closest chunk of two hashes within
	// PHashThreshold bits can differ in, by the pigeonhole principle. near
	// probes a radius of 1.
	chunkRadius = PHashThreshold / chunks
)

// near calls found once for every pair i < j of hashes within PHashThreshold
// bits, with their distance. Such a pair has a chunk that differs in at most
// one bit, so each hash is compared only with those in the bucket of one of its
// chunks, or of that chunk with one bit flipped, and not with every other one.
func near(hashes []uint64, found func(i, j, dist int)) {
	type entry struct {
		hash uint64
		i    int
	}
	var buckets [chunks][][]entry
	for c := range buckets {
		buckets[c] = make([][]entry, 1<<chunkBits)
	}
	for j, h := range hashes {
		for c := range buckets {
			key := uint16(h >> (c * chunkBits))
			for bit := range chunkBits + 1 {
				// The shift by chunkBits is the chunk as it is: no bit flipped.
				for _, e := range buckets[c][key^uint16(1<<bit)] {
					diff := h ^ e.hash
					if dist := bits.OnesCount64(diff); dist <= PHashThreshold && firstNear(diff) == c {
						found(e.i, j, dist)
					}
				}
			}
			buckets[c][key] = append(buckets[c][key], entry{h, j})
		}
	}
}

// firstNear is the first chunk of the difference of two hashes with at most
// chunkRadius bits set: the one whose bucket reports the pair, so that a pair
// close in several chunks is found once. It is chunks when there is none.
func firstNear(diff uint64) int {
	for c := range chunks {
		if bits.OnesCount16(uint16(diff>>(c*chunkBits))) <= chunkRadius {
			return c
		}
	}
	return chunks
}

// before is the order of identifiers the stored edges and the final tiebreak
// use: their lower-case text, which is the byte order of the uuid.
func before(a, b id.ID) bool { return a.String() < b.String() }

// Detect builds the duplicate groups of the photos of one Repository: an edge
// joins two photos of one owner whose hashes are within PHashThreshold bits and
// that do not share a stack (stackOf maps an Asset to its presentation stack,
// or to its media item when it has none), a group is a connected component of
// edges, and it is recommended a keeper. The result is a function of the input:
// groups are ordered by their recommended keeper.
func Detect(cands []Candidate, stackOf map[id.ID]id.ID) []Draft {
	byAsset := make(map[id.ID]*Candidate, len(cands))
	items := make([]*Candidate, 0, len(cands)) // those with a hash, hashes[i] that of items[i]
	hashes := make([]uint64, 0, len(cands))
	for i := range cands {
		c := &cands[i]
		if _, dup := byAsset[c.Asset]; dup {
			continue
		}
		byAsset[c.Asset] = c
		if h, ok := HashOf(c.Vector); ok {
			items, hashes = append(items, c), append(hashes, h)
		}
	}
	if len(items) < 2 {
		return nil
	}

	var edges []Edge
	near(hashes, func(i, j, dist int) {
		x, y := items[i], items[j]
		if x.Owner != y.Owner || sameStack(x.Asset, y.Asset, stackOf) {
			return
		}
		a, b := x.Asset, y.Asset
		if before(b, a) {
			a, b = b, a
		}
		edges = append(edges, Edge{A: a, B: b, Method: MethodPHash, Distance: float64(dist), Confidence: 1.0 - float64(dist)/HashBits})
	})
	sort.Slice(edges, func(i, j int) bool {
		if edges[i].A != edges[j].A {
			return before(edges[i].A, edges[j].A)
		}
		return before(edges[i].B, edges[j].B)
	})
	if len(edges) == 0 {
		return nil
	}

	uf := newUnionFind()
	for _, e := range edges {
		uf.union(e.A, e.B)
	}
	type component struct {
		members []*Candidate
		edges   []Edge
		methods map[Method]bool
	}
	comps := map[id.ID]*component{}
	for _, e := range edges {
		root := uf.find(e.A)
		c := comps[root]
		if c == nil {
			c = &component{methods: map[Method]bool{}}
			comps[root] = c
		}
		c.edges = append(c.edges, e)
		c.methods[e.Method] = true
	}
	for _, a := range sortedAssets(byAsset) {
		root, ok := uf.findIfExists(a)
		if !ok {
			continue
		}
		if c := comps[root]; c != nil {
			c.members = append(c.members, byAsset[a])
		}
	}

	var out []Draft
	for _, c := range comps {
		if len(c.members) < 2 {
			continue
		}
		keeper := recommend(c.members)
		d := Draft{Owner: c.members[0].Owner, Method: componentMethod(c.methods), Recommended: keeper, Edges: c.edges}
		for _, m := range c.members {
			role := RoleCandidate
			if m.Asset == keeper {
				role = RoleKeeper
			}
			d.TotalSize += m.FileSize
			d.Members = append(d.Members, Member{Asset: m.Asset, Role: role, FileSize: m.FileSize})
		}
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool { return before(out[i].Recommended, out[j].Recommended) })
	return out
}

func sortedAssets(m map[id.ID]*Candidate) []id.ID {
	out := make([]id.ID, 0, len(m))
	for a := range m {
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool { return before(out[i], out[j]) })
	return out
}

// sameStack reports whether both Assets belong to the same non-empty stack.
func sameStack(a, b id.ID, stackOf map[id.ID]id.ID) bool {
	sa, okA := stackOf[a]
	sb, okB := stackOf[b]
	return okA && okB && sa == sb
}

// recommend picks the member most likely to be the user's preferred original
// and leaves members sorted in that order: the largest file first, then the
// highest rating, then the earliest capture time (the upload time when it is
// unknown), then the identifier (legacy: pickRecommendedKeeper).
func recommend(members []*Candidate) id.ID {
	sort.Slice(members, func(i, j int) bool {
		mi, mj := members[i], members[j]
		if mi.FileSize != mj.FileSize {
			return mi.FileSize > mj.FileSize
		}
		if mi.Rating != mj.Rating {
			return mi.Rating > mj.Rating
		}
		ti, tj := mi.Taken, mj.Taken
		if ti.IsZero() {
			ti = mi.Upload
		}
		if tj.IsZero() {
			tj = mj.Upload
		}
		if !ti.Equal(tj) {
			return ti.Before(tj)
		}
		return before(mi.Asset, mj.Asset)
	})
	return members[0].Asset
}

func componentMethod(methods map[Method]bool) Method {
	switch {
	case methods[MethodExact] && methods[MethodPHash]:
		return MethodMixed
	case methods[MethodExact]:
		return MethodExact
	default:
		return MethodPHash
	}
}

type unionFind struct {
	parent map[id.ID]id.ID
	rank   map[id.ID]int
}

func newUnionFind() *unionFind {
	return &unionFind{parent: map[id.ID]id.ID{}, rank: map[id.ID]int{}}
}

func (u *unionFind) find(x id.ID) id.ID {
	p, ok := u.parent[x]
	if !ok {
		u.parent[x] = x
		return x
	}
	if p == x {
		return x
	}
	root := u.find(p)
	u.parent[x] = root
	return root
}

func (u *unionFind) findIfExists(x id.ID) (id.ID, bool) {
	if _, ok := u.parent[x]; !ok {
		return id.ID{}, false
	}
	return u.find(x), true
}

func (u *unionFind) union(a, b id.ID) {
	ra, rb := u.find(a), u.find(b)
	if ra == rb {
		return
	}
	if u.rank[ra] < u.rank[rb] {
		ra, rb = rb, ra
	}
	u.parent[rb] = ra
	if u.rank[ra] == u.rank[rb] {
		u.rank[ra]++
	}
}
