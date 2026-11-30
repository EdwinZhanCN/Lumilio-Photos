// Package places is the location capability: owner- and repository-scoped
// geohash clusters of photos with GPS, and their reverse-geocoded labels.
//
// [Service] (built by [New]) lists location clusters
// ([ListLocationClustersParams], [LocationCluster]) and maintains them as a
// catalog projection in two prepared steps that the commit coordinator
// applies. [Service.PrepareLocationRebuild] computes a bounded
// [PreparedLocationRebuild] from a reader snapshot without taking the
// writer, and [Service.ApplyPreparedLocationRebuildTx] applies it; a
// complete rebuild requests geocoding in the same transaction.
// [Service.PrepareLocationResolution] does the cache and provider work
// before any transaction as a [PreparedLocationResolution], and
// [Service.ApplyPreparedLocationResolutionTx] stores it. A prepared value
// computed against an obsolete source or geocoding revision fails with
// [ErrLocationProjectionStale], which the queue treats as a successful stale
// no-op. [Service.RequestLocationRebuild] records a rebuild receipt and
// requests the projection for every matching scope.
//
// Reverse geocoding ([ReverseGeocoder], [ReverseGeocodeResult]) is disabled
// unless the stored geocoding settings name a provider; places reads them
// through [server/internal/system.NormalizeStoredGeocoding]. The Nominatim
// geocoder is paced, bounds the response body, and honours Retry-After.
package places
