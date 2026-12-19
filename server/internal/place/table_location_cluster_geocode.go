package place

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine location-cluster-geocode (DESIGN 5.3): the cells of
// migration/design/machines/location-cluster-geocode.md, checked cell by cell by tabletest.Conform.

// ClusterState is a state of location-cluster-geocode; its text is the row label of the machine file.
type ClusterState string

// ClusterEvent is an event of location-cluster-geocode; its text is the column of the machine file.
type ClusterEvent string

// States of location-cluster-geocode.
const (
	ClusterAbsent   ClusterState = "Absent"
	ClusterPending  ClusterState = "pending"
	ClusterDisabled ClusterState = "disabled"
	ClusterCached   ClusterState = "cached"
	ClusterResolved ClusterState = "resolved"
	ClusterFailed   ClusterState = "failed"
)

// Events of location-cluster-geocode.
const (
	ClusterOnClusterCreate     ClusterEvent = "cluster-create"
	ClusterOnTopologyUpdate    ClusterEvent = "topology-update"
	ClusterOnCacheHit          ClusterEvent = "cache-hit"
	ClusterOnProviderOk        ClusterEvent = "provider-ok"
	ClusterOnProviderRetryable ClusterEvent = "provider-retryable"
	ClusterOnProviderFatal     ClusterEvent = "provider-fatal"
	ClusterOnGeocodingDisabled ClusterEvent = "geocoding-disabled"
	ClusterOnSourceChanged     ClusterEvent = "source-changed"
	ClusterOnUserAgentChanged  ClusterEvent = "user-agent-changed"
	ClusterOnClusterEmptied    ClusterEvent = "cluster-emptied"
	ClusterOnRestart           ClusterEvent = "restart"
	ClusterOnRepositoryDelete  ClusterEvent = "repository-delete"
)

var clusterTableStates = []ClusterState{ClusterAbsent, ClusterPending, ClusterDisabled, ClusterCached, ClusterResolved, ClusterFailed}
var clusterTableEvents = []ClusterEvent{ClusterOnClusterCreate, ClusterOnTopologyUpdate, ClusterOnCacheHit, ClusterOnProviderOk, ClusterOnProviderRetryable, ClusterOnProviderFatal, ClusterOnGeocodingDisabled, ClusterOnSourceChanged, ClusterOnUserAgentChanged, ClusterOnClusterEmptied, ClusterOnRestart, ClusterOnRepositoryDelete}

// ClusterTable is migration/design/machines/location-cluster-geocode.md.
var ClusterTable = table.New("location-cluster-geocode", clusterTableStates, clusterTableEvents,
	// Absent
	table.Go(ClusterAbsent, ClusterOnClusterCreate, ClusterPending, ClusterDisabled),
	table.Refuse[ClusterState, ClusterEvent](ClusterAbsent, ClusterOnTopologyUpdate, "no row: `UPDATE ... WHERE cluster_id` matches nothing; service.go:415-420 raises an error if affected != 1"),
	table.Refuse[ClusterState, ClusterEvent](ClusterAbsent, ClusterOnCacheHit, "not-applicable"),
	table.Refuse[ClusterState, ClusterEvent](ClusterAbsent, ClusterOnProviderOk, "not-applicable"),
	table.Refuse[ClusterState, ClusterEvent](ClusterAbsent, ClusterOnProviderRetryable, "not-applicable"),
	table.Refuse[ClusterState, ClusterEvent](ClusterAbsent, ClusterOnProviderFatal, "not-applicable"),
	table.Go(ClusterAbsent, ClusterOnGeocodingDisabled, ClusterAbsent),
	table.Go(ClusterAbsent, ClusterOnSourceChanged, ClusterAbsent),
	table.Go(ClusterAbsent, ClusterOnUserAgentChanged, ClusterAbsent),
	table.Refuse[ClusterState, ClusterEvent](ClusterAbsent, ClusterOnClusterEmptied, "no row"),
	table.Go(ClusterAbsent, ClusterOnRestart, ClusterAbsent),
	table.Go(ClusterAbsent, ClusterOnRepositoryDelete, ClusterAbsent),
	// pending
	table.Refuse[ClusterState, ClusterEvent](ClusterPending, ClusterOnClusterCreate, "unique geohash conflict; undecided in the old code if CreateLocationCluster errors"),
	table.Go(ClusterPending, ClusterOnTopologyUpdate, ClusterPending, ClusterDisabled),
	table.Go(ClusterPending, ClusterOnCacheHit, ClusterCached),
	table.Go(ClusterPending, ClusterOnProviderOk, ClusterResolved),
	table.Go(ClusterPending, ClusterOnProviderRetryable, ClusterPending),
	table.Go(ClusterPending, ClusterOnProviderFatal, ClusterFailed),
	table.Go(ClusterPending, ClusterOnGeocodingDisabled, ClusterDisabled),
	table.Go(ClusterPending, ClusterOnSourceChanged, ClusterPending),
	table.Go(ClusterPending, ClusterOnUserAgentChanged, ClusterPending),
	table.Go(ClusterPending, ClusterOnClusterEmptied, ClusterAbsent),
	table.Go(ClusterPending, ClusterOnRestart, ClusterPending),
	table.Go(ClusterPending, ClusterOnRepositoryDelete, ClusterAbsent),
	// disabled
	table.Refuse[ClusterState, ClusterEvent](ClusterDisabled, ClusterOnClusterCreate, "not-applicable"),
	table.Go(ClusterDisabled, ClusterOnTopologyUpdate, ClusterPending, ClusterDisabled),
	table.Refuse[ClusterState, ClusterEvent](ClusterDisabled, ClusterOnCacheHit, "not-applicable"),
	table.Refuse[ClusterState, ClusterEvent](ClusterDisabled, ClusterOnProviderOk, "not-applicable"),
	table.Refuse[ClusterState, ClusterEvent](ClusterDisabled, ClusterOnProviderRetryable, "not-applicable"),
	table.Refuse[ClusterState, ClusterEvent](ClusterDisabled, ClusterOnProviderFatal, "not-applicable"),
	table.Go(ClusterDisabled, ClusterOnGeocodingDisabled, ClusterDisabled),
	table.Go(ClusterDisabled, ClusterOnSourceChanged, ClusterPending),
	table.Go(ClusterDisabled, ClusterOnUserAgentChanged, ClusterPending),
	table.Go(ClusterDisabled, ClusterOnClusterEmptied, ClusterAbsent),
	table.Go(ClusterDisabled, ClusterOnRestart, ClusterDisabled),
	table.Go(ClusterDisabled, ClusterOnRepositoryDelete, ClusterAbsent),
	// cached
	table.Refuse[ClusterState, ClusterEvent](ClusterCached, ClusterOnClusterCreate, "not-applicable"),
	table.Go(ClusterCached, ClusterOnTopologyUpdate, ClusterPending, ClusterDisabled),
	table.Go(ClusterCached, ClusterOnCacheHit, ClusterCached),
	table.Refuse[ClusterState, ClusterEvent](ClusterCached, ClusterOnProviderOk, "not-applicable"),
	table.Refuse[ClusterState, ClusterEvent](ClusterCached, ClusterOnProviderRetryable, "not-applicable"),
	table.Refuse[ClusterState, ClusterEvent](ClusterCached, ClusterOnProviderFatal, "not-applicable"),
	table.Go(ClusterCached, ClusterOnGeocodingDisabled, ClusterCached),
	table.Go(ClusterCached, ClusterOnSourceChanged, ClusterPending),
	table.Go(ClusterCached, ClusterOnUserAgentChanged, ClusterCached),
	table.Go(ClusterCached, ClusterOnClusterEmptied, ClusterAbsent),
	table.Go(ClusterCached, ClusterOnRestart, ClusterCached),
	table.Go(ClusterCached, ClusterOnRepositoryDelete, ClusterAbsent),
	// resolved
	table.Refuse[ClusterState, ClusterEvent](ClusterResolved, ClusterOnClusterCreate, "not-applicable"),
	table.Go(ClusterResolved, ClusterOnTopologyUpdate, ClusterPending, ClusterDisabled),
	table.Refuse[ClusterState, ClusterEvent](ClusterResolved, ClusterOnCacheHit, "not-applicable"),
	table.Refuse[ClusterState, ClusterEvent](ClusterResolved, ClusterOnProviderOk, "not-applicable"),
	table.Refuse[ClusterState, ClusterEvent](ClusterResolved, ClusterOnProviderRetryable, "not-applicable"),
	table.Refuse[ClusterState, ClusterEvent](ClusterResolved, ClusterOnProviderFatal, "not-applicable"),
	table.Go(ClusterResolved, ClusterOnGeocodingDisabled, ClusterResolved),
	table.Go(ClusterResolved, ClusterOnSourceChanged, ClusterPending),
	table.Go(ClusterResolved, ClusterOnUserAgentChanged, ClusterResolved),
	table.Go(ClusterResolved, ClusterOnClusterEmptied, ClusterAbsent),
	table.Go(ClusterResolved, ClusterOnRestart, ClusterResolved),
	table.Go(ClusterResolved, ClusterOnRepositoryDelete, ClusterAbsent),
	// failed
	table.Refuse[ClusterState, ClusterEvent](ClusterFailed, ClusterOnClusterCreate, "not-applicable"),
	table.Go(ClusterFailed, ClusterOnTopologyUpdate, ClusterPending, ClusterDisabled),
	table.Refuse[ClusterState, ClusterEvent](ClusterFailed, ClusterOnCacheHit, "not-applicable"),
	table.Refuse[ClusterState, ClusterEvent](ClusterFailed, ClusterOnProviderOk, "not-applicable"),
	table.Refuse[ClusterState, ClusterEvent](ClusterFailed, ClusterOnProviderRetryable, "not-applicable"),
	table.Refuse[ClusterState, ClusterEvent](ClusterFailed, ClusterOnProviderFatal, "not-applicable"),
	table.Go(ClusterFailed, ClusterOnGeocodingDisabled, ClusterDisabled),
	table.Go(ClusterFailed, ClusterOnSourceChanged, ClusterPending),
	table.Go(ClusterFailed, ClusterOnUserAgentChanged, ClusterPending),
	table.Go(ClusterFailed, ClusterOnClusterEmptied, ClusterAbsent),
	table.Go(ClusterFailed, ClusterOnRestart, ClusterFailed),
	table.Go(ClusterFailed, ClusterOnRepositoryDelete, ClusterAbsent),
)
