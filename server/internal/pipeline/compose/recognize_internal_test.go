package compose

import (
	"slices"
	"testing"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/people"
	peoplestore "lumilio.dev/server/internal/people/store"
)

// vec is a vector in the plane of the first two axes: the similarity of two
// unit ones is the cosine of the angle between them.
func vec(x, y float32) db.Vector { return db.Vector{x, y, 0, 0} }

func TestNeighbourhoodKeepsTheNearestWithinTheDistance(t *testing.T) {
	q := []float32{1, 0, 0, 0}
	var faces []people.FaceVector
	// 20 faces at similarity 1 (ids 1..20), one below the distance (21), and
	// the query face itself (22).
	for i := 1; i <= 20; i++ {
		faces = append(faces, people.FaceVector{ID: people.FaceID(i), Confidence: 0.9, Size: int64(i), Embedding: vec(1, 0)})
	}
	faces = append(faces,
		people.FaceVector{ID: 21, Confidence: 0.9, Embedding: vec(0, 1)},
		people.FaceVector{ID: 22, Confidence: 0.9, Embedding: vec(1, 0)})
	nb, rows := people.Neighbourhood(faces, 22, q)
	if len(rows) != people.NeighborLimit || len(nb) != people.NeighborLimit {
		t.Fatalf("%d rows, %d neighbours, want %d", len(rows), len(nb), people.NeighborLimit)
	}
	// equal similarity and confidence: the larger face first
	if rows[0].ID != 20 || rows[len(rows)-1].ID != 5 {
		t.Errorf("order %d..%d, want 20..5", rows[0].ID, rows[len(rows)-1].ID)
	}
	if _, ok := nb[21]; ok {
		t.Error("a face beyond the distance is a neighbour")
	}
	if _, ok := nb[22]; ok {
		t.Error("the face is its own neighbour")
	}
}

func TestNeighbourhoodAddsTheNearestFaceInAPersonWhenNoNeighbourIsInOne(t *testing.T) {
	q := []float32{1, 0, 0, 0}
	var faces []people.FaceVector
	for i := 1; i <= people.NeighborLimit; i++ {
		faces = append(faces, people.FaceVector{ID: people.FaceID(i), Confidence: 0.9, Embedding: vec(1, 0)})
	}
	// two faces in a person within the distance, both beyond the limit; the
	// nearer one is added
	faces = append(faces,
		people.FaceVector{ID: 40, Confidence: 0.9, Embedding: vec(0.6, 0.8), Cluster: 8},
		people.FaceVector{ID: 41, Confidence: 0.9, Embedding: vec(0.8, 0.6), Cluster: 9})
	nb, rows := people.Neighbourhood(faces, 0, q)
	if len(rows) != people.NeighborLimit {
		t.Fatalf("%d rows", len(rows))
	}
	if len(nb) != people.NeighborLimit+1 || nb[41] != float32(people.Similarity(vec(0.8, 0.6), q)) {
		t.Errorf("%d neighbours, 41 at %v: want the limit and the nearest face in a person", len(nb), nb[41])
	}
	if _, ok := nb[40]; ok {
		t.Error("the farther face in a person was added")
	}

	// a face in a person among the rows: nothing is added
	nb, _ = people.Neighbourhood(append([]people.FaceVector{{ID: 50, Confidence: 0.95, Embedding: vec(1, 0), Cluster: 3}}, faces...), 0, q)
	if len(nb) != people.NeighborLimit {
		t.Errorf("%d neighbours, want the limit alone", len(nb))
	}
	// no face in a person at all: nothing is added
	nb, _ = people.Neighbourhood(faces[:2], 0, q)
	if len(nb) != 2 {
		t.Errorf("%d neighbours, want 2", len(nb))
	}
}

func TestLinkAddsTheEdgesBetweenNodesBothWays(t *testing.T) {
	a := &people.Node{ID: 1, Embedding: vec(1, 0), Neighbors: map[people.FaceID]float32{}}
	b := &people.Node{ID: 2, Embedding: vec(1, 0), Neighbors: map[people.FaceID]float32{}}
	c := &people.Node{ID: 3, Embedding: vec(0, 1), Neighbors: map[people.FaceID]float32{1: 0.7}}
	people.Link(map[people.FaceID]*people.Node{1: a, 2: b, 3: c})
	if a.Neighbors[2] != 1 || b.Neighbors[1] != 1 {
		t.Errorf("computed edge %v %v", a.Neighbors, b.Neighbors)
	}
	if a.Neighbors[3] != 0.7 {
		t.Errorf("a known edge is not made symmetric: %v", a.Neighbors)
	}
	if _, ok := b.Neighbors[3]; ok {
		t.Errorf("an edge beyond the distance: %v", b.Neighbors)
	}
}

func TestDecideFoundsJoinsAndDefers(t *testing.T) {
	core := func(id people.FaceID, conf float64, nb map[people.FaceID]float32) *people.Node {
		return &people.Node{ID: id, Candidate: true, Confidence: conf, Neighbors: nb}
	}
	for _, tc := range []struct {
		name      string
		nodes     []*people.Node
		clusterOf map[people.FaceID]people.ClusterID
		want      []people.Action
	}{
		{
			name: "three faces of one person found one and join it, best first",
			nodes: []*people.Node{
				core(1, 0.8, map[people.FaceID]float32{2: 0.9, 3: 0.8}),
				core(2, 0.95, map[people.FaceID]float32{1: 0.9, 3: 0.7}),
				core(3, 0.9, map[people.FaceID]float32{1: 0.8, 2: 0.7}),
			},
			clusterOf: map[people.FaceID]people.ClusterID{},
			want: []people.Action{
				{Face: 2, Cluster: -1, Similarity: 1, Found: true, Confidence: 0.95},
				{Face: 3, Cluster: -1, Similarity: 0.7},
				{Face: 1, Cluster: -1, Similarity: 0.9},
			},
		},
		{
			name:      "a core face joins the person of its nearest neighbour in one",
			nodes:     []*people.Node{core(1, 0.9, map[people.FaceID]float32{10: 0.6, 11: 0.8})},
			clusterOf: map[people.FaceID]people.ClusterID{10: 4, 11: 5},
			want:      []people.Action{{Face: 1, Cluster: 5, Similarity: 0.8}},
		},
		{
			name:      "equal similarity: the lower neighbour id",
			nodes:     []*people.Node{core(1, 0.9, map[people.FaceID]float32{11: 0.8, 10: 0.8})},
			clusterOf: map[people.FaceID]people.ClusterID{10: 4, 11: 5},
			want:      []people.Action{{Face: 1, Cluster: 4, Similarity: 0.8}},
		},
		{
			name:      "a face with too few neighbours is deferred and joins after",
			nodes:     []*people.Node{core(1, 0.9, map[people.FaceID]float32{10: 0.6})},
			clusterOf: map[people.FaceID]people.ClusterID{10: 4},
			want:      []people.Action{{Face: 1, Cluster: 4, Similarity: 0.6}},
		},
		{
			name:      "a deferred face with no neighbour in a person stays unclustered",
			nodes:     []*people.Node{core(1, 0.9, map[people.FaceID]float32{10: 0.6})},
			clusterOf: map[people.FaceID]people.ClusterID{},
			want:      nil,
		},
		{
			name:      "a face already in a person and an unplanned node are not decided",
			nodes:     []*people.Node{core(1, 0.9, map[people.FaceID]float32{2: 0.9, 3: 0.9}), {ID: 2, Confidence: 0.99, Neighbors: map[people.FaceID]float32{1: 0.9, 3: 0.9}}},
			clusterOf: map[people.FaceID]people.ClusterID{1: 3},
			want:      nil,
		},
	} {
		nodes := map[people.FaceID]*people.Node{}
		for _, n := range tc.nodes {
			nodes[n.ID] = n
		}
		got := people.DecideRecognition(nodes, tc.clusterOf, people.RecognizeAll).Actions
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", tc.name, got, tc.want)
		}
	}
}

func TestPlanTakesTheCandidatesAndTheirUnclusteredNeighbours(t *testing.T) {
	faces := []people.FaceVector{
		{ID: 5, Confidence: 0.9, Embedding: vec(1, 0)},
		{ID: 6, Confidence: 0.9, Embedding: vec(1, 0), Cluster: 2},
		{ID: 7, Confidence: 0.9, Embedding: vec(0, 1)},
	}
	res := peoplestore.FaceResult{Faces: []peoplestore.NewFace{
		{Box: people.Box{X2: 10, Y2: 10}, Confidence: 0.9, Embedding: vec(1, 0)},
		{Box: people.Box{X2: 10, Y2: 10}, Confidence: 0.5, Embedding: vec(1, 0)}, // below the score
		{Box: people.Box{X2: 10, Y2: 10}, Confidence: 0.9},                       // no embedding
	}}
	nodes := plan(faces, res, []people.FaceID{100, 101, 102})
	var ids []people.FaceID
	for _, n := range nodes {
		ids = append(ids, n.ID)
	}
	if !slices.Equal(ids, []people.FaceID{100, 5}) {
		t.Errorf("planned %v, want the new face 100 and its unclustered neighbour 5", ids)
	}
	if _, ok := nodes[1].Neighbors[6]; !ok {
		t.Errorf("the existing face's neighbours %v miss 6", nodes[1].Neighbors)
	}
	if _, ok := nodes[1].Neighbors[5]; ok {
		t.Errorf("the existing face is its own neighbour: %v", nodes[1].Neighbors)
	}
	if nodes[0].Size != 100 {
		t.Errorf("size %d, want the box's area", nodes[0].Size)
	}
}
