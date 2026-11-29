// Package testfixture builds deterministic Storage Location and Repository
// trees for tests. It follows the shared internal/foundation/testutil convention: only
// tests import it; production code must not depend on these builders.
//
// [NewLocation] and [Location.Repository] use the portable marker writers.
// [NewLeftoverPrimary] adds readable Trash and Studio sidecars, an asset
// sidecar, abandoned staging, and unknown private data. [CopyRepository]
// preserves the source UUID and bytes. Every builder owns its tree through
// testing.TB.TempDir; names, identities, contents, and modification times do
// not depend on the temporary path, wall clock, or host mount classification.
//
// [Observer] records read operations and injects platform, mount, access and
// placeholder facts through the write-incapable storage observer interface.
// It is configured before use; no native hardware or chmod inference is needed.
//
// [Gate] and [RequireMutationGranted] are the repository-access harness: a
// test parks a path at a [Gate] where it waits for something else (the
// catalog writer, the network, inference), queues a lifecycle mutation, and
// requires it granted, proving the path holds no Repository handle there.
package testfixture
