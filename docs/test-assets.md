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

## Choosing test media

Look in `assets.json` first: the `demo` profile has photos, raw files, HEIC,
AVIF, JPEG XL, videos and music, and
`task e2e:assets:sync -- --profile demo --asset <id>` fetches one file.
Generate a file only when none of them fits, such as a video of several
gigabytes, and keep it out of this repository. If other tests would use it too,
propose adding it to Lumilio-Assets.

## Seed contract

Seeders drive the real setup, repository and upload HTTP APIs; they never
touch the catalog directly. They never wait for ML: semantic search fills in
afterwards, and only when a Lumi node (or `tools/fakelumen`) is online.
Business endpoints answer
`409 app_not_initialized` until an administrator and exactly one Primary
Repository exist.

`client/scripts/desktop-library.mjs` fills the desktop sandbox's library
(`task desktop:sandbox`), or that of any server with the sandbox's
administrator, with the files up to 10 MB of the `demo` profile. It waits for
each returned ingestion receipt, polled in batches of the API limit of 100
IDs, then until the server has processed every file, and fails when one could
not be imported or processed. It fills an empty library; run again, it imports
every file a second time.

## Music corpus

Release `assets-v1.3.0` carries 35 free Bandcamp tracks across nine albums.
`Lumilio-Assets/MUSIC-SOURCES.md` and each catalog entry keep the artist,
source and CC BY attribution.

The Music smoke test imports an AAC remaster and an original FLAC edition,
checks extracted tags and explicit release grouping through the public API,
and verifies that playback continues across navigation and advances in album
order. The wider `e2e` profile adds ALAC, MP3, Ogg Vorbis, AIFF and a long
track.

Bandcamp originals have no stable release ID. Once the files are processed,
`desktop-library.mjs` groups them by catalog `source.albumUrl` into Music
albums through the public API.
