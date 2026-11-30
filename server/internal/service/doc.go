// Package service holds the business logic behind the HTTP API.
//
// Each domain exposes a narrow interface with a constructor: assets, albums,
// stacks, duplicates, and share links ([AssetService], [AlbumService],
// [StackService], [DuplicateService], [ShareLinkService]); and indexing and
// search adapters ([AssetIndexingService], [EmbeddingService],
// [ClassifierService]). Authentication, Music, species, people, places, the
// instance settings, setup, and backups, and the Lumen ML client are their
// own capabilities ([server/internal/auth.Service],
// [server/internal/music.Service], [server/internal/species.Service],
// [server/internal/people.Service], [server/internal/places.Service],
// [server/internal/system.SettingsService], [server/internal/lumen.Service]).
//
// Services read through catalog readers and write through named catalog
// transactions. They never touch repository paths directly and never run
// filesystem, media, or network work inside a write transaction.
//
// Metadata re-extraction preserves descriptions marked description_edited,
// including an empty user edit; otherwise captions follow the file. See
// preserveSpecificMetadataDescription.
package service
