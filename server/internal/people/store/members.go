package store

import (
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/people"
)

// Members is the only writer of face_cluster_members: machine
// face-cluster-membership. A face is in at most one person (UNIQUE face_id).
// Faces.Replace (redetect, carry-over) and Clusters.Merge place and move
// memberships through Members' methods in their own transaction; the only
// other deleters are the cascades of the schema (cluster-delete, asset-delete,
// repository-delete).
type Members struct{}

// membership is the state of a face as the transitions read it.
func membership(q db.Query, face people.FaceID) (state people.MemberState, cluster people.ClusterID, err error) {
	n, err := countFace(q, countFaceParams{ID: int64(face)})
	if err != nil {
		return people.MemberGone, 0, err
	}
	m, err := membershipOfFace(q, membershipOfFaceParams{FaceID: int64(face)})
	if err != nil && !noRows(err) {
		return people.MemberGone, 0, err
	}
	return people.MemberOf(n.Faces > 0, err == nil, m.IsManual == 1), people.ClusterID(m.ClusterID), nil
}

// faceForCorrection is GetFaceForCorrectionScoped: the face on an active Asset
// of an owner the scope sees, with a Repository.
func faceForCorrection(q db.Query, scope owner.Scope, face people.FaceID) (faceFact, bool, error) {
	arg, ok := ownerArg(scope)
	if !ok {
		return faceFact{}, false, nil
	}
	r, err := selectFaceForCorrection(q, selectFaceForCorrectionParams{FaceID: int64(face), OwnerID: arg})
	if noRows(err) {
		return faceFact{}, false, nil
	}
	if err != nil {
		return faceFact{}, false, err
	}
	f := faceFact{ID: people.FaceID(r.ID), Confidence: r.Confidence, Owner: owner.UserID(r.OwnerID)}
	var perr error
	f.Asset, perr = parseID(r.AssetID)
	return f, true, perr
}

// Assign is event recognize-assign: recognition puts a face in a person as an
// automatic member with the similarity it found (Immich-style DBSCAN, one
// face per call). A face already a member moves to the cluster with its
// scores kept at the larger and its manual flag kept. The scope must see the
// person; a face of another owner than the person's is ErrCrossOwner. A face
// or person that is gone is ErrNotFound.
//
// TODO(port): the old assign checked no owner (recognition only paired faces
// and clusters of one owner); the refusal of a pair of two owners is added as
// the whole-entity ownership rule the old ErrCrossOwner states.
func (Members) Assign(scope owner.Scope, cluster people.ClusterID, face people.FaceID, similarity float64) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) {
		c, found, err := loadCluster(tx, scope, cluster)
		if err != nil {
			return struct{}{}, err
		}
		if !found {
			return struct{}{}, notFound("person")
		}
		state, _, err := membership(tx, face)
		if err != nil {
			return struct{}{}, err
		}
		if _, err := people.DecideAssign(state); err != nil {
			return struct{}{}, notFoundWith(err)
		}
		fo, err := faceOwner(tx, faceOwnerParams{ID: int64(face)})
		if err != nil {
			return struct{}{}, err
		}
		if owner.UserID(fo.OwnerID) != c.Owner {
			return struct{}{}, people.ErrCrossOwner
		}
		return struct{}{}, (Members{}).upsert(tx, cluster, face, people.Clamp01(similarity), people.Clamp01(similarity), false)
	}
}

// upsert is AssignFaceClusterMemberExclusive, in the caller's transaction.
func (Members) upsert(tx db.Tx, cluster people.ClusterID, face people.FaceID, similarity, confidence float64, manual bool) error {
	return upsertMember(tx, upsertMemberParams{
		ClusterID: int64(cluster), FaceID: int64(face), SimilarityScore: similarity, Confidence: confidence,
		IsManual: boolInt(manual), CreatedAt: db.TimeOf(tx.Now()),
	})
}

// absorb makes every member of source a manual member of target, in the
// caller's transaction (the members of a merged person): each membership
// steps event merge (people.DecideMemberMerge) before the one write moves them
// all; a refusal writes nothing.
func (Members) absorb(tx db.Tx, target, source people.ClusterID) error {
	rows, err := clusterMembers(tx, clusterMembersParams{ClusterID: int64(source)})
	if err != nil {
		return err
	}
	for _, r := range rows {
		if _, err := people.DecideMemberMerge(people.MemberOf(true, true, r.IsManual == 1)); err != nil {
			return err
		}
	}
	return absorbMembers(tx, absorbMembersParams{Target: int64(target), Source: int64(source)})
}

// Moved is the outcome of a move.
type Moved struct {
	// Source is the person the face left, 0 when it had none.
	Source people.ClusterID
	Target people.ClusterID
	// Wrote is false when the face was already in the target: nothing changed.
	Wrote bool
}

// Move is event move: the face becomes a manual member of the target with
// similarity and confidence 1, and the person it left and the target are
// refreshed (an emptied source is deleted). A target the scope does not see is
// ErrNotFound before the face is read (another machine's row: no outcome,
// service.go:817-820). The face steps its own state's cell (amendment 560):
// one the face lookup does not find (another owner's, or on an Asset that is
// not active) is ErrNotFound, one of another owner than the target's
// ErrCrossOwner. A face already in the target is left as it is, with no write
// (service.go:841-843).
func (Members) Move(scope owner.Scope, face people.FaceID, target people.ClusterID) db.Write[Moved] {
	return func(tx db.Tx) (Moved, error) {
		t, found, err := loadCluster(tx, scope, target)
		if err != nil {
			return Moved{}, err
		}
		if !found {
			return Moved{}, notFound("person")
		}
		f, readable, err := faceForCorrection(tx, scope, face)
		if err != nil {
			return Moved{}, err
		}
		state, source, err := membership(tx, face)
		if err != nil {
			return Moved{}, err
		}
		_, write, err := people.DecideMove(state, people.MoveFacts{
			Readable: readable, SameOwner: f.Owner == t.Owner, SameCluster: source == target,
		})
		if err != nil {
			return Moved{}, err
		}
		if !write {
			return Moved{Source: source, Target: target}, nil
		}
		if err := (Members{}).upsert(tx, target, face, 1, 1, true); err != nil {
			return Moved{}, err
		}
		if source != 0 {
			if err := (Clusters{}).refresh(tx, source); err != nil {
				return Moved{}, err
			}
		}
		if err := (Clusters{}).refresh(tx, target); err != nil {
			return Moved{}, err
		}
		return Moved{Source: source, Target: target, Wrote: true}, nil
	}
}

// Remove is event remove: the face leaves the person and stays unclustered,
// its Asset unchanged; the person is refreshed (an emptied one is deleted). A
// person the scope does not see is ErrNotFound. The face steps its own state's
// cell: one that is not a member of the named person on an active Asset
// (GetPersonFaceScoped, service.go:870-877), a member of another person
// included, is the cell's refusal, ErrNotFound, and its membership stays
// (amendment 497).
func (Members) Remove(scope owner.Scope, cluster people.ClusterID, face people.FaceID) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) {
		if _, found, err := loadCluster(tx, scope, cluster); err != nil {
			return struct{}{}, err
		} else if !found {
			return struct{}{}, notFound("person")
		}
		from, _, err := membership(tx, face)
		if err != nil {
			return struct{}{}, err
		}
		_, ofNamed, err := memberFace(tx, scope, cluster, face)
		if err != nil {
			return struct{}{}, err
		}
		if _, err := people.DecideRemove(from, ofNamed); err != nil {
			return struct{}{}, err
		}
		if err := deleteMember(tx, deleteMemberParams{ClusterID: int64(cluster), FaceID: int64(face)}); err != nil {
			return struct{}{}, err
		}
		return struct{}{}, (Clusters{}).refresh(tx, cluster)
	}
}

// ResetAutomatic is event rebuild-reset: the automatic memberships of faces of
// active-or-not Assets of the scope's owners (in a Repository, when given) are
// deleted, manual ones kept (people.DecideReset), and every empty person of
// the scope is deleted with them (people.DecideSweep), in one transaction
// (clustering.go:63-86). It reports the memberships deleted.
//
// TODO(port): the old reset deleted the empty clusters of every owner
// (clustering.go:76, faces_03.sql:70-76; QUESTIONS.md:107 B25); here only those
// of the scope's owners go (INV-07), as in Clusters.SweepEmpty.
func (Members) ResetAutomatic(scope owner.Scope, repo id.ID) db.Write[int64] {
	return func(tx db.Tx) (int64, error) {
		arg, ok := ownerArg(scope)
		if !ok {
			return 0, nil
		}
		members, err := resetMembers(tx, resetMembersParams{RepositoryID: optID(repo), OwnerID: arg})
		if err != nil {
			return 0, err
		}
		var doomed []people.FaceID
		for _, m := range members {
			to, err := people.DecideReset(people.MemberOf(true, true, m.IsManual == 1))
			if err != nil {
				return 0, err
			}
			if to == people.MemberUnclustered {
				doomed = append(doomed, people.FaceID(m.FaceID))
			}
		}
		if len(doomed) > 0 {
			// sqlc:unsupported json_each the face list is a json_each table
			if _, err := tx.Exec(`DELETE FROM face_cluster_members WHERE face_id IN (SELECT value FROM json_each(?1))`,
				db.IntegersParam(doomed)); err != nil {
				return 0, err
			}
		}
		_, err = (Clusters{}).sweep(tx, scope, false)
		return int64(len(doomed)), err
	}
}

// Assignment is a face's membership as a rebuild reads it.
type Assignment struct {
	Face    people.FaceID
	Cluster people.ClusterID
	Manual  bool
}

// Assignments is GetFaceClusterAssignmentsForScope: the memberships of faces of
// the scope's owners (in a Repository, when given).
func (Members) Assignments(scope owner.Scope, repo id.ID) db.Read[[]Assignment] {
	return func(q db.Query) ([]Assignment, error) {
		arg, ok := ownerArg(scope)
		if !ok {
			return nil, nil
		}
		rows, err := assignments(q, assignmentsParams{RepositoryID: optID(repo), OwnerID: arg})
		if err != nil {
			return nil, err
		}
		var out []Assignment
		for _, r := range rows {
			out = append(out, Assignment{Face: people.FaceID(r.FaceID), Cluster: people.ClusterID(r.ClusterID), Manual: r.IsManual == 1})
		}
		return out, nil
	}
}

// ClustersOf is GetFaceClusterMembershipsByFaceIDs: the person of each of the
// faces that has one, among those of the scope's owners.
func (Members) ClustersOf(scope owner.Scope, faces []people.FaceID) db.Read[map[people.FaceID]people.ClusterID] {
	return func(q db.Query) (map[people.FaceID]people.ClusterID, error) {
		out := map[people.FaceID]people.ClusterID{}
		arg, ok := ownerArg(scope)
		if !ok || len(faces) == 0 {
			return out, nil
		}
		// sqlc:unsupported json_each the face list is a json_each table
		rows := q.Rows(`SELECT fcm.face_id, fcm.cluster_id FROM face_cluster_members fcm
			JOIN face_items fi ON fi.id = fcm.face_id JOIN assets a ON a.asset_id = fi.asset_id
			WHERE fcm.face_id IN (SELECT value FROM json_each(?1)) AND (?2 IS NULL OR a.owner_id = ?2)`,
			db.IntegersParam(faces), arg)
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var f, c int64
			if err := rows.Scan(&f, &c); err != nil {
				return nil, err
			}
			out[people.FaceID(f)] = people.ClusterID(c)
		}
		return out, rows.Err()
	}
}
