package store

import (
	"errors"
	"fmt"
	"time"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/table"
	"lumilio.dev/server/internal/people"
)

// ownerArg is the owner filter a statement binds from the scope (DESIGN 6.3,
// INV-07): NULL for Everyone and System, which see every owner (the old
// unscoped administrator, B1 to B4), the user's id for an Of scope. The
// invalid scope sees nothing, so ok is false and the caller answers as for a
// row that does not exist.
func ownerArg(scope owner.Scope) (arg *int64, ok bool) {
	if u, one := scope.User(); one {
		v := int64(u)
		return &v, true
	}
	if scope.IsEveryone() || scope.IsSystem() {
		return nil, true
	}
	return nil, false
}

func notFound(what string) error { return fmt.Errorf("%w: %s", people.ErrNotFound, what) }

func noRows(err error) bool { return errors.Is(err, db.ErrNoRows) }

func boolInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

func parseID(s string) (id.ID, error) {
	v, err := id.Parse(s)
	if err != nil {
		return id.ID{}, fmt.Errorf("people store: bad identifier %q: %w", s, err)
	}
	return v, nil
}

// optID is a nullable identifier argument: NULL for the zero id.
func optID(i id.ID) *string {
	if i.IsZero() {
		return nil
	}
	v := i.String()
	return &v
}

// ptr is a non-NULL argument of a nullable column.
func ptr[T any](v T) *T { return &v }

func optTime(t db.Time) *time.Time {
	if !t.Valid {
		return nil
	}
	v := t.Time
	return &v
}

// clusterRow is a face_clusters row.
type clusterRow struct {
	ID        people.ClusterID
	Owner     owner.UserID
	Name      *string
	Rep       *int64
	Score     float64
	Confirmed bool
	Hidden    bool
}

func (r clusterRow) state() people.PersonState {
	return people.PersonOf(true, r.Confirmed, r.Hidden)
}

// loadCluster reads a person row as the old authorizePerson did (service.go:
// 650-659): a missing row, or one of an owner the scope does not see, is
// absent. ok is false then.
func loadCluster(q db.Query, scope owner.Scope, cluster people.ClusterID) (clusterRow, bool, error) {
	arg, seen := ownerArg(scope)
	if !seen {
		return clusterRow{}, false, nil
	}
	r, err := selectCluster(q, selectClusterParams{ClusterID: int64(cluster), OwnerID: arg})
	if noRows(err) {
		return clusterRow{}, false, nil
	}
	if err != nil {
		return clusterRow{}, false, err
	}
	return clusterRow{
		ID: people.ClusterID(r.ClusterID), Owner: owner.UserID(r.OwnerID), Name: r.ClusterName,
		Rep: r.RepresentativeFaceID, Score: r.ConfidenceScore, Confirmed: r.IsConfirmed == 1, Hidden: r.IsHidden == 1,
	}, true, nil
}

// faceFact is what a correction reads of a face: GetFaceForCorrectionScoped
// and GetPersonFaceScoped.
type faceFact struct {
	ID         people.FaceID
	Asset      id.ID
	Confidence float64
	Owner      owner.UserID
	Primary    bool
	Crop       *people.Crop
	Repository id.ID
}

func errorsIsNotFound(err error) bool { return errors.Is(err, people.ErrNotFound) }

// notFoundWith is a refusal of a cell for a face or person that is gone: the
// 404 the cell names, with the cell's reason kept.
func notFoundWith(err error) error {
	var refusal *table.Refusal
	if errors.As(err, &refusal) {
		return fmt.Errorf("%w: %w", people.ErrNotFound, err)
	}
	return err
}
