// Package service holds the business logic behind the HTTP API.
//
// Each domain exposes a narrow interface with a constructor: assets, albums,
// stacks, duplicates, and share links ([AssetService], [AlbumService],
// [StackService], [DuplicateService], [ShareLinkService]); people and places
// ([FaceService], [LocationService]); and indexing and search adapters
// ([AssetIndexingService], [EmbeddingService], [ClassifierService]).
// Authentication, Music, species, the instance settings, setup, and backups,
// and the Lumen ML client are their own capabilities
// ([server/internal/auth.Service], [server/internal/music.Service],
// [server/internal/species.Service], [server/internal/system.SettingsService],
// [server/internal/lumen.Service]).
//
// Services read through catalog readers and write through named catalog
// transactions. They never touch repository paths directly and never run
// filesystem, media, or network work inside a write transaction.
//
// Metadata re-extraction preserves descriptions marked description_edited,
// including an empty user edit; otherwise captions follow the file. See
// preserveSpecificMetadataDescription. On any face re-detection, including a
// model upgrade, captureManualFaceAssignments runs before old faces are
// removed. reapplyManualFaceAssignments matches positive overlaps in descending
// IoU order, with each face and assignment used at most once: IoU >= 0.5 stays
// manual; smaller positive overlap becomes an unconfirmed automatic member.
// Empty people are dissolved only after assignments are reapplied.
package service
