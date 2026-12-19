package store

import (
	"encoding/json"
	"fmt"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/people"
)

// Faces is the only writer of face_results and face_items: the faces detected
// in an Asset. The memberships of the faces are Members', the people Clusters'.
type Faces struct{}

// NewFace is a detected face of a result. Its box must be valid
// (people.Box.Valid); the crop was published before the transaction opened.
type NewFace struct {
	Box        people.Box
	Confidence float64
	Embedding  db.Vector
	// Landmarks are the points as x1,y1,x2,y2,...; stored in pose_angles as the
	// old server did (service.go:273).
	Landmarks []float32
	Crop      people.Crop
}

// FaceResult is the face result of one Asset.
type FaceResult struct {
	Model        string // the model that detected the faces
	Space        string // the embedding space of their vectors
	ProcessingMS int64
	Repository   id.ID // the Repository that holds the crops
	Faces        []NewFace
	// Ended are the people rebuilds the apply saw ended before it submitted;
	// a fence that names one is stale and the apply removes it (DESIGN 6.6).
	Ended []people.Fence
}

// Replaced is the outcome of Replace.
type Replaced struct {
	// Faces are the ids of the new faces, in the order of the result.
	Faces []people.FaceID
	// Touched are the people whose members changed: those the old faces were
	// in and those an assignment was carried over to. The caller recognizes
	// the new faces, then refreshes these and what it touched (Clusters.Refresh).
	Touched []people.ClusterID
	// Carried are the carry-overs placed, by index of the new face.
	Carried []people.Carry
}

// Replace is events redetect, detect and carry-over: the face result of an
// Asset is replaced. In one transaction the fence is read first (an apply
// during a rebuild is ErrRebuildRunning, a stale fence removed), the user's
// manual assignments on the old faces are captured, the old result and faces
// go (each face stepped through event redetect), the new ones are inserted
// (each stepped (none) x detect, amendment 514), and each captured assignment
// is placed on the new face it overlaps most (people.CarryOver: manual from IoU
// 0.5, automatic below), stepped from the state detect gave that face. A
// refusal writes nothing. The Asset must be one the scope sees.
func (Faces) Replace(scope owner.Scope, asset id.ID, res FaceResult) db.Write[Replaced] {
	return func(tx db.Tx) (Replaced, error) {
		if err := checkFence(tx, res.Ended); err != nil {
			return Replaced{}, err
		}
		ao, err := assetOwner(tx, assetOwnerParams{AssetID: asset.String()})
		if noRows(err) || err == nil && !scope.Sees(owner.UserID(ao.OwnerID)) {
			return Replaced{}, notFound("asset")
		}
		if err != nil {
			return Replaced{}, err
		}
		located, err := countActiveOccurrences(tx, countActiveOccurrencesParams{AssetID: ptr(asset.String())})
		if err != nil {
			return Replaced{}, err
		}
		if located.Located == 0 {
			return Replaced{}, fmt.Errorf("%w: asset %s", people.ErrNoActiveLocation, asset)
		}
		if res.Repository.IsZero() {
			return Replaced{}, fmt.Errorf("%w: a face result names the Repository of its crops", people.ErrInvalid)
		}
		boxes := make([]people.Box, len(res.Faces))
		for i, f := range res.Faces {
			if !f.Box.Valid() {
				return Replaced{}, fmt.Errorf("%w: face %d has an invalid bounding box", people.ErrInvalid, i)
			}
			if f.Crop.Fence == "" || f.Crop.Version == "" || f.Crop.Name == "" {
				return Replaced{}, fmt.Errorf("%w: face %d has no published crop", people.ErrInvalid, i)
			}
			boxes[i] = f.Box
		}

		assignments, err := capture(tx, asset)
		if err != nil {
			return Replaced{}, err
		}
		touched, err := clustersOfAsset(tx, asset)
		if err != nil {
			return Replaced{}, err
		}
		if err := redetect(tx, asset); err != nil {
			return Replaced{}, err
		}
		if err := deleteFaceResult(tx, deleteFaceResultParams{AssetID: asset.String()}); err != nil {
			return Replaced{}, err
		}
		if err := deleteFaceItems(tx, deleteFaceItemsParams{AssetID: asset.String()}); err != nil {
			return Replaced{}, err
		}
		now := db.TimeOf(tx.Now())
		if err := insertFaceResult(tx, insertFaceResultParams{
			AssetID: asset.String(), ModelID: res.Model, TotalFaces: int64(len(res.Faces)),
			ProcessingTimeMs: ptr(res.ProcessingMS), CreatedAt: now,
		}); err != nil {
			return Replaced{}, err
		}
		primary := people.LargestFace(boxes)
		out := Replaced{Faces: make([]people.FaceID, 0, len(res.Faces))}
		states := make([]people.MemberState, 0, len(res.Faces))
		for i, f := range res.Faces {
			// The new face row is (none) x detect; the insert writes no
			// membership, so it applies only the state of a face row without
			// one (people.MemberOf).
			state, err := people.DecideDetect(people.MemberNone)
			if err != nil {
				return Replaced{}, err
			}
			if state != people.MemberOf(true, false, false) {
				return Replaced{}, fmt.Errorf("%w: detect named %s; the insert writes a face with no membership", people.ErrTarget, state)
			}
			var pose db.JSON
			if len(f.Landmarks) > 0 {
				if pose, err = json.Marshal(f.Landmarks); err != nil {
					return Replaced{}, err
				}
			}
			var emb db.Vector
			if len(f.Embedding) > 0 {
				emb = f.Embedding
			}
			fid, err := insertFaceItem(tx, insertFaceItemParams{
				AssetID: asset.String(), BoundingBox: f.Box.JSON(), Confidence: f.Confidence, FaceSize: ptr(f.Box.Size()),
				CropFence: ptr(f.Crop.Fence), CropVersion: ptr(f.Crop.Version), CropName: ptr(f.Crop.Name),
				Embedding: emb, EmbeddingModel: ptr(res.Space), IsPrimary: boolInt(i == primary), PoseAngles: pose,
				RepositoryID: ptr(res.Repository.String()), CreatedAt: now,
			})
			if err != nil {
				return Replaced{}, err
			}
			out.Faces = append(out.Faces, people.FaceID(fid))
			states = append(states, state)
		}

		carried := people.CarryOver(assignments, boxes, nil)
		for _, c := range carried {
			if _, err := people.DecideCarry(states[c.Face], c.Manual); err != nil {
				return Replaced{}, err
			}
			if err := (Members{}).upsert(tx, c.Cluster, out.Faces[c.Face], c.Score(), c.Score(), c.Manual); err != nil {
				return Replaced{}, err
			}
			touched = append(touched, c.Cluster)
		}
		out.Touched, out.Carried = people.UniqueClusters(touched), carried
		return out, nil
	}
}

// redetect steps event redetect (people.DecideRedetect) for each face of the
// Asset, member or not, before the delete of its face rows; a refusal writes
// nothing.
func redetect(tx db.Tx, asset id.ID) error {
	rows, err := assetFaceMemberships(tx, assetFaceMembershipsParams{AssetID: asset.String()})
	if err != nil {
		return err
	}
	for _, r := range rows {
		if _, err := people.DecideRedetect(people.MemberOf(true, r.IsMember, r.IsManual == 1)); err != nil {
			return err
		}
	}
	return nil
}

// capture is ListManualFaceAssignmentsForAsset: a user's manual assignments on
// the Asset's faces with the face boxes, before a re-detection replaces them.
func capture(tx db.Tx, asset id.ID) ([]people.Assignment, error) {
	rows, err := manualAssignmentsOfAsset(tx, manualAssignmentsOfAssetParams{AssetID: asset.String()})
	if err != nil {
		return nil, err
	}
	var out []people.Assignment
	for _, r := range rows {
		if box, ok := people.ParseBox(r.BoundingBox); ok {
			out = append(out, people.Assignment{Cluster: people.ClusterID(r.ClusterID), Box: box})
		}
	}
	return out, nil
}

func clustersOfAsset(tx db.Tx, asset id.ID) ([]people.ClusterID, error) {
	rows, err := selectClustersOfAsset(tx, selectClustersOfAssetParams{AssetID: asset.String()})
	if err != nil {
		return nil, err
	}
	var out []people.ClusterID
	for _, r := range rows {
		out = append(out, people.ClusterID(r.ClusterID))
	}
	return out, nil
}

// Exists is GetFaceItemByID as the rebuild's per-face publish re-reads it
// (legacy: catalog/repo/queries/faces_00.sql:34-36, people/recognition.go:207;
// DESIGN 6.6, amendment 564): whether the face row is there, whatever its
// Asset's lifecycle state, for an owner the scope sees. The invalid scope
// reads false.
func (Faces) Exists(scope owner.Scope, face people.FaceID) db.Read[bool] {
	return func(q db.Query) (bool, error) {
		arg, ok := ownerArg(scope)
		if !ok {
			return false, nil
		}
		r, err := faceExists(q, faceExistsParams{FaceID: int64(face), OwnerID: arg})
		return r.Faces > 0, err
	}
}

// FaceRow is a detected face as a read of an Asset shows it.
type FaceRow struct {
	ID         people.FaceID
	Box        db.JSON
	Confidence float64
	Primary    bool
	Size       int64
	HasCrop    bool
	Cluster    people.ClusterID // 0 when unclustered
}

// OfAsset is GetFaceItemsByAsset: the faces of an Asset of an owner the scope
// sees, primary first, then by confidence.
func (Faces) OfAsset(scope owner.Scope, asset id.ID) db.Read[[]FaceRow] {
	return func(q db.Query) ([]FaceRow, error) {
		arg, ok := ownerArg(scope)
		if !ok {
			return nil, nil
		}
		rows, err := facesOfAsset(q, facesOfAssetParams{AssetID: asset.String(), OwnerID: arg})
		if err != nil {
			return nil, err
		}
		var out []FaceRow
		for _, r := range rows {
			out = append(out, FaceRow{
				ID: people.FaceID(r.ID), Box: r.BoundingBox, Confidence: r.Confidence, Primary: r.IsPrimary == 1,
				Size: r.FaceSize, HasCrop: r.HasCrop, Cluster: people.ClusterID(r.ClusterID),
			})
		}
		return out, nil
	}
}

// HighWater is GetFaceItemHighWater: the largest face id, 0 when none. Face ids
// are never reused, so every face a plan did not see has a larger id.
func (Faces) HighWater(scope owner.Scope) db.Read[people.FaceID] {
	return func(q db.Query) (people.FaceID, error) {
		if _, ok := ownerArg(scope); !ok {
			return 0, nil
		}
		r, err := faceHighWater(q)
		return people.FaceID(r.HighWater), err
	}
}

// VectorFilter selects the faces a recognition compares: the active, embedded
// faces of one owner and embedding space with at least MinConfidence and
// MinSize, clustered or not. A zero After, Exclude or ExcludeAsset is no
// filter.
type VectorFilter struct {
	Owner        owner.UserID
	Space        string // "" selects faces with no space recorded
	MinConf      float64
	MinSize      int64
	After        people.FaceID // only ids above this
	Exclude      people.FaceID
	ExcludeAsset id.ID
	Clustered    bool // only faces that are members
	Limit        int  // 0 for no limit
}

// Vectors is the read behind ListFaceNeighbors, ListFaceItemsAfter and
// GetNearestAssignedFaceCluster: the candidate faces in id order. The
// comparison of vectors is the caller's, in Go (DESIGN 4, amendment 415).
func (Faces) Vectors(scope owner.Scope, f VectorFilter) db.Read[[]people.FaceVector] {
	return func(q db.Query) ([]people.FaceVector, error) {
		if !scope.Sees(f.Owner) {
			return nil, nil
		}
		limit := int64(-1)
		if f.Limit > 0 {
			limit = int64(f.Limit)
		}
		rows, err := faceVectors(q, faceVectorsParams{
			After: int64(f.After), Exclude: int64(f.Exclude), ExcludeAsset: optID(f.ExcludeAsset), OwnerID: int64(f.Owner),
			Space: f.Space, MinConf: f.MinConf, MinSize: f.MinSize, Clustered: boolInt(f.Clustered), Limit: limit,
		})
		return mapRows(rows, err, vectorOf)
	}
}

// vectorOf is a face as FaceVectors and UnclusteredFaces read it; both return
// the same columns.
func vectorOf(r faceVectorsRow) people.FaceVector {
	return people.FaceVector{ID: people.FaceID(r.ID), Confidence: r.Confidence, Size: r.FaceSize, Embedding: r.Embedding, Cluster: people.ClusterID(r.ClusterID)}
}

func mapRows[S, D any](rows []S, err error, f func(S) D) ([]D, error) {
	if err != nil {
		return nil, err
	}
	var out []D
	for _, r := range rows {
		out = append(out, f(r))
	}
	return out, nil
}

// ScopeFilter selects the faces a rebuild works on.
type ScopeFilter struct {
	Repository id.ID // zero for every Repository
	MinConf    float64
	MinSize    int64
}

// Candidate is a face a rebuild considers: the key of its recognition scope.
type Candidate struct {
	Face  people.FaceID
	Owner owner.UserID
	Space string
}

// Candidates is GetFaceClusteringCandidates: the embedded faces of active
// Assets of the scope's owners that have an active file in a Repository, in
// the old order (Repository, owner, space, confidence, size, id).
func (Faces) Candidates(scope owner.Scope, f ScopeFilter) db.Read[[]Candidate] {
	return func(q db.Query) ([]Candidate, error) {
		arg, ok := ownerArg(scope)
		if !ok {
			return nil, nil
		}
		rows, err := candidates(q, candidatesParams{RepositoryID: optID(f.Repository), OwnerID: arg, MinConf: f.MinConf, MinSize: f.MinSize})
		return mapRows(rows, err, func(r candidatesRow) Candidate {
			return Candidate{Face: people.FaceID(r.ID), Owner: owner.UserID(r.OwnerID), Space: r.Space}
		})
	}
}

// Unclustered is GetUnclusteredFacesInScope: the embedded faces of active
// Assets of one owner and space that are in no person, best first.
func (Faces) Unclustered(scope owner.Scope, user owner.UserID, space string, f ScopeFilter) db.Read[[]people.FaceVector] {
	return func(q db.Query) ([]people.FaceVector, error) {
		if !scope.Sees(user) {
			return nil, nil
		}
		rows, err := unclusteredFaces(q, unclusteredFacesParams{
			RepositoryID: optID(f.Repository), OwnerID: int64(user), Space: space, MinConf: f.MinConf, MinSize: f.MinSize,
		})
		return mapRows(rows, err, func(r unclusteredFacesRow) people.FaceVector { return vectorOf(faceVectorsRow(r)) })
	}
}
