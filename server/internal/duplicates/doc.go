// Package duplicates finds and resolves duplicate Assets within a
// repository.
//
// [Service] (built by [New]) rebuilds the pending duplicate graph for a
// repository from exact content hashes and perceptual hashes within
// [PHashDuplicateThreshold] ([Service.DetectForRepository]), one group per
// connected component. [Service.MergeGroup] keeps the chosen Asset, unions
// the metadata selected by [MergeMetadataPolicy] onto it, and moves the other
// members into repository trash through an [AssetDeleter];
// [Service.DismissGroup] marks a group as not duplicate. Owner-scoped reads
// return [ErrDuplicateGroupNotFound] for foreign groups so their existence is
// not leaked. Reads answer the package's own [Group], [Member], [Edge], and
// member [Asset] types, mapped from catalog rows inside the package.
//
// Groups never span owners: [DetectionOwnerKey] is the owner grouping key,
// shared with stack detection.
package duplicates
