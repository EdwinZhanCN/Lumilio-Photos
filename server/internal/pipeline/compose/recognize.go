package compose

import (
	"fmt"
	"sort"
	"strings"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/people"
	peoplestore "lumilio.dev/server/internal/people/store"
)

// The face apply's recognition (legacy: people/recognition.go
// PlanFaceRecognition and recognizePlannedTx in its recognizeAll mode, the
// tail of service.go applyFaceResultsTx:326-335). followers.tsv gives the
// whole old face.ApplyFaceResultsTx to ApplyEnrichment, and Faces.Replace
// leaves the recognition and the refresh to its caller: after the new faces are
// inserted and the manual assignments carried over, the new faces are
// recognized (incremental DBSCAN over the owner's faces of the same embedding
// space), and every person the apply touched is refreshed, in the same
// transaction. Every change goes through people/store, which steps its cell:
// Members.Assign is recognize-assign, Clusters.Create recognize-create,
// Clusters.Refresh emptied. The neighbourhood, the links and the decision are
// people's, written once (DESIGN 6.6, amendment 564); the plan of the new
// faces and their pending neighbours is the apply's, here.
//
// The old plan read the neighbourhoods on the query-only pool before the
// writer transaction and re-read in the transaction the faces inserted after
// its high-water id. Here the plan is read in the apply's own transaction, so
// no face is inserted between the plan and the decision but the apply's own,
// which are planned: the re-read has nothing to add and is not made.

// plan is PlanFaceRecognition over the faces read once: a node for each new
// face that may be clustered (an embedding and at least people.MinScore; its
// box is valid, Replace refused the result otherwise), then one for each face
// in no person that is a neighbour of one, in id order, each with its
// neighbourhood (people.Neighbourhood). created are the ids of the new faces,
// in the order of the result. Every node is a candidate (people.PlanNodes).
func plan(faces []people.FaceVector, res peoplestore.FaceResult, created []people.FaceID) []people.Node {
	var out []people.Node
	pending := map[people.FaceID]people.FaceVector{}
	for i, f := range res.Faces {
		if i >= len(created) || len(f.Embedding) == 0 || f.Confidence < float64(people.MinScore) {
			continue
		}
		// A new face has no id yet in the old plan (id 0), so none is
		// excluded from its own read; its own row is of the excluded Asset.
		nb, rows := people.Neighbourhood(faces, 0, f.Embedding)
		out = append(out, people.Node{ID: created[i], Candidate: true, Embedding: f.Embedding, Confidence: f.Confidence,
			Size: f.Box.Size(), Neighbors: nb})
		for _, r := range rows {
			if r.Cluster == 0 {
				pending[r.ID] = r
			}
		}
	}
	ids := make([]people.FaceID, 0, len(pending))
	for fid := range pending {
		ids = append(ids, fid)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, fid := range ids {
		r := pending[fid]
		nb, _ := people.Neighbourhood(faces, fid, r.Embedding)
		out = append(out, people.Node{ID: fid, Candidate: true, Embedding: r.Embedding, Confidence: r.Confidence, Size: r.Size, Neighbors: nb})
	}
	return out
}

// recognize is the recognition and the refresh of a face apply, in the
// caller's transaction after Faces.Replace: it plans the new faces over the
// owner's faces of the result's embedding space (the Asset's own excluded),
// links and decides in people's RecognizeAll mode (recognition.go:254-317), writes each decision through people/store, and refreshes every
// person the apply touched (the old faces' people, the carried-over
// assignments', and those recognition founded or joined; cleanupAffectedClusters,
// service.go:333-334).
func recognize(tx db.Tx, user owner.UserID, asset id.ID, res peoplestore.FaceResult, rep peoplestore.Replaced) error {
	scope := owner.Of(user)
	faces, err := (peoplestore.Faces{}).Vectors(scope, peoplestore.VectorFilter{
		Owner: user, Space: strings.TrimSpace(res.Space), MinConf: float64(people.MinScore), ExcludeAsset: asset,
	})(tx)
	if err != nil {
		return fmt.Errorf("read the faces a recognition compares: %w", err)
	}
	nodes := people.PlanNodes(plan(faces, res, rep.Faces), nil, people.RecognizeAll)
	people.Link(nodes)
	clusterOf, err := (peoplestore.Members{}).ClustersOf(scope, people.Known(nodes))(tx)
	if err != nil {
		return fmt.Errorf("load face cluster memberships: %w", err)
	}
	touched := append([]people.ClusterID(nil), rep.Touched...)
	founded := map[people.ClusterID]people.ClusterID{}
	for _, a := range people.DecideRecognition(nodes, clusterOf, people.RecognizeAll).Actions {
		cluster := a.Cluster
		if a.Found {
			c, err := (peoplestore.Clusters{}).Create(scope, user, a.Face, a.Confidence)(tx)
			if err != nil {
				return fmt.Errorf("create face cluster: %w", err)
			}
			founded[a.Cluster], cluster = c, c
		} else if cluster < 0 {
			cluster = founded[cluster]
		}
		if _, err := (peoplestore.Members{}).Assign(scope, cluster, a.Face, float64(a.Similarity))(tx); err != nil {
			return fmt.Errorf("assign face cluster member: %w", err)
		}
		touched = append(touched, cluster)
	}
	// The old refresh read every touched person whoever owned it
	// (refreshClusterRepresentativeWithQueries), so it is the system's here.
	if _, err := (peoplestore.Clusters{}).Refresh(owner.System(), touched)(tx); err != nil {
		return fmt.Errorf("refresh the people a face apply touched: %w", err)
	}
	return nil
}
