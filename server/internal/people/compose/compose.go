// Package compose is people-svc's transactions over people/store (DESIGN 6.3
// rule B, 6.6, amendment 564): the rebuild's one writer transaction per
// published face (Publish) and its last transaction, the last refresh with the
// keyed clear of the fence (Finish). It has no schema and no statement of its
// own; every change is a write of people/store, which steps its cell, and the
// recognition's decision is the model's (internal/people).
package compose

import (
	"fmt"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/people"
	peoplestore "lumilio.dev/server/internal/people/store"
)

var (
	clusters = peoplestore.Clusters{}
	members  = peoplestore.Members{}
	faces    = peoplestore.Faces{}
	fence    = peoplestore.RebuildFence{}
)

// Published is what one face's transaction did: the people it founded and
// joined (real ids, in the order of the decision), and whether the decision
// deferred it to the join pass.
type Published struct {
	Created, Joined []people.ClusterID
	Deferred        bool
}

// Publish is one face of the rebuild's `recognizing`, in one db.Write (legacy:
// people/clustering.go:136-162, recognition.go:180-317): the planned face is
// re-read in any state (Faces.Exists; a face gone since the plan writes
// nothing), the faces inserted after the plan's high water are read (at most
// people.RecentLimit), the nodes planned, linked and decided in mode against
// the people of the faces they know, each Action written (Clusters.Create for
// a founded person, its placeholder resolved for later joins, then
// Members.Assign), and every person founded or joined refreshed. A refusal of
// any of them rolls the whole transaction back: nothing of the face is left
// half written. user and space are the recognition scope of the face.
func Publish(sc owner.Scope, user owner.UserID, space string, plan people.Plan, mode people.RecognitionMode) db.Write[Published] {
	return func(tx db.Tx) (Published, error) {
		there, err := faces.Exists(sc, plan.Face.ID)(tx)
		if err != nil {
			return Published{}, fmt.Errorf("load planned face %d: %w", plan.Face.ID, err)
		}
		if !there {
			return Published{}, nil
		}
		recent, err := faces.Vectors(sc, peoplestore.VectorFilter{
			Owner: user, Space: space, MinConf: float64(people.MinScore), After: plan.HighWater, Limit: people.RecentLimit,
		})(tx)
		if err != nil {
			return Published{}, fmt.Errorf("list faces inserted after the recognition plan: %w", err)
		}
		nodes := people.PlanNodes([]people.Node{plan.Face}, recent, mode)
		people.Link(nodes)
		clusterOf, err := members.ClustersOf(sc, people.Known(nodes))(tx)
		if err != nil {
			return Published{}, fmt.Errorf("load face cluster memberships: %w", err)
		}
		rec := people.DecideRecognition(nodes, clusterOf, mode)
		out := Published{Deferred: rec.Deferred}
		founded := map[people.ClusterID]people.ClusterID{}
		var touched []people.ClusterID
		for _, a := range rec.Actions {
			cluster := a.Cluster
			switch {
			case a.Found:
				c, err := clusters.Create(sc, user, a.Face, a.Confidence)(tx)
				if err != nil {
					return Published{}, fmt.Errorf("create face cluster: %w", err)
				}
				founded[a.Cluster], cluster = c, c
				out.Created = append(out.Created, c)
			case cluster < 0:
				cluster = founded[cluster]
				out.Joined = append(out.Joined, cluster)
			default:
				out.Joined = append(out.Joined, cluster)
			}
			if _, err := members.Assign(sc, cluster, a.Face, float64(a.Similarity))(tx); err != nil {
				return Published{}, fmt.Errorf("assign face cluster member: %w", err)
			}
			touched = append(touched, cluster)
		}
		if _, err := clusters.Refresh(sc, touched)(tx); err != nil {
			return Published{}, fmt.Errorf("refresh face clusters: %w", err)
		}
		return out, nil
	}
}

// Finish is the last transaction of the rebuild's `refreshing` (DESIGN 6.6):
// the last affected person refreshed, then the fence cleared, keyed (it goes
// only while it still names f's rebuild). With no affected person it is the
// keyed write of its own (amendment 497). It reports whether a fence row went.
func Finish(sc owner.Scope, f people.Fence, last []people.ClusterID) db.Write[bool] {
	return func(tx db.Tx) (bool, error) {
		if len(last) > 0 {
			if _, err := clusters.Refresh(sc, last)(tx); err != nil {
				return false, fmt.Errorf("refresh face clusters: %w", err)
			}
		}
		cleared, err := fence.Clear(sc, f)(tx)
		if err != nil {
			return false, fmt.Errorf("clear the people rebuild fence: %w", err)
		}
		return cleared, nil
	}
}
