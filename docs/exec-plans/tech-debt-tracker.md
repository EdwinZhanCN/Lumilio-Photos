# Tech Debt Tracker

Keep this list short. Each item must describe current behavior, name a concrete
owner path, and explain the user or release impact. Completed history belongs in
the relevant exec plan, not in this file.

Last aligned with the codebase: 2026-12-03.

## Product paths

- **The browser E2E specs have not run against the rebuilt interface.** Owner:
  `web/e2e/specs` and `web/e2e/pages`. The light-table rebuild changed the
  controls the specs drive (the browse scope is a combobox, bulk actions are
  menu items under "Actions", moving to Trash has no confirmation, first-run
  setup submits storage before the authenticator step, upload starts from a
  dialog). The specs and page objects were updated by reading the new markup
  in an environment without the Compose stack, so their first run is still
  owed; a failure there is a locator or flow mismatch to fix in the spec or
  the page, not evidence of a product regression by itself.
- **Stop cannot abort a chunked upload mid-file.** Owner:
  `web/src/lib/upload/uploadTransport.ts` `uploadFileInChunks`, which takes no
  abort signal. The tray shows "Stopping" until the large file in flight
  ends; batch requests abort at once.

- **Linux bind-mount capacity grouping is unexecuted without mount privileges.**
  Owner: `server/internal/storage/hostfs/path_info_linux_test.go`
  `TestInspectPathProvesSharedCapacityGroupAcrossBindMount`. The test
  creates a real `MS_BIND` mount and asserts one statfs-derived capacity group;
  it skips without `CAP_SYS_ADMIN`. Darwin/Windows CI never compile it, and
  Docker Desktop virtiofs/osxfs bind topologies are not this fixture.

- **Music embedded covers are not materialized as thumbnails.** Owner:
  `server/internal/ingest/processors/audio_helpers.go` and
  `web/src/features/music/components/MusicArtwork.tsx`. Bandcamp audio retains
  embedded artwork, but the audio pipeline does not generate image thumbnails;
  assigning an audio asset as album cover produces a 404. Demo albums use the
  placeholder until cover extraction and thumbnail generation are implemented.
- **Event rebuild still lacks a seven-media late-EXIF fixture and a legacy-data
  recovery run.** Owner: `server/internal/event`. Targeted API and domain tests
  cover the observed production failures, but there is no fixture of seven
  logical media whose capture times arrive after first publish, and no one-shot
  recovery against stuck claims, redirect chains, manual covers, and membership
  collisions. A late EXIF update can still miss an end-to-end proof that one
  Event publishes seven projected members; catalogs with leftover dirty-range
  claims can remain operator work rather than a gated recovery.
- **Video semantic E2E does not prove reprocess completion or persisted
  per-video frame counts.** Owner: `web/e2e/specs/video-semantic-regression.spec.ts`
  and the indexing `queued_jobs` field. Rebuilds (backfill and semantic reset)
  now wait on their own receipt via `GET /api/v1/assets/indexing/rebuild/{receipt_id}`
  before reading coverage, because coverage read earlier still counts the
  previous run's vectors (the reset deletes them only when the scheduler
  applies its first page). Per-asset reprocess receipts have no read endpoint,
  so that step still asserts acceptance only. `queued_jobs` remains a global
  backlog even when queried with a repository filter, so a slice cannot treat
  queue-idle or that counter as proof that this repository's video finished.

## Found during release hardening (2026-09-24)

- **Share UI controls have no accessible names.** Owner:
  `web/src/features/assets/flows/export/AssetExportDialog.tsx` (icon-only
  Share, Studio, Add to album buttons; tooltip text is not a name) and
  `web/src/features/share/flows/public/PublicShareGrid.tsx` (tiles are buttons whose
  only content is an `alt=""` image). Screen-reader users cannot identify
  these controls; E2E has to go through the gallery bulk action instead.
- **`LoginPage.signIn` waits only the default 5s for the post-login URL.**
  Owner: `web/e2e/pages/login.page.ts`. Every spec that signs in inherits it;
  it timed out under heavy CPU throttling (never yet in CI). Give it an
  explicit, commented budget like `PLAYBACK_START_TIMEOUT` if it appears in CI.
- **One unexplained pause during music-agent audition.** Owner:
  `web/e2e/specs/music-agent.spec.ts:163` and
  `web/src/features/music/state/MusicPlayerProvider.tsx`. Seen once on an idle
  local stack (a real `pause` at 0.067s between filling and clicking Refine);
  not reproduced in ~125 runs, no code path found. Capture a trace if it
  recurs.
- **`useMergePeople` casts its response.** Owner:
  `web/src/features/people/api/usePeople.ts` (`as
  Promise<PersonCorrectionResponse>`). A cast around an API response usually
  means a stale DTO or `@Success` annotation; check the merge handler's
  OpenAPI annotation and regenerate instead.
- **Repository removal purges in one writer transaction.** Owner:
  `server/internal/storage/repo_manager.go` (`RemoveRepository`) and
  `lifecycle.PurgeRepositoryEntriesTx`. Removing a repository deletes all of
  its entries and collected Assets in the transaction that deletes the
  repository row, so a 100k-file repository holds the writer far past the
  25 ms budget. It was the same before the scan index (a cascade); purging in
  pages of 256 under a maintenance state would bound it.

## Found during the storage refactor (2026-10-26)

- **`DeleteStorageLocation` keeps its pre-refactor checks.** Owner:
  `server/internal/storage/repo_manager.go` (`DeleteStorageLocation`). The
  Location action policy's detach verdict agrees with those checks through
  `errors.Is`, but unlike every Repository command and the Location
  reconnect, the command does not re-derive the policy on the row it holds
  under its lease. A Location detached while a child registration or a
  pending mutation appears in between would be caught by the old checks, not
  by the policy; route it through `admitStorageLocationAction` when the
  Location commands are next touched.
- **`LifecycleRequest.RiskConfirmation` is a record, not a gate.** Owner:
  `server/internal/storage/lifecycle_operation.go` and
  `repository_candidates.go` (`admitCandidateTarget`). The flag is set only
  after the token-bound review and is journaled in the reconnect payload as
  `risk_confirmation`; `TestServerTakesNoCreateRisksFromCandidates` forbids the legacy
  `!request.RiskConfirmation` comparison. Rename it to `RisksAcknowledged`
  when the lifecycle journal payload is next versioned, so a reader cannot
  mistake it for consent.
- **The Docker E2E stack exposes one filesystem.** Owner:
  `web/e2e/compose.yml`. The `@storage-recovery` slice proves open,
  reconnect, copy, rename, private recovery, held Trash and the reinstall
  adoption on the Default Storage Location only; a removable or non-default
  Storage Location on its own volume cannot be mounted into the Compose
  stack, so that journey stays the Web flow spec plus the Server
  injected-fact tests (`rc-smoke-checklist.md`, Storage admin row) and the
  native picker pass is the first rc.2 checkpoint.

## Found during the Desktop MyGo migration (2026-11-12)

The two items of the 2026-10-26 Desktop correctness review are closed by the
migration: the Storage page treats a stopped Server as having no Web
requests, and the Settings window has view tests
([decision](../../.agents/decisions/2026-11-12-desktop-mygo-native-host.md)).

- **The Windows package and installer have never run.** Owner:
  `desktop/cmd/devtool` and `.github/workflows/release.yml`. The DLL staging
  keeps the proven `ntldd` closure but now runs before the link, and the
  installer is MyGo's NSIS one instead of Inno Setup. CI compiles and tests
  on Windows; nothing has yet installed and launched the result.
- **Updates are built off.** Owner: `desktop/mygo.config.ts`. A build has an
  update feed only once the update public key is committed (the Updates
  section of `desktop/README.md` says where) and the release workflow holds
  its secret half. Until then Settings reports no
  signed update provider, as before the migration. The released-build
  updater proof is still #240.
- **A refused update signature is recognized by its message.** Owner:
  `desktop/internal/host/updates.go`. MyGo exposes no typed error for an
  artifact signed with another key. If the message changes, the refusal is
  reported as an ordinary failed download, which is retried and still never
  installed; ask upstream for a typed error.
- **The JSON codec falls back under Go 1.27.** Owner: the Server's `gin` and
  `eino` dependencies. `bytedance/sonic` supports Go up to 1.26, so a Desktop
  build, which MyGo holds at Go 1.27, logs a warning at start and uses
  `encoding/json`. Behaviour is the same; the cost is unmeasured. It ends
  when sonic supports 1.27.
- **The tray menu and input-method composition are unproven by automation.**
  Owner: `desktop/internal/host`. The menu's structure and labels were read
  from the accessibility tree and the window's text input was driven through
  it; a real click on the tray icon and composing Chinese with an input
  method were not.

## Found during the server structure work (2026-12-03)

Decisions: [capability layers](../../.agents/decisions/2026-12-03-server-capability-layers.md),
[catalog database boundary](../../.agents/decisions/2026-12-03-catalog-database-boundary.md),
[HTTP contract](../../.agents/decisions/2026-12-03-http-contract-from-go-types.md).

- **Three copies of the Asset type.** Owner:
  `server/internal/agent/core/library_types.go` and
  `server/internal/duplicates/types.go`. `core.Asset` and `duplicates.Asset`
  have exactly the fields of `server/internal/assets/asset.go` `Asset`,
  because neither group may import `assets`; `api/agent` and
  `api/duplicates` convert them with `assets.Asset(x)` to reuse one DTO
  mapper. A field added to `assets.Asset` and not to the copies fails to
  compile there, so nothing drifts silently, but every Asset field change
  is three edits. A leaf Asset type (as `media/assetmeta` holds the Asset
  vocabulary) would make it one.
- **The `capability-rows` rule cannot see rows behind an unexported named
  type.** Owner: `server/tools/atlas/rule_exported.go`.
  `storage.ReadRepository`, `ReadPrimaryRepository`, `ReadRepositories`
  (`server/internal/storage/records.go`), `scan.NewWatcher`, and
  `locations.NewResolver` take unexported one-method reader interfaces
  whose methods answer generated rows. That keeps the one row mapper in
  `storage` and lets callers pass `*repo.Queries` or a fake, but the rule
  does not look inside a named type, so a capability could hand a row
  across its exported API the same way without the count rising.
- **The API reference page loads Swagger UI from a CDN.** Owner:
  `server/internal/api/httpx/api.go` (`Config`, `huma.DocsRendererSwaggerUI`).
  `/api/docs` pulls its script and styles from unpkg, so on an offline or
  air-gapped Server, or behind a strict CSP, the page is blank; the spec at
  `/api/openapi.json` is unaffected. Serving the renderer from the embedded
  Web bundle would remove the network dependency.
- **The storage root is 2.6 times the package-size default.** Owner:
  `server/internal/storage` (ceiling 12,973 production lines against 5,000).
  B12 moved the host filesystem facts out; what remains is the operation
  journal and `DefaultRepositoryManager`, which call back into each other,
  so a further split is a design change to journal recovery, not a move.
- **Transport SQL moved into `event` and `work/processing` raised their
  call-site ceilings.** Owner: `server/internal/event` (73 hand-written SQL
  call sites, 60 at B2) and `server/internal/work/processing` (18, 13 at B2).
  Database boundary rule 2 moved the SQL the HTTP handlers and
  `server/app` ran into the packages owning those tables (B11g, B11h); the
  total fell (231 → 226) but those two ceilings rose with the move. Each
  moved statement that is a constant could become a sqlc query.

## Found during the Lumi migration (2026-11-28)

- **Lumi's CUDA path is unverified on NVIDIA hardware.** Owner:
  `deploy/compose/compose.yml` (`lumi`, `gpus: all`) and Desktop's
  `lumen.Runtimes` on `windows/amd64`. Vulkan (Intel N100), Metal, and CPU
  ran against real Lumi; no NVIDIA host was available, so the container's
  `LUMI_RUNTIME=auto` → CUDA choice and Desktop's CUDA runtime are proven
  only up to the CPU fallback. A driver or toolkit mismatch would surface as
  a node that runs on the CPU or fails to start.
- **The bundled Lumi node holds its models while idle.** Owner: Lumi
  (`lumid`), consumed by `deploy/compose/compose.yml` (`ml` profile) and
  Desktop. SigLIP, faces, and OCR keep about 2.5 GB resident with no tasks
  queued, which is why the bundled container is opt-in. Idle unload in
  lumid would let it default on for small hosts.
