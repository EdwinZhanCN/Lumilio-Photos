package people

import (
	"slices"
	"testing"
)

// The recognition decision (DESIGN 6.6, amendment 564), its steps one by one
// and as properties. Vectors lie in the plane of the first two axes, so the
// similarity of two unit ones is the cosine of the angle between them.

func v2(x, y float32) []float32 { return []float32{x, y, 0, 0} }

func fv(id FaceID, cluster ClusterID, conf float64, size int64, emb []float32) FaceVector {
	return FaceVector{ID: id, Embedding: emb, Confidence: conf, Size: size, Cluster: cluster}
}

func ids(rows []FaceVector) []FaceID {
	var out []FaceID
	for _, r := range rows {
		out = append(out, r.ID)
	}
	return out
}

// The distance cut: a face at exactly MaxDistance is a neighbour, one just
// beyond is not, and self is left out.
func TestNeighbourhoodDistanceCutAndSelf(t *testing.T) {
	q := []float32{1, 0, 0, 0}
	edge := fv(2, 0, 0.9, 0, []float32{1, 1, 1, 1})     // similarity exactly 0.5
	beyond := fv(3, 0, 0.9, 0, []float32{1, 1, 1, 1.1}) // just below
	self := fv(4, 0, 0.9, 0, v2(1, 0))
	if Similarity(edge.Embedding, q) != minSimilarity {
		t.Fatalf("the edge face is at %v", Similarity(edge.Embedding, q))
	}
	nb, rows := Neighbourhood([]FaceVector{edge, beyond, self, fv(5, 0, 0.9, 0, v2(1, 0))}, 4, q)
	if got := ids(rows); !slices.Equal(got, []FaceID{5, 2}) {
		t.Errorf("rows %v, want 5 2", got)
	}
	if len(nb) != 2 || nb[5] != 1 || nb[2] != 0.5 {
		t.Errorf("edges %v, want 5 at 1 and 2 at 0.5", nb)
	}
}

// The order and its tie-breaks: similarity, then confidence, size, lower id;
// the limit keeps the first NeighborLimit.
func TestNeighbourhoodOrderAndLimit(t *testing.T) {
	q := v2(1, 0)
	faces := []FaceVector{
		fv(9, 0, 0.8, 10, v2(0.8, 0.6)), // further
		fv(8, 0, 0.8, 10, v2(1, 0)),     // equal to 7 but a higher id
		fv(7, 0, 0.8, 10, v2(1, 0)),
		fv(6, 0, 0.8, 20, v2(1, 0)), // larger
		fv(5, 0, 0.9, 1, v2(1, 0)),  // more confident
	}
	_, rows := Neighbourhood(faces, 0, q)
	if got := ids(rows); !slices.Equal(got, []FaceID{5, 6, 7, 8, 9}) {
		t.Errorf("order %v, want 5 6 7 8 9", got)
	}
	var many []FaceVector
	for i := range NeighborLimit + 3 {
		many = append(many, fv(FaceID(100+i), 0, 0.9, 0, v2(1, 0)))
	}
	nb, rows := Neighbourhood(many, 0, q)
	if len(nb) != NeighborLimit || len(rows) != NeighborLimit || rows[NeighborLimit-1].ID != FaceID(100+NeighborLimit-1) {
		t.Errorf("%d edges, %d rows, last %v: want the %d lowest ids", len(nb), len(rows), rows[len(rows)-1].ID, NeighborLimit)
	}
}

// With no kept neighbour in a person, the nearest face in a person within the
// distance is an added edge, not a row; with one kept, none is added.
func TestNeighbourhoodAddsTheNearestFaceInAPerson(t *testing.T) {
	q := v2(1, 0)
	var faces []FaceVector
	for i := 1; i <= NeighborLimit; i++ {
		faces = append(faces, fv(FaceID(i), 0, 0.9, 0, v2(1, 0)))
	}
	faces = append(faces, fv(40, 8, 0.9, 0, v2(0.6, 0.8)), fv(41, 9, 0.9, 0, v2(0.8, 0.6)), fv(42, 7, 0.9, 0, v2(0, 1)))
	nb, rows := Neighbourhood(faces, 0, q)
	if len(rows) != NeighborLimit || len(nb) != NeighborLimit+1 {
		t.Fatalf("%d rows, %d edges", len(rows), len(nb))
	}
	if nb[41] != ClampSimilarity(float32(Similarity(v2(0.8, 0.6), q))) {
		t.Errorf("the nearest face in a person is not added: %v", nb)
	}
	if _, ok := nb[40]; ok {
		t.Error("a farther face in a person was added")
	}
	nb, _ = Neighbourhood(append([]FaceVector{fv(50, 3, 0.95, 0, v2(1, 0))}, faces...), 0, q)
	if len(nb) != NeighborLimit {
		t.Errorf("%d edges: a kept neighbour in a person adds nothing", len(nb))
	}
	nb, _ = Neighbourhood([]FaceVector{fv(42, 7, 0.9, 0, v2(0, 1))}, 0, q)
	if len(nb) != 0 {
		t.Errorf("a face in a person beyond the distance is an edge: %v", nb)
	}
}

func TestPlanNodes(t *testing.T) {
	planned := []Node{{ID: 3, Embedding: v2(1, 0), Neighbors: map[FaceID]float32{1: 0.9}}}
	recent := []FaceVector{fv(3, 0, 0.9, 0, v2(1, 0)), fv(6, 0, 0.9, 0, v2(1, 0)), fv(7, 5, 0.9, 0, v2(1, 0))}
	for _, mode := range []RecognitionMode{RecognizeAll, RecognizeCore, RecognizeJoin} {
		nodes := PlanNodes(planned, recent, mode)
		nodes[3].Neighbors[9] = 0.7
		if _, ok := planned[0].Neighbors[9]; ok {
			t.Fatalf("mode %d: the plan's edges were changed", mode)
		}
		if len(nodes) != 3 || len(nodes[3].Neighbors) != 2 || len(nodes[6].Neighbors) != 0 || nodes[6].Neighbors == nil {
			t.Errorf("mode %d: nodes %+v", mode, nodes)
		}
		if !nodes[3].Candidate {
			t.Errorf("mode %d: the planned face is not a candidate", mode)
		}
		if nodes[6].Candidate != (mode == RecognizeAll) {
			t.Errorf("mode %d: a recent face in no person is a candidate: %v", mode, nodes[6].Candidate)
		}
		if nodes[7].Candidate {
			t.Errorf("mode %d: a recent face in a person is a candidate", mode)
		}
	}
}

func TestLinkAndKnown(t *testing.T) {
	nodes := map[FaceID]*Node{
		1: {ID: 1, Embedding: v2(1, 0), Neighbors: map[FaceID]float32{}},
		2: {ID: 2, Embedding: v2(1, 0), Neighbors: map[FaceID]float32{20: 0.6}},
		3: {ID: 3, Embedding: v2(0, 1), Neighbors: map[FaceID]float32{1: 0.7}},
	}
	Link(nodes)
	if nodes[1].Neighbors[2] != 1 || nodes[2].Neighbors[1] != 1 {
		t.Errorf("an unknown near edge is not added both ways: %v %v", nodes[1].Neighbors, nodes[2].Neighbors)
	}
	if nodes[1].Neighbors[3] != 0.7 {
		t.Errorf("a known edge is not made symmetric: %v", nodes[1].Neighbors)
	}
	if _, ok := nodes[2].Neighbors[3]; ok {
		t.Errorf("an edge beyond the distance: %v", nodes[2].Neighbors)
	}
	if got := Known(nodes); !slices.Equal(got, []FaceID{1, 2, 3, 20}) {
		t.Errorf("known %v", got)
	}
}

// Property: Link makes every edge between nodes symmetric, keeps every known
// edge, and adds only edges of at least the recognition similarity.
func TestLinkProperty(t *testing.T) {
	r := newRng(11)
	for range 300 {
		n := 2 + r.Intn(6)
		nodes := map[FaceID]*Node{}
		known := map[[2]FaceID]bool{}
		for i := 1; i <= n; i++ {
			emb := []float32{float32(r.Intn(100)) / 100, float32(r.Intn(100)) / 100, float32(r.Intn(100)-50) / 100}
			nodes[FaceID(i)] = &Node{ID: FaceID(i), Embedding: emb, Neighbors: map[FaceID]float32{}}
		}
		for i := 1; i <= n; i++ {
			for j := 1; j <= n; j++ {
				if i != j && r.Intn(4) == 0 {
					nodes[FaceID(i)].Neighbors[FaceID(j)] = float32(r.Intn(100)) / 100
					known[[2]FaceID{FaceID(i), FaceID(j)}] = true
				}
			}
		}
		Link(nodes)
		for a, na := range nodes {
			for b, s := range na.Neighbors {
				if back, ok := nodes[b].Neighbors[a]; !ok || back != s {
					t.Fatalf("edge %d-%d is not symmetric: %v, %v", a, b, s, back)
				}
				if !known[[2]FaceID{a, b}] && !known[[2]FaceID{b, a}] && float64(s) < minSimilarity {
					t.Fatalf("edge %d-%d added below the recognition similarity: %v", a, b, s)
				}
			}
		}
		for e := range known {
			if _, ok := nodes[e[0]].Neighbors[e[1]]; !ok {
				t.Fatalf("known edge %v dropped", e)
			}
		}
	}
}

// cand is a candidate node with its edges.
func cand(id FaceID, conf float64, size int64, nb map[FaceID]float32) *Node {
	return &Node{ID: id, Candidate: true, Confidence: conf, Size: size, Neighbors: nb}
}

func nodesOf(ns ...*Node) map[FaceID]*Node {
	out := map[FaceID]*Node{}
	for _, n := range ns {
		out[n.ID] = n
	}
	return out
}

type cl = map[FaceID]ClusterID

// DecideRecognition, case by case (recognition.go:254-317).
func TestDecideRecognition(t *testing.T) {
	near := map[FaceID]float32{10: 0.6, 11: 0.8}
	for _, tc := range []struct {
		name      string
		nodes     map[FaceID]*Node
		clusterOf cl
		mode      RecognitionMode
		want      Recognition
	}{
		{"a core face founds", nodesOf(cand(1, 0.9, 0, near)), cl{}, RecognizeCore,
			Recognition{Actions: []Action{{Face: 1, Cluster: -1, Similarity: 1, Found: true, Confidence: 0.9}}}},
		{"a core face joins its nearest neighbour's person", nodesOf(cand(1, 0.9, 0, near)), cl{10: 4, 11: 5}, RecognizeCore,
			Recognition{Actions: []Action{{Face: 1, Cluster: 5, Similarity: 0.8}}}},
		{"a tie goes to the lower face id", nodesOf(cand(1, 0.9, 0, map[FaceID]float32{11: 0.8, 10: 0.8})), cl{10: 4, 11: 5}, RecognizeAll,
			Recognition{Actions: []Action{{Face: 1, Cluster: 4, Similarity: 0.8}}}},
		{"a face in a person is left", nodesOf(cand(1, 0.9, 0, near)), cl{1: 3, 10: 4}, RecognizeAll, Recognition{}},
		{"a node that is no candidate is not decided", nodesOf(&Node{ID: 1, Confidence: 0.9, Neighbors: near}), cl{10: 4}, RecognizeAll, Recognition{}},
		{"too few neighbours, core: deferred, no action", nodesOf(cand(1, 0.9, 0, map[FaceID]float32{10: 0.6})), cl{10: 4}, RecognizeCore,
			Recognition{Deferred: true}},
		{"too few neighbours, all: joins after", nodesOf(cand(1, 0.9, 0, map[FaceID]float32{10: 0.6})), cl{10: 4}, RecognizeAll,
			Recognition{Actions: []Action{{Face: 1, Cluster: 4, Similarity: 0.6}}}},
		{"too few neighbours, none in a person: nothing", nodesOf(cand(1, 0.9, 0, map[FaceID]float32{10: 0.6})), cl{}, RecognizeAll, Recognition{}},
		{"join joins a core face", nodesOf(cand(1, 0.9, 0, near)), cl{10: 4}, RecognizeJoin,
			Recognition{Actions: []Action{{Face: 1, Cluster: 4, Similarity: 0.6}}}},
		{"join never founds", nodesOf(cand(1, 0.9, 0, near)), cl{}, RecognizeJoin, Recognition{}},
		{"no mode decides nothing", nodesOf(cand(1, 0.9, 0, near)), cl{}, 0, Recognition{}},
		{"all: a deferred face joins a person founded earlier in the decision",
			nodesOf(cand(1, 0.95, 0, map[FaceID]float32{2: 0.9, 3: 0.8}), cand(2, 0.9, 0, map[FaceID]float32{1: 0.9}), cand(3, 0.9, 0, map[FaceID]float32{1: 0.8})),
			cl{}, RecognizeAll,
			Recognition{Actions: []Action{
				{Face: 1, Cluster: -1, Similarity: 1, Found: true, Confidence: 0.95},
				{Face: 2, Cluster: -1, Similarity: 0.9},
				{Face: 3, Cluster: -1, Similarity: 0.8},
			}}},
		{"core: the same faces found one and defer the rest",
			nodesOf(cand(1, 0.95, 0, map[FaceID]float32{2: 0.9, 3: 0.8}), cand(2, 0.9, 0, map[FaceID]float32{1: 0.9}), cand(3, 0.9, 0, map[FaceID]float32{1: 0.8})),
			cl{}, RecognizeCore,
			Recognition{Actions: []Action{{Face: 1, Cluster: -1, Similarity: 1, Found: true, Confidence: 0.95}}, Deferred: true}},
		{"best first: confidence, then size, then the lower id; two founded get -1, -2",
			nodesOf(
				cand(4, 0.9, 5, map[FaceID]float32{20: 0.9, 21: 0.9}),
				cand(3, 0.9, 5, map[FaceID]float32{22: 0.9, 23: 0.9}),
				cand(2, 0.9, 9, map[FaceID]float32{4: 0.9, 3: 0.9}),
				cand(1, 0.8, 99, map[FaceID]float32{4: 0.7, 24: 0.7}),
			),
			cl{}, RecognizeAll,
			Recognition{Actions: []Action{
				{Face: 2, Cluster: -1, Similarity: 1, Found: true, Confidence: 0.9},
				{Face: 3, Cluster: -2, Similarity: 1, Found: true, Confidence: 0.9},
				{Face: 4, Cluster: -3, Similarity: 1, Found: true, Confidence: 0.9},
				{Face: 1, Cluster: -3, Similarity: 0.7},
			}}},
	} {
		got := DecideRecognition(tc.nodes, tc.clusterOf, tc.mode)
		if !slices.Equal(got.Actions, tc.want.Actions) || got.Deferred != tc.want.Deferred {
			t.Errorf("%s:\n got %+v\nwant %+v", tc.name, got, tc.want)
		}
	}
}

// The decision updates clusterOf as it goes, so a caller sees each decided
// face's person, a placeholder for a founded one.
func TestDecideRecognitionUpdatesClusterOf(t *testing.T) {
	clusterOf := cl{10: 4}
	DecideRecognition(nodesOf(cand(1, 0.9, 0, map[FaceID]float32{10: 0.6, 11: 0.5}), cand(2, 0.8, 0, map[FaceID]float32{12: 0.9, 13: 0.9})), clusterOf, RecognizeAll)
	if clusterOf[1] != 4 || clusterOf[2] != -1 {
		t.Errorf("clusterOf %v", clusterOf)
	}
}

// Property: over random decisions, every action is of a candidate in no
// person before it, each face acts at most once, a join is to the person of
// its nearest neighbour in one at the time (highest similarity, lower id),
// RecognizeJoin never founds, RecognizeCore never joins a face with fewer than
// MinFaces-1 neighbours and reports Deferred exactly when it left one, and
// placeholders count down from -1.
func TestDecideRecognitionProperty(t *testing.T) {
	r := newRng(29)
	for range 2000 {
		mode := []RecognitionMode{RecognizeAll, RecognizeCore, RecognizeJoin}[r.Intn(3)]
		nodes := map[FaceID]*Node{}
		start := cl{}
		n := 1 + r.Intn(6)
		for i := 1; i <= n; i++ {
			nb := map[FaceID]float32{}
			for range r.Intn(4) {
				nb[FaceID(1+r.Intn(12))] = float32(r.Intn(5)) / 4
			}
			delete(nb, FaceID(i))
			nodes[FaceID(i)] = &Node{ID: FaceID(i), Candidate: r.Intn(5) != 0, Confidence: float64(r.Intn(3)) / 2, Size: int64(r.Intn(3)), Neighbors: nb}
		}
		for f := FaceID(1); f <= 12; f++ {
			if r.Intn(3) == 0 {
				start[f] = ClusterID(10 + r.Intn(3))
			}
		}
		clusterOf := cl{}
		for k, v := range start {
			clusterOf[k] = v
		}
		got := DecideRecognition(nodes, clusterOf, mode)

		sim := cl{}
		for k, v := range start {
			sim[k] = v
		}
		seen := map[FaceID]bool{}
		next := ClusterID(-1)
		for _, a := range got.Actions {
			nd := nodes[a.Face]
			if nd == nil || !nd.Candidate || sim[a.Face] != 0 || seen[a.Face] {
				t.Fatalf("mode %d: an action on a face that may not act: %+v in %+v", mode, a, got)
			}
			seen[a.Face] = true
			if a.Found {
				if mode == RecognizeJoin || a.Cluster != next || a.Similarity != 1 {
					t.Fatalf("mode %d: a founding %+v (next placeholder %d)", mode, a, next)
				}
				next--
			} else {
				if mode == RecognizeCore && len(nd.Neighbors)+1 < MinFaces {
					t.Fatalf("core joined a face with too few neighbours: %+v", a)
				}
				best, bestFace, bestCluster := float32(-1), FaceID(0), ClusterID(0)
				for f, s := range nd.Neighbors {
					if c := sim[f]; c != 0 && (s > best || s == best && f < bestFace) {
						best, bestFace, bestCluster = s, f, c
					}
				}
				if a.Cluster != bestCluster || a.Similarity != best {
					t.Fatalf("mode %d: joined %+v, want the person %d of face %d at %v", mode, a, bestCluster, bestFace, best)
				}
			}
			sim[a.Face] = a.Cluster
		}
		if mode == RecognizeCore {
			left := false
			for _, nd := range nodes {
				if nd.Candidate && start[nd.ID] == 0 && len(nd.Neighbors)+1 < MinFaces {
					left = true
				}
			}
			if got.Deferred != left {
				t.Fatalf("core Deferred %v, want %v: %+v", got.Deferred, left, got)
			}
		} else if got.Deferred {
			t.Fatalf("mode %d reports Deferred", mode)
		}
	}
}
