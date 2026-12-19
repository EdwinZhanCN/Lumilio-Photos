package store

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/table"
	"lumilio.dev/server/internal/place"
)

// Clusters is the only writer of location_clusters and
// location_cluster_assets: machine location-cluster-geocode. A cluster of
// another owner is the same answer as one that does not exist: a read finds
// nothing and a write is refused as the cell of an absent row.
type Clusters struct{}

// ListQuery is the page of the cluster list.
type ListQuery struct {
	// Repository is the canonical lower-case id of a Repository filter, "" for none.
	Repository string
	// Geohash filters on one geohash, "" for none.
	Geohash string
	Limit   int
	Offset  int
}

// ClusterPage is one page of clusters and the count of all that match.
type ClusterPage struct {
	Clusters []place.Cluster
	Total    int64
}

// List reads a page of persisted clusters, the biggest first (legacy:
// ListLocationClusters, CountLocationClusters). The invalid scope sees none.
func (Clusters) List(sc owner.Scope, qy ListQuery) db.Read[ClusterPage] {
	return func(q db.Query) (ClusterPage, error) {
		arg, ok := ownerArg(sc)
		if !ok {
			return ClusterPage{}, nil
		}
		repo, geo := optText(qy.Repository), optText(qy.Geohash)
		var page ClusterPage
		count, err := countClusters(q, countClustersParams{RepositoryID: repo, OwnerID: arg, Geohash: geo})
		if err != nil {
			return ClusterPage{}, fmt.Errorf("count location clusters: %w", err)
		}
		page.Total = count.Total
		rows, err := clusterPage(q, clusterPageParams{RepositoryID: repo, OwnerID: arg, Geohash: geo, Limit: int64(qy.Limit), Offset: int64(qy.Offset)})
		if err != nil {
			return ClusterPage{}, fmt.Errorf("list location clusters: %w", err)
		}
		page.Clusters = make([]place.Cluster, 0, len(rows))
		for _, r := range rows {
			page.Clusters = append(page.Clusters, place.Cluster{
				ID: r.ClusterID, Owner: r.OwnerID, Repository: r.RepositoryID, Geohash: r.Geohash, Precision: int32(r.Precision),
				Latitude: r.CentroidLatitude, Longitude: r.CentroidLongitude, PhotoCount: int32(r.PhotoCount),
				Label: r.Label, Country: r.Country, Region: r.Region, City: r.City, Provider: r.Provider,
				Status: place.ClusterState(r.GeocodeStatus), GeocodedAt: optTime(r.GeocodedAt),
			})
		}
		return page, nil
	}
}

func optText(s string) *string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	return &s
}

// PlacesQuery is the page of the named places.
type PlacesQuery struct {
	// Repository is the canonical lower-case id of a Repository filter, "" for none.
	Repository string
	// Query matches the place name, region or country (case-insensitive substring), "" for none.
	Query  string
	Limit  int
	Offset int
}

// PlacesPage is one page of named places and the count of all that match.
type PlacesPage struct {
	Places []place.Summary
	Total  int64
}

// Places groups the resolved and cached clusters by the folded name, region
// and country of their city (else region, country or label), counts the
// active Assets of each group once, picks the newest as its cover and
// averages the centroids (legacy: ListNamedPlaces, places.go:75-153). The
// invalid scope sees none.
func (Clusters) Places(sc owner.Scope, qy PlacesQuery) db.Read[PlacesPage] {
	return func(q db.Query) (PlacesPage, error) {
		arg, ok := ownerArg(sc)
		if !ok {
			return PlacesPage{Places: []place.Summary{}}, nil
		}
		var pattern *string
		if s := strings.ToLower(strings.TrimSpace(qy.Query)); s != "" {
			p := "%" + s + "%"
			pattern = &p
		}
		rows, err := namedPlaces(q, namedPlacesParams{
			RepositoryID: optText(qy.Repository), OwnerID: arg, Pattern: pattern, Limit: int64(qy.Limit), Offset: int64(qy.Offset),
		})
		if err != nil {
			return PlacesPage{}, fmt.Errorf("list places: %w", err)
		}
		page := PlacesPage{Places: []place.Summary{}}
		for _, r := range rows {
			if page.Total == 0 {
				page.Total = r.TotalCount
			}
			s := place.Summary{Name: r.Name, AssetCount: r.AssetCount, Latitude: r.CentroidLatitude, Longitude: r.CentroidLongitude}
			s.Key, s.Region, s.Country = place.SummaryOf(r.Name, r.Region, r.Country)
			s.CoverAsset, s.LatestTakenAt = r.CoverAssetID, optTime(r.LatestTakenAt)
			page.Places = append(page.Places, s)
		}
		return page, nil
	}
}

// Snapshot is what one rebuild turn plans from: the located photos the scope
// should hold and the clusters it holds.
type Snapshot struct {
	Desired []place.Desired
	Stored  []place.Stored
}

// Snapshot reads, in one snapshot, the active located PHOTOs of owner that
// have a present file in the Repository and the stored clusters of the scope
// with their members (legacy: loadLocationRebuildPlan). A scope the caller
// does not see reads as empty.
func (Clusters) Snapshot(sc owner.Scope, repo id.ID, user owner.UserID) db.Read[Snapshot] {
	return func(q db.Query) (Snapshot, error) {
		if !sees(sc, user) || user <= 0 {
			return Snapshot{}, nil
		}
		var s Snapshot
		desired, err := desiredMembers(q, desiredMembersParams{RepositoryID: repo.String(), OwnerID: int64(user)})
		if err != nil {
			return Snapshot{}, fmt.Errorf("list desired location cluster members: %w", err)
		}
		for _, r := range desired {
			if r.GPSGeohash7 == nil || r.GPSLatitude == nil || r.GPSLongitude == nil {
				return Snapshot{}, fmt.Errorf("list desired location cluster members: asset %s has no location", r.AssetID)
			}
			aid, err := parseID(r.AssetID)
			if err != nil {
				return Snapshot{}, fmt.Errorf("list desired location cluster members: %w", err)
			}
			s.Desired = append(s.Desired, place.Desired{Asset: aid, Geohash: *r.GPSGeohash7, Latitude: *r.GPSLatitude, Longitude: *r.GPSLongitude})
		}

		byID := map[id.ID]int{}
		stored, err := storedClusters(q, storedClustersParams{RepositoryID: repo.String(), OwnerID: int64(user)})
		if err != nil {
			return Snapshot{}, fmt.Errorf("list stored location clusters: %w", err)
		}
		for _, r := range stored {
			cid, err := parseID(r.ClusterID)
			if err != nil {
				return Snapshot{}, fmt.Errorf("list stored location clusters: %w", err)
			}
			byID[cid] = len(s.Stored)
			s.Stored = append(s.Stored, place.Stored{ID: cid, Geohash: r.Geohash, PhotoCount: r.PhotoCount, Latitude: r.CentroidLatitude, Longitude: r.CentroidLongitude})
		}

		members, err := storedMembers(q, storedMembersParams{RepositoryID: repo.String(), OwnerID: int64(user)})
		if err != nil {
			return Snapshot{}, fmt.Errorf("list stored location cluster members: %w", err)
		}
		for _, r := range members {
			cid, err := parseID(r.ClusterID)
			if err != nil {
				return Snapshot{}, fmt.Errorf("list stored location cluster members: %w", err)
			}
			aid, err := parseID(r.AssetID)
			if err != nil {
				return Snapshot{}, fmt.Errorf("list stored location cluster members: %w", err)
			}
			i, ok := byID[cid]
			if !ok {
				return Snapshot{}, fmt.Errorf("stored location membership references unknown cluster %s", cid)
			}
			s.Stored[i].Members = append(s.Stored[i].Members, aid)
		}
		return s, nil
	}
}

// Pending is a cluster that waits for its name.
type Pending struct {
	Cluster   id.ID
	Geohash   string
	Latitude  float64
	Longitude float64
	// Attempts is the provider attempts already made.
	Attempts int64
}

// Pending lists the pending clusters whose backoff has passed at now, the
// biggest first (legacy: ListPendingLocationClusters).
func (Clusters) Pending(sc owner.Scope, now time.Time, limit int) db.Read[[]Pending] {
	return func(q db.Query) ([]Pending, error) {
		arg, ok := ownerArg(sc)
		if !ok {
			return nil, nil
		}
		rows, err := pendingClusters(q, pendingClustersParams{Now: db.TimeOf(now), OwnerID: arg, Limit: int64(limit)})
		if err != nil {
			return nil, fmt.Errorf("list pending location clusters: %w", err)
		}
		var out []Pending
		for _, r := range rows {
			cid, err := parseID(r.ClusterID)
			if err != nil {
				return nil, fmt.Errorf("list pending location clusters: %w", err)
			}
			out = append(out, Pending{Cluster: cid, Geohash: r.Geohash, Latitude: r.CentroidLatitude, Longitude: r.CentroidLongitude, Attempts: r.GeocodeAttemptCount})
		}
		return out, nil
	}
}

// Schedule is how many clusters are pending and the instant the earliest of
// them becomes eligible: the zero time when one is eligible now or none waits.
type Schedule struct {
	Pending int64
	Next    time.Time
}

// Schedule reads the pending clusters' count and next attempt (legacy:
// GetPendingLocationClusterSchedule).
func (Clusters) Schedule(sc owner.Scope) db.Read[Schedule] {
	return func(q db.Query) (Schedule, error) {
		arg, ok := ownerArg(sc)
		if !ok {
			return Schedule{}, nil
		}
		r, err := pendingSchedule(q, pendingScheduleParams{OwnerID: arg})
		if err != nil {
			return Schedule{}, fmt.Errorf("schedule pending location clusters: %w", err)
		}
		s := Schedule{Pending: r.Pending}
		if r.NextAttempt > 0 {
			s.Next = time.UnixMicro(r.NextAttempt).UTC()
		}
		return s, nil
	}
}

// clusterRow is the part of a row a decision reads.
type clusterRow struct {
	state place.ClusterState
	owner owner.UserID
}

// load reads the state of a cluster by id; found is false for no row and for
// a cluster the scope does not see (the same answer, INV-07).
func (Clusters) load(sc owner.Scope, q db.Query, cluster id.ID) (clusterRow, bool, error) {
	r, err := clusterState(q, clusterStateParams{ClusterID: cluster.String()})
	if noRows(err) {
		return clusterRow{}, false, nil
	}
	if err != nil {
		return clusterRow{}, false, fmt.Errorf("read location cluster: %w", err)
	}
	if !sees(sc, owner.UserID(r.OwnerID)) {
		return clusterRow{}, false, nil
	}
	return clusterRow{state: place.ClusterOf(r.GeocodeStatus), owner: owner.UserID(r.OwnerID)}, true, nil
}

// applyMutations writes one turn of a projection: for each mutation the
// events cluster-create, the membership statements, cluster-emptied and
// topology-update, each through its cell (legacy:
// ApplyPreparedLocationRebuildTx). A cell that refuses the event means the
// catalog is no longer what the turn was planned from: the whole transaction
// is stale and is rolled back by the caller.
func (c Clusters) applyMutations(sc owner.Scope, tx db.Tx, repo id.ID, user owner.UserID, muts []place.Mutation, enabled bool) error {
	now := db.TimeOf(tx.Now())
	facts := place.ClusterFacts{Enabled: enabled}
	for _, m := range muts {
		if m.Cluster.IsZero() {
			return fmt.Errorf("%w: a location mutation has no cluster identity", place.ErrIncomplete)
		}
		if m.Create {
			existing, err := clusterStateByGeohash(tx, clusterStateByGeohashParams{OwnerID: int64(user), RepositoryID: repo.String(), Geohash: m.Geohash})
			if err != nil && !noRows(err) {
				return fmt.Errorf("read location cluster by geohash: %w", err)
			}
			if err == nil {
				// The unique geohash conflict: the cell refuses the creation.
				_, derr := place.DecideCluster(place.ClusterOf(existing.GeocodeStatus), place.ClusterOnClusterCreate, facts)
				return stale("cluster of %s exists: %v", m.Geohash, derr)
			}
			eff, err := place.DecideCluster(place.ClusterAbsent, place.ClusterOnClusterCreate, facts)
			if err != nil {
				return err
			}
			if err := createCluster(tx, createClusterParams{
				ClusterID: m.Cluster.String(), OwnerID: int64(user), RepositoryID: repo.String(), Geohash: m.Geohash,
				Precision: int64(place.Precision), CentroidLatitude: m.Latitude, CentroidLongitude: m.Longitude, PhotoCount: m.PhotoCount,
				Provider: providerOf(eff.To), GeocodeStatus: string(eff.To), CreatedAt: now,
			}); err != nil {
				return fmt.Errorf("create location cluster: %w", err)
			}
		}
		for _, a := range m.Delete {
			if err := deleteClusterMember(tx, deleteClusterMemberParams{ClusterID: m.Cluster.String(), AssetID: a.String()}); err != nil {
				return fmt.Errorf("delete location cluster member: %w", err)
			}
		}
		for _, a := range m.Insert {
			if err := insertClusterMember(tx, insertClusterMemberParams{ClusterID: m.Cluster.String(), AssetID: a.String(), CreatedAt: now}); err != nil {
				return fmt.Errorf("insert location cluster member: %w", err)
			}
		}
		if m.DeleteIfEmpty {
			row, found, err := c.load(sc, tx, m.Cluster)
			if err != nil {
				return err
			}
			from := place.ClusterAbsent
			if found {
				from = row.state
			}
			if _, err := place.DecideCluster(from, place.ClusterOnClusterEmptied, facts); err != nil {
				return stale("delete stale location cluster %s: %v", m.Cluster, err)
			}
			n, err := deleteEmptyCluster(tx, deleteEmptyClusterParams{ClusterID: m.Cluster.String()})
			if err != nil {
				return fmt.Errorf("delete stale location cluster: %w", err)
			}
			if n != 1 {
				return stale("delete stale location cluster %s: affected=%d", m.Cluster, n)
			}
		}
		if m.UpdateTopology {
			row, found, err := c.load(sc, tx, m.Cluster)
			if err != nil {
				return err
			}
			from := place.ClusterAbsent
			if found {
				from = row.state
			}
			eff, err := place.DecideCluster(from, place.ClusterOnTopologyUpdate, facts)
			if err != nil {
				return stale("update location cluster %s: %v", m.Cluster, err)
			}
			n, err := updateClusterTopology(tx, updateClusterTopologyParams{
				CentroidLatitude: m.Latitude, CentroidLongitude: m.Longitude, PhotoCount: m.PhotoCount,
				Provider: providerOf(eff.To), GeocodeStatus: string(eff.To), UpdatedAt: now, ClusterID: m.Cluster.String(),
			})
			if err != nil {
				return fmt.Errorf("update location cluster topology: %w", err)
			}
			if n != 1 {
				return stale("update location cluster %s: affected=%d", m.Cluster, n)
			}
		}
	}
	return nil
}

// Resolved is one cluster's outcome of a resolution batch: the event it
// raises (cache-hit, provider-ok, provider-retryable or provider-fatal), the
// names, and for a provider answer the cache row.
type Resolved struct {
	Cluster   id.ID
	Geohash   string
	Latitude  float64
	Longitude float64
	Event     place.ClusterEvent
	SourceKey string
	Provider  string
	Language  string
	Label     *string
	Country   *string
	Region    *string
	City      *string
	Raw       []byte
	// Attempts is the attempt count a retry or a failure stores.
	Attempts int64
	// Next is the instant of the next attempt of a retry, zero for none.
	Next time.Time
}

// applyResolved writes the outcomes of one batch (legacy:
// ApplyPreparedLocationResolutionTx): a provider answer is cached whatever
// became of its cluster, and each cluster takes its event through the cell;
// a cluster that is gone, or no longer pending, refuses and keeps its row.
func (c Clusters) applyResolved(sc owner.Scope, tx db.Tx, items []Resolved) error {
	at := tx.Now()
	for _, it := range items {
		if it.Cluster.IsZero() {
			return fmt.Errorf("%w: a location resolution item has no cluster identity", place.ErrIncomplete)
		}
		if !it.Event.Resolves() {
			return fmt.Errorf("%w: unsupported prepared location event %q", place.ErrIncomplete, it.Event)
		}
		if it.Event == place.ClusterOnProviderOk {
			if err := (Cache{}).upsert(tx, CacheEntry{SourceKey: it.SourceKey, Geohash: it.Geohash, Provider: it.Provider, Language: it.Language,
				Latitude: it.Latitude, Longitude: it.Longitude, Label: it.Label, Country: it.Country, Region: it.Region, City: it.City,
				Raw: it.Raw, QueriedAt: at, ExpiresAt: at.Add(place.CacheTTL)}); err != nil {
				return err
			}
		}
		row, found, err := c.load(sc, tx, it.Cluster)
		if err != nil {
			return err
		}
		from := place.ClusterAbsent
		if found {
			from = row.state
		}
		eff, err := place.DecideCluster(from, it.Event, place.ClusterFacts{Enabled: true})
		if err != nil {
			var refusal *table.Refusal
			if errors.As(err, &refusal) {
				continue // E131: a result for a cluster the cell does not take is ignored
			}
			return err
		}
		if it.Event == place.ClusterOnCacheHit || it.Event == place.ClusterOnProviderOk {
			provider := it.Provider
			err = nameCluster(tx, nameClusterParams{
				Label: it.Label, Country: it.Country, Region: it.Region, City: it.City, Provider: &provider,
				GeocodeStatus: string(eff.To), GeocodedAt: db.TimeOf(at), ClusterID: it.Cluster.String(),
			})
		} else {
			err = attemptCluster(tx, attemptClusterParams{
				GeocodeStatus: string(eff.To), GeocodeAttemptCount: it.Attempts, GeocodeNextAttemptAt: optTimeArg(it.Next),
				GeocodedAt: db.TimeOf(at), ClusterID: it.Cluster.String(),
			})
		}
		if err != nil {
			return fmt.Errorf("publish location result: %w", err)
		}
	}
	return nil
}

// settingsStatement runs the statement of one of the three settings events
// for the clusters of one state (legacy: DisableUnresolvedLocationClusters,
// ResetLocationClustersForGeocodingSource,
// ResetLocationClustersForGeocodingUserAgent).
func settingsStatement(tx db.Tx, ev place.ClusterEvent, to, from place.ClusterState, arg *int64) error {
	switch ev {
	case place.ClusterOnGeocodingDisabled:
		return disableClusters(tx, disableClustersParams{ToStatus: string(to), FromStatus: string(from), OwnerID: arg})
	case place.ClusterOnSourceChanged:
		return resetClustersForSource(tx, resetClustersForSourceParams{ToStatus: string(to), FromStatus: string(from), OwnerID: arg})
	case place.ClusterOnUserAgentChanged:
		return resetClustersForUserAgent(tx, resetClustersForUserAgentParams{ToStatus: string(to), FromStatus: string(from), OwnerID: arg})
	case place.ClusterOnClusterCreate, place.ClusterOnTopologyUpdate, place.ClusterOnCacheHit, place.ClusterOnProviderOk,
		place.ClusterOnProviderRetryable, place.ClusterOnProviderFatal, place.ClusterOnClusterEmptied, place.ClusterOnRestart,
		place.ClusterOnRepositoryDelete:
	}
	return fmt.Errorf("%w: %v is not a settings event", place.ErrTarget, ev)
}

// providerOf is the provider a created or moved cluster stores: 'disabled'
// for a disabled cluster, NULL otherwise.
func providerOf(to place.ClusterState) *string {
	if to != place.ClusterDisabled {
		return nil
	}
	p := place.ProviderDisabled
	return &p
}

// applyGeocodingChange is the event geocoding-disabled, source-changed or
// user-agent-changed on every cluster the scope sees: for each state the cell
// says whether the old statement matched and where the row goes, and one
// statement per state writes it (legacy: DisableUnresolvedLocationClusters,
// ResetLocationClustersForGeocodingSource, ResetLocationClustersForGeocodingUserAgent).
func (Clusters) applyGeocodingChange(sc owner.Scope, tx db.Tx, ev place.ClusterEvent) error {
	arg, ok := ownerArg(sc)
	if !ok {
		return nil
	}
	for _, from := range []place.ClusterState{place.ClusterPending, place.ClusterDisabled, place.ClusterCached, place.ClusterResolved, place.ClusterFailed} {
		eff, err := place.DecideCluster(from, ev, place.ClusterFacts{})
		if err != nil {
			return err
		}
		if !eff.Touch {
			continue
		}
		if err := settingsStatement(tx, ev, eff.To, from, arg); err != nil {
			return fmt.Errorf("%v of location clusters: %w", ev, err)
		}
	}
	return nil
}

// PlacesResult is a page of named places and whether geocoding is enabled,
// read in one snapshot.
type PlacesResult struct {
	PlacesPage
	GeocodingEnabled bool
}

// PlacesWithSettings is Places with the geocoding setting the page reports
// (legacy: ListPlaces read it beside the page, places.go:107-114).
func (c Clusters) PlacesWithSettings(sc owner.Scope, qy PlacesQuery) db.Read[PlacesResult] {
	return func(q db.Query) (PlacesResult, error) {
		page, err := c.Places(sc, qy)(q)
		if err != nil {
			return PlacesResult{}, err
		}
		g, err := loadGeocoding(q)
		if err != nil {
			return PlacesResult{}, err
		}
		return PlacesResult{PlacesPage: page, GeocodingEnabled: g.Geocoding.IsEnabled()}, nil
	}
}
