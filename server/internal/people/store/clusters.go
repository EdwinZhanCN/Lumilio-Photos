package store

import (
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/people"
)

// Clusters is the only writer of face_clusters: machine person-cluster. A
// person is not repository-scoped; authorization is the scope seeing the
// cluster's owner, and a cluster of another owner is the same answer as one
// that does not exist (ErrNotFound, legacy: sql.ErrNoRows, 404).
type Clusters struct{}

// personOf is a person as ListPeople and SelectPerson read it: the count of
// its active faces in the Repository filter and its cover face, the
// representative when it has a crop, else the best face with one
// (people.sql:36-110). Both statements return the same columns.
func personOf(r listPeopleRow) (people.Person, error) {
	p := people.Person{
		ID: people.ClusterID(r.ClusterID), Owner: owner.UserID(r.OwnerID), Name: people.NormalizeName(r.ClusterName),
		IsConfirmed: r.IsConfirmed == 1, IsHidden: r.IsHidden == 1, HiddenAt: optTime(r.HiddenAt),
		MemberCount: r.MemberCount, AssetCount: r.AssetCount, CoverFace: people.FaceID(r.CoverFaceID),
		CreatedAt: r.CreatedAt.Time, UpdatedAt: r.UpdatedAt.Time,
	}
	if r.RepresentativeAssetID != nil {
		var err error
		if p.RepresentativeAsset, err = parseID(*r.RepresentativeAssetID); err != nil {
			return people.Person{}, err
		}
	}
	return p, nil
}

// Page is a page of people with the total behind it.
type Page struct {
	People []people.Person
	Total  int64
}

// ListQuery is the filter of List. A zero Repository lists people of every
// Repository; the page is clamped as the old handlers did (limit < 1 is the
// default, above the maximum the maximum, offset < 0 is 0).
type ListQuery struct {
	Repository    id.ID
	IncludeHidden bool
	Limit, Offset int
}

// pageBounds clamps a page as the old handlers did (people.go:580-592): a
// limit below 1 is the default, one above the maximum is the maximum, a
// negative offset is 0. Each list has its own bounds.
func pageBounds(limit, offset, def, maxLimit int) (int, int) {
	if limit <= 0 {
		limit = def
	}
	return min(limit, maxLimit), max(offset, 0)
}

// List is ListPeopleScoped with its count: the people of the scope's owners
// that have an active face in the Repository, confirmed first, then by
// member count, update time and id, newest first.
func (Clusters) List(scope owner.Scope, qy ListQuery) db.Read[Page] {
	return func(q db.Query) (Page, error) {
		arg, ok := ownerArg(scope)
		if !ok {
			return Page{}, nil
		}
		limit, offset := pageBounds(qy.Limit, qy.Offset, people.PeoplePageDefault, people.PeoplePageMax)
		total, err := countPeople(q, countPeopleParams{IncludeHidden: boolInt(qy.IncludeHidden), OwnerID: arg, RepositoryID: optID(qy.Repository)})
		if err != nil {
			return Page{}, err
		}
		rows, err := listPeople(q, listPeopleParams{
			IncludeHidden: boolInt(qy.IncludeHidden), OwnerID: arg, RepositoryID: optID(qy.Repository),
			Limit: int64(limit), Offset: int64(offset),
		})
		if err != nil {
			return Page{}, err
		}
		page := Page{Total: total.Total, People: []people.Person{}}
		for _, r := range rows {
			p, err := personOf(r)
			if err != nil {
				return Page{}, err
			}
			page.People = append(page.People, p)
		}
		return page, nil
	}
}

// getPerson is GetPersonByIDScoped: a person with at least one active face in
// the Repository filter, of an owner the scope sees.
func getPerson(q db.Query, scope owner.Scope, cluster people.ClusterID, repo id.ID) (people.Person, error) {
	arg, ok := ownerArg(scope)
	if !ok {
		return people.Person{}, notFound("person")
	}
	r, err := selectPerson(q, selectPersonParams{ClusterID: int64(cluster), OwnerID: arg, RepositoryID: optID(repo)})
	if noRows(err) {
		return people.Person{}, notFound("person")
	}
	if err != nil {
		return people.Person{}, err
	}
	return personOf(listPeopleRow(r))
}

// Get is GetPerson: ErrNotFound for a person the scope does not see, or one
// with no active face in the Repository.
func (Clusters) Get(scope owner.Scope, cluster people.ClusterID, repo id.ID) db.Read[people.Person] {
	return func(q db.Query) (people.Person, error) { return getPerson(q, scope, cluster, repo) }
}

// Rename is event rename: a person that Get sees takes the trimmed name and is
// confirmed (api/people/people.go:281-293: the handler looks the person up
// before it renames). A blank name is ErrInvalid; a person the scope does not
// see is Absent, ErrNotFound; a live person Get does not see (every face on
// an Asset that is not active) steps its own state's cell, whose refusal is
// ErrNotFound (amendment 560). Each writes nothing.
func (Clusters) Rename(scope owner.Scope, cluster people.ClusterID, name string) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) {
		state, err := stateOf(tx, scope, cluster)
		if err != nil {
			return struct{}{}, err
		}
		readable := false
		if state != people.PersonAbsent {
			if _, err := getPerson(tx, scope, cluster, id.ID{}); err == nil {
				readable = true
			} else if !errorsIsNotFound(err) {
				return struct{}{}, err
			}
		}
		to, trimmed, err := people.DecideRename(state, readable, name)
		if err != nil {
			return struct{}{}, err
		}
		return struct{}{}, renamePerson(tx, renamePersonParams{
			ClusterID: int64(cluster), ClusterName: &trimmed, IsConfirmed: boolInt(to.Confirmed()), UpdatedAt: db.TimeOf(tx.Now()),
		})
	}
}

// SetHidden is events hide and unhide: the flag is set, hidden_at with it
// (now when hiding a shown person, NULL when showing); a repeated hide keeps
// hidden_at and refreshes only updated_at (QUESTIONS E180; amendment 562).
// Names and members are untouched. A person the scope does not see is
// ErrNotFound.
func (Clusters) SetHidden(scope owner.Scope, cluster people.ClusterID, hidden bool) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) {
		state, err := stateOf(tx, scope, cluster)
		if err != nil {
			return struct{}{}, err
		}
		to, err := people.DecideHide(state, hidden)
		if err != nil {
			return struct{}{}, err
		}
		var hiddenAt db.Time // NULL when showing
		if to.Hidden() {
			hiddenAt = db.TimeOf(tx.Now())
		}
		return struct{}{}, setPersonHidden(tx, setPersonHiddenParams{
			ClusterID: int64(cluster), IsHidden: boolInt(to.Hidden()), HiddenAt: hiddenAt,
			KeepHiddenAt: boolInt(state.Hidden() && to.Hidden()), UpdatedAt: db.TimeOf(tx.Now()),
		})
	}
}

func stateOf(q db.Query, scope owner.Scope, cluster people.ClusterID) (people.PersonState, error) {
	c, found, err := loadCluster(q, scope, cluster)
	if err != nil {
		return people.PersonAbsent, err
	}
	if !found {
		return people.PersonAbsent, nil
	}
	return c.state(), nil
}

// SetCover is event set-cover: the face becomes the representative and its
// confidence the person's score. The face must be a member of the person on
// an active Asset (GetPersonFaceScoped); else the cell's refusal, ErrNotFound,
// and nothing changes (amendment 497).
func (Clusters) SetCover(scope owner.Scope, cluster people.ClusterID, face people.FaceID) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) {
		state, err := stateOf(tx, scope, cluster)
		if err != nil {
			return struct{}{}, err
		}
		var f faceFact
		var member bool
		if state != people.PersonAbsent {
			if f, member, err = memberFace(tx, scope, cluster, face); err != nil {
				return struct{}{}, err
			}
		}
		if _, err := people.DecideSetCover(state, member); err != nil {
			return struct{}{}, err
		}
		return struct{}{}, setPersonCover(tx, setPersonCoverParams{
			ClusterID: int64(cluster), RepresentativeFaceID: ptr(int64(f.ID)), ConfidenceScore: f.Confidence, UpdatedAt: db.TimeOf(tx.Now()),
		})
	}
}

// Merged is the outcome of a merge.
type Merged struct {
	// Sources are the people folded in, now absent.
	Sources []people.ClusterID
}

// Merge is events merge-target and merge-source: every member of each source
// becomes a manual member of the target, the source is deleted, and the
// target keeps its name and flags (service.go:771-813). Repeats and the target
// among the sources are dropped. A target or source the scope does not see is
// ErrNotFound, a source of another owner than the target's ErrCrossOwner, no
// source ErrMergeNoSource; each changes nothing.
func (Clusters) Merge(scope owner.Scope, target people.ClusterID, sources []people.ClusterID) db.Write[Merged] {
	return func(tx db.Tx) (Merged, error) {
		person := func(c people.ClusterID) (people.MergePerson, error) {
			row, found, err := loadCluster(tx, scope, c)
			if err != nil || !found {
				return people.MergePerson{State: people.PersonAbsent}, err
			}
			return people.MergePerson{State: row.state(), Owner: row.Owner}, nil
		}
		tp, err := person(target)
		if err != nil {
			return Merged{}, err
		}
		set := people.MergeSet(target, sources)
		sps := make([]people.MergePerson, 0, len(set))
		for _, sid := range set {
			sp, err := person(sid)
			if err != nil {
				return Merged{}, err
			}
			sps = append(sps, sp)
		}
		if _, err := people.DecideMerge(tp, sps); err != nil {
			return Merged{}, err
		}
		for _, sid := range set {
			if err := (Members{}).absorb(tx, target, sid); err != nil {
				return Merged{}, err
			}
			if err := (Clusters{}).remove(tx, sid); err != nil {
				return Merged{}, err
			}
		}
		if err := (Clusters{}).refresh(tx, target); err != nil {
			return Merged{}, err
		}
		return Merged{Sources: set}, nil
	}
}

// Create is event recognize-create: recognition makes a new unnamed,
// unconfirmed cluster for a face, owned by owner. The scope must see that
// owner (System and Everyone do), else ErrNotFound.
func (Clusters) Create(scope owner.Scope, user owner.UserID, representative people.FaceID, confidence float64) db.Write[people.ClusterID] {
	return func(tx db.Tx) (people.ClusterID, error) {
		if !scope.Sees(user) || user <= 0 {
			return 0, notFound("owner")
		}
		if _, err := people.DecideRecognizeCreate(people.PersonAbsent); err != nil {
			return 0, err
		}
		n, err := createCluster(tx, createClusterParams{
			OwnerID: int64(user), RepresentativeFaceID: ptr(int64(representative)), ConfidenceScore: confidence, CreatedAt: db.TimeOf(tx.Now()),
		})
		return people.ClusterID(n), err
	}
}

// Refresh is event emptied for the clusters a write touched: a person with no
// member is deleted, named or not (service.go:493-497); any other gets the
// representative, score and member count of its best member (primary, then
// confidence, size, lowest id). A cluster that does not exist, or that the
// scope does not see, is left alone.
func (Clusters) Refresh(scope owner.Scope, clusters []people.ClusterID) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) {
		for _, c := range people.UniqueClusters(clusters) {
			if _, found, err := loadCluster(tx, scope, c); err != nil {
				return struct{}{}, err
			} else if !found {
				continue
			}
			if err := (Clusters{}).refresh(tx, c); err != nil {
				return struct{}{}, err
			}
		}
		return struct{}{}, nil
	}
}

// remove deletes a person row, in the caller's transaction.
func (Clusters) remove(tx db.Tx, cluster people.ClusterID) error {
	return deleteCluster(tx, deleteClusterParams{ClusterID: int64(cluster)})
}

// refresh is event emptied for one person, in the caller's transaction: it
// loads the person and its members, decides (people.DecideEmptied), and
// either deletes the person or sets the representative, score and member count
// of its best member (people.BetterRepresentative). A person that does not
// exist is left alone.
func (Clusters) refresh(tx db.Tx, cluster people.ClusterID) error {
	c, found, err := loadCluster(tx, owner.System(), cluster)
	if err != nil || !found {
		return err
	}
	rows, err := clusterMembers(tx, clusterMembersParams{ClusterID: int64(cluster)})
	if err != nil {
		return err
	}
	var best people.Candidate
	var members int64
	for _, r := range rows {
		cand := people.Candidate{ID: people.FaceID(r.ID), Primary: r.IsPrimary == 1, Conf: r.Confidence, Size: r.FaceSize}
		if members == 0 || people.BetterRepresentative(cand, best) {
			best = cand
		}
		members++
	}
	to, err := people.DecideEmptied(c.state(), members)
	if err != nil {
		return err
	}
	if to == people.PersonAbsent {
		return (Clusters{}).remove(tx, cluster)
	}
	return refreshCluster(tx, refreshClusterParams{
		ClusterID: int64(cluster), RepresentativeFaceID: ptr(int64(best.ID)), ConfidenceScore: best.Conf,
		MemberCount: members, UpdatedAt: db.TimeOf(tx.Now()),
	})
}

// sweep steps every empty person of the scope's owners through
// people.DecideSweep (event rebuild-sweep) and deletes those it decides
// Absent; a confirmed one the sweep after recognition spares keeps its state
// (amendment 497). It reports the number deleted, in the caller's transaction.
// A refusal of a cell is returned and the transaction rolls back.
func (Clusters) sweep(tx db.Tx, scope owner.Scope, spareConfirmed bool) (int64, error) {
	arg, ok := ownerArg(scope)
	if !ok {
		return 0, nil
	}
	rows, err := sweepClusters(tx, sweepClustersParams{OwnerID: arg})
	if err != nil {
		return 0, err
	}
	var doomed []people.ClusterID
	for _, r := range rows {
		from := people.PersonOf(true, r.IsConfirmed == 1, r.IsHidden == 1)
		to, err := people.DecideSweep(from, r.Members, spareConfirmed)
		if err != nil {
			return 0, err
		}
		if to == people.PersonAbsent {
			doomed = append(doomed, people.ClusterID(r.ClusterID))
		}
	}
	for _, cid := range doomed {
		if err := (Clusters{}).remove(tx, cid); err != nil {
			return 0, err
		}
	}
	return int64(len(doomed)), nil
}

// SweepEmpty is event rebuild-sweep: the clusters of the scope's owners that
// have no member are deleted. After recognition the confirmed ones are spared
// (DeleteEmptyUnconfirmedFaceClusters); the reset in front of a rebuild
// deletes every empty one (DeleteEmptyFaceClusters). It reports the number
// deleted.
//
// TODO(port): the old statements deleted the empty clusters of every owner; here
// only those of the scope's owners go (INV-07), so another owner's empty
// cluster waits for that owner's own refresh or rebuild.
func (Clusters) SweepEmpty(scope owner.Scope, spareConfirmed bool) db.Write[int64] {
	return func(tx db.Tx) (int64, error) { return (Clusters{}).sweep(tx, scope, spareConfirmed) }
}

// FacePage is a page of the faces of a person.
type FacePage struct {
	Faces []people.PersonFace
	Total int64
}

// Faces is ListPersonFaces: the active faces of a person the scope sees, the
// representative flagged, primary first, then confidence, size and id.
// repo only filters which faces are listed. A person the scope does not see
// is ErrNotFound.
func (Clusters) Faces(scope owner.Scope, cluster people.ClusterID, repo id.ID, limit, offset int) db.Read[FacePage] {
	return func(q db.Query) (FacePage, error) {
		c, found, err := loadCluster(q, scope, cluster)
		if err != nil {
			return FacePage{}, err
		}
		if !found {
			return FacePage{}, notFound("person")
		}
		arg, _ := ownerArg(scope)
		limit, offset = pageBounds(limit, offset, people.FacesPageDefault, people.FacesPageMax)
		total, err := countPersonFaces(q, countPersonFacesParams{ClusterID: int64(cluster), OwnerID: arg, RepositoryID: optID(repo)})
		if err != nil {
			return FacePage{}, err
		}
		rows, err := personFaces(q, personFacesParams{
			ClusterID: int64(cluster), OwnerID: arg, RepositoryID: optID(repo), Limit: int64(limit), Offset: int64(offset),
		})
		if err != nil {
			return FacePage{}, err
		}
		page := FacePage{Total: total.Total, Faces: []people.PersonFace{}}
		for _, r := range rows {
			f := people.PersonFace{
				ID: people.FaceID(r.ID), Confidence: r.Confidence, IsManual: r.IsManual == 1, HasCrop: r.HasCrop,
				Filename: r.OriginalFilename, TakenTime: optTime(r.TakenTime), UploadTime: optTime(r.UploadTime),
				IsRepresentative: c.Rep != nil && *c.Rep == r.ID,
			}
			if f.Asset, err = parseID(r.AssetID); err != nil {
				return FacePage{}, err
			}
			page.Faces = append(page.Faces, f)
		}
		return page, nil
	}
}

// CropOf is a face crop to serve: the artifact and the Repository holding it.
type CropOf struct {
	Face       people.FaceID
	Repository id.ID
	Crop       people.Crop
}

// Crop is GetPersonFaceCrop: the crop of a face that is a member of the
// person, on an active Asset, in an Repository (the face's own). A face
// without a crop is ErrNotFound as well.
func (Clusters) Crop(scope owner.Scope, cluster people.ClusterID, face people.FaceID, repo id.ID) db.Read[CropOf] {
	return func(q db.Query) (CropOf, error) {
		arg, ok := ownerArg(scope)
		if !ok {
			return CropOf{}, notFound("face")
		}
		r, err := personFaceCrop(q, personFaceCropParams{ClusterID: int64(cluster), OwnerID: arg, RepositoryID: optID(repo), FaceID: int64(face)})
		fence, version, name, repository := r.CropFence, r.CropVersion, r.CropName, r.RepositoryID
		if noRows(err) || err == nil && (fence == nil || version == nil || name == nil || repository == nil) {
			return CropOf{}, notFound("face crop")
		}
		if err != nil {
			return CropOf{}, err
		}
		rid, err := parseID(*repository)
		if err != nil {
			return CropOf{}, err
		}
		return CropOf{Face: face, Repository: rid, Crop: people.Crop{Fence: *fence, Version: *version, Name: *name}}, nil
	}
}

// memberFace is GetPersonFaceScoped without a Repository filter: the face is a
// member of the cluster, on an active Asset, with a Repository, of an owner the
// scope sees.
func memberFace(q db.Query, scope owner.Scope, cluster people.ClusterID, face people.FaceID) (faceFact, bool, error) {
	arg, ok := ownerArg(scope)
	if !ok {
		return faceFact{}, false, nil
	}
	r, err := selectMemberFace(q, selectMemberFaceParams{ClusterID: int64(cluster), OwnerID: arg, FaceID: int64(face)})
	if noRows(err) {
		return faceFact{}, false, nil
	}
	if err != nil {
		return faceFact{}, false, err
	}
	f := faceFact{ID: people.FaceID(r.ID), Confidence: r.Confidence, Owner: owner.UserID(r.OwnerID)}
	if f.Asset, err = parseID(r.AssetID); err != nil {
		return faceFact{}, false, err
	}
	return f, true, nil
}
