package people

import "sort"

// The recognition decision (DESIGN 6.6, amendment 564): incremental DBSCAN
// over an owner's faces of one embedding space. The pure steps of the old
// recognizePlannedTx and its plan (legacy: people/recognition.go:148-176,
// 197-346) are written here once; a face apply (pipeline/compose, mode
// RecognizeAll) and a rebuild's per-face publish (people/compose, modes
// RecognizeCore and RecognizeJoin) read the faces, call these, and write the
// Actions through people/store.

// FaceVector is a face as the recognition reads it (people/store.Faces.Vectors
// returns it). Cluster 0 is none.
type FaceVector struct {
	ID         FaceID
	Embedding  []float32
	Confidence float64
	Size       int64
	Cluster    ClusterID
}

// Node is a face the recognition knows (legacy: plannedFace). Candidate is a
// face the decision may cluster; Neighbors are its edges by face id, each a
// similarity in [0, 1].
type Node struct {
	ID         FaceID
	Candidate  bool
	Embedding  []float32
	Confidence float64
	Size       int64
	Neighbors  map[FaceID]float32
}

// RecognitionMode is how far a decision goes (legacy: recognitionMode). The
// zero value is no mode: a decision in it decides nothing.
type RecognitionMode uint8

const (
	// RecognizeAll decides the core faces, then joins the rest (a face
	// apply; legacy recognizeAll).
	RecognizeAll RecognitionMode = iota + 1
	// RecognizeCore decides only the core faces and defers the rest (a
	// rebuild's first pass; legacy recognizeCore).
	RecognizeCore
	// RecognizeJoin only joins a face to its nearest neighbour's person (a
	// rebuild's second pass; legacy recognizeJoin).
	RecognizeJoin
)

// Plan is a face planned before its transaction: the high-water face id read
// first, so every face the neighbour read missed has a larger id, then the
// face with its neighbourhood (legacy: newRecognitionPlan, planExistingFace).
type Plan struct {
	HighWater FaceID
	Face      Node
}

// minSimilarity is the least similarity of two neighbours.
const minSimilarity = 1 - MaxDistance

// scored is a face with its similarity to a query.
type scored struct {
	f   FaceVector
	sim float64
}

// nearestFirst orders faces as the old neighbour reads did: higher similarity,
// then higher confidence, larger size, lower id (face_vector_02.sql,
// face_vector_03.sql).
func nearestFirst(s []scored) {
	sort.SliceStable(s, func(i, j int) bool {
		a, b := s[i], s[j]
		if a.sim != b.sim {
			return a.sim > b.sim
		}
		if a.f.Confidence != b.f.Confidence {
			return a.f.Confidence > b.f.Confidence
		}
		if a.f.Size != b.f.Size {
			return a.f.Size > b.f.Size
		}
		return a.f.ID < b.f.ID
	})
}

// Neighbourhood is ListFaceNeighbors and GetNearestAssignedFaceCluster over
// faces read once (recognition.go:148-176): the faces within MaxDistance of
// query, self left out, nearest first, at most NeighborLimit of them, and,
// when none of those is in a person, the nearest face within MaxDistance that
// is. It returns the edges (similarities clamped to [0, 1]) and the rows of
// the kept neighbours (the added face in a person is an edge, not a row).
func Neighbourhood(faces []FaceVector, self FaceID, query []float32) (map[FaceID]float32, []FaceVector) {
	var near, clustered []scored
	for _, f := range faces {
		if f.ID == self {
			continue
		}
		sim := Similarity(f.Embedding, query)
		if sim < minSimilarity {
			continue
		}
		near = append(near, scored{f, sim})
		if f.Cluster != 0 {
			clustered = append(clustered, scored{f, sim})
		}
	}
	nearestFirst(near)
	if len(near) > NeighborLimit {
		near = near[:NeighborLimit]
	}
	edges := make(map[FaceID]float32, len(near)+1)
	rows := make([]FaceVector, 0, len(near))
	inPerson := false
	for _, s := range near {
		edges[s.f.ID] = ClampSimilarity(float32(s.sim))
		rows = append(rows, s.f)
		inPerson = inPerson || s.f.Cluster != 0
	}
	if !inPerson && len(clustered) > 0 {
		nearestFirst(clustered)
		edges[clustered[0].f.ID] = ClampSimilarity(float32(clustered[0].sim))
	}
	return edges, rows
}

// PlanNodes are the nodes of one decision (recognition.go:197-243). Each
// planned node is copied with its own edges (a retried transaction reuses the
// plan, so the plan's edges stay as they were) and is a Candidate, as every
// planned face of the old plan was; a later planned node of an id replaces an
// earlier one. Then each recent face not already a node is added with no
// known edge (the plan never saw it, so its neighbour count is a lower bound),
// a Candidate only in RecognizeAll and only when it is in no person.
func PlanNodes(planned []Node, recent []FaceVector, mode RecognitionMode) map[FaceID]*Node {
	nodes := make(map[FaceID]*Node, len(planned)+len(recent))
	for _, p := range planned {
		n := p
		n.Candidate = true
		n.Neighbors = make(map[FaceID]float32, len(p.Neighbors))
		for k, v := range p.Neighbors {
			n.Neighbors[k] = v
		}
		nodes[n.ID] = &n
	}
	for _, r := range recent {
		if _, ok := nodes[r.ID]; ok {
			continue
		}
		nodes[r.ID] = &Node{
			ID: r.ID, Candidate: mode == RecognizeAll && r.Cluster == 0, Embedding: r.Embedding,
			Confidence: r.Confidence, Size: r.Size, Neighbors: map[FaceID]float32{},
		}
	}
	return nodes
}

// byID is the nodes in ascending id order, so no outcome depends on a map's
// order.
func byID(nodes map[FaceID]*Node) []*Node {
	list := make([]*Node, 0, len(nodes))
	for _, n := range nodes {
		list = append(list, n)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].ID < list[j].ID })
	return list
}

// Link adds the neighbour edges the plan could not read, between two nodes
// within MaxDistance (a face of an applied result or one inserted after the
// plan is in no read of it), and makes a known edge symmetric, the value of
// the lower id's side first (linkRecognitionNodes, recognition.go:322-346).
func Link(nodes map[FaceID]*Node) {
	list := byID(nodes)
	for i, left := range list {
		for _, right := range list[i+1:] {
			sim, known := left.Neighbors[right.ID]
			if !known {
				sim, known = right.Neighbors[left.ID]
			}
			if !known {
				if c := CosineSimilarity(left.Embedding, right.Embedding); c >= minSimilarity {
					sim, known = float32(c), true
				}
			}
			if known {
				if left.Neighbors == nil {
					left.Neighbors = map[FaceID]float32{}
				}
				if right.Neighbors == nil {
					right.Neighbors = map[FaceID]float32{}
				}
				left.Neighbors[right.ID] = sim
				right.Neighbors[left.ID] = sim
			}
		}
	}
}

// Known are the ids whose person a decision needs: every node and each
// neighbour of one, ascending, without repeats.
func Known(nodes map[FaceID]*Node) []FaceID {
	seen := map[FaceID]bool{}
	var out []FaceID
	add := func(f FaceID) {
		if !seen[f] {
			seen[f] = true
			out = append(out, f)
		}
	}
	for fid, n := range nodes {
		add(fid)
		for nb := range n.Neighbors {
			add(nb)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// Action is one write the decision made: Face joins Cluster with Similarity,
// or, Found, founds a person (Cluster is then a placeholder below zero that
// names it for later joins of the same decision; Confidence is the face's, the
// person's confidence score) and joins it with similarity 1.
type Action struct {
	Face       FaceID
	Cluster    ClusterID
	Similarity float32
	Found      bool
	Confidence float64
}

// Recognition is what one decision did: its Actions in order, and, in
// RecognizeCore, whether it deferred a face to the join pass.
type Recognition struct {
	Actions  []Action
	Deferred bool
}

// nearestPerson is the person of the node's nearest neighbour in one: the
// highest similarity, the lower face id on a tie (recognition.go:268-277).
// Zero for none.
func nearestPerson(n *Node, clusterOf map[FaceID]ClusterID) (ClusterID, float32) {
	var cluster ClusterID
	var bestFace FaceID
	best := float32(-1)
	for nb, sim := range n.Neighbors {
		if c := clusterOf[nb]; c != 0 && (sim > best || sim == best && nb < bestFace) {
			cluster, bestFace, best = c, nb, sim
		}
	}
	return cluster, best
}

// DecideRecognition is recognizePlannedTx's decision (recognition.go:254-317)
// over the Candidates, best first (higher confidence, larger size, lower id).
// A face already in a person is left. In RecognizeJoin, or with fewer than
// MinFaces-1 neighbours, a face is deferred; a core face joins its nearest
// neighbour's person or founds one. RecognizeCore then reports Deferred and
// stops; the other modes join each deferred face, in the same order, to its
// nearest neighbour's person, if any, a person founded earlier in the same
// decision included. clusterOf is the person of each known face (Known) and
// is updated as the decision goes. Any other mode decides nothing.
func DecideRecognition(nodes map[FaceID]*Node, clusterOf map[FaceID]ClusterID, mode RecognitionMode) Recognition {
	if mode != RecognizeAll && mode != RecognizeCore && mode != RecognizeJoin {
		return Recognition{}
	}
	if clusterOf == nil {
		clusterOf = map[FaceID]ClusterID{}
	}
	var candidates []*Node
	for _, n := range byID(nodes) {
		if n.Candidate {
			candidates = append(candidates, n)
		}
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		a, b := candidates[i], candidates[j]
		if a.Confidence != b.Confidence {
			return a.Confidence > b.Confidence
		}
		if a.Size != b.Size {
			return a.Size > b.Size
		}
		return a.ID < b.ID
	})
	var out Recognition
	var deferred []*Node
	founded := ClusterID(0)
	for _, n := range candidates {
		if clusterOf[n.ID] != 0 {
			continue
		}
		if mode == RecognizeJoin || len(n.Neighbors)+1 < MinFaces {
			deferred = append(deferred, n)
			continue
		}
		if c, sim := nearestPerson(n, clusterOf); c != 0 {
			out.Actions = append(out.Actions, Action{Face: n.ID, Cluster: c, Similarity: sim})
			clusterOf[n.ID] = c
			continue
		}
		founded--
		out.Actions = append(out.Actions, Action{Face: n.ID, Cluster: founded, Similarity: 1, Found: true, Confidence: n.Confidence})
		clusterOf[n.ID] = founded
	}
	if mode == RecognizeCore {
		out.Deferred = len(deferred) > 0
		return out
	}
	for _, n := range deferred {
		if c, sim := nearestPerson(n, clusterOf); clusterOf[n.ID] == 0 && c != 0 {
			out.Actions = append(out.Actions, Action{Face: n.ID, Cluster: c, Similarity: sim})
			clusterOf[n.ID] = c
		}
	}
	return out
}
