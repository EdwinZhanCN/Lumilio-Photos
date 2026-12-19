# Test and demo assets

Test and demo media is not stored in this repository. It lives in the git-LFS
repository [Lumilio-Assets](https://github.com/EdwinZhanCN/Lumilio-Assets);
this repository pins a revision and materializes assets on demand with
integrity checks. Never commit media files here.

## Pin and profiles

`assets.lock.json` (schemaVersion 1) pins `repository`, `revision` (the full
commit SHA), `release`, the default `profile`, and `manifestSha256` (the hash
of the source `assets.json` catalog). Only `release` is chosen by hand;
`task assets:reconcile [RELEASE=assets-vX.Y.Z]` writes `release`, `revision`
and `manifestSha256` together and refuses a downgrade. `task assets:check`
validates the lock offline in CI; `task assets:verify` proves it against the
producer repository. The tool is `tools/assetslock`.

The source repository holds `assets.json` (each entry an `id`, a `media/...`
path, a `sha256` and a size), `profiles/<name>.json` (a list of asset IDs), and
immutable `assets-vX.Y.Z` tags. Profiles: `smoke` (minimal, for E2E), `demo`
(the full media pool) and `e2e` (the deterministic test set).

A sync materializes a profile into `.cache/lumilio-assets/<revision>/<profile>/`.
The cache is validated (revision, profile, manifest and synced IDs) and
reused. Repeated `--asset <id>` flags fetch only those members of a profile,
with the same checks, into `<profile>+selection/`; specs read them through
`selectedProfileAsset`.

## Seed contract

Seeders drive the real setup, repository and upload HTTP APIs; they never
touch the catalog directly. They wait for ingestion only, not for ML:
semantic search fills in afterwards, and only when a Lumi node (or
`tools/fakelumen`) is online. Business endpoints answer
`409 app_not_initialized` until an administrator and exactly one Primary
Repository exist.

Demo seeding uploads every selected original through the public API and waits
for each returned ingestion receipt to complete. A retry relies on the
server's duplicate resolution; unrelated assets or a matching total count never
mark a seed complete. Receipts are polled in batches of the API limit of 100
IDs, and failed or timed-out imports are reported.

## Music corpus

Release `assets-v1.3.0` carries 35 free Bandcamp tracks across nine albums.
`Lumilio-Assets/MUSIC-SOURCES.md` and each catalog entry keep the artist,
source and CC BY attribution.

The Music smoke test imports an AAC remaster and an original FLAC edition,
checks extracted tags and explicit release grouping through the public API,
and verifies that playback continues across navigation and advances in album
order. The wider `e2e` profile adds ALAC, MP3, Ogg Vorbis, AIFF and a long
track.

Bandcamp originals have no stable release ID. Once metadata is ready, the demo
seeder groups its curated fixtures by catalog `source.albumUrl`, creates Music
albums through the public API and assigns ungrouped tracks with optimistic
revisions; existing assignments survive a retry.
