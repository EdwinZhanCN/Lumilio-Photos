# Server data for the light table

Status: active but **blocked since 2026-12-13**; no session works on it.
Every item needs new Server API, and the Server is being rewritten in
`EdwinZhanCN/lumilio-server-next` against a frozen HTTP contract, with
`server/` frozen as its reference
([decision](../../../.agents/decisions/2026-12-13-rc1-deferred-for-the-rewrites.md)).
It resumes when the new Server has replaced `server/`. At that point, the
adapters it names live in `frontend/` (the
[frontend rewrite](frontend-nsh-rewrite.md) keeps them as typed
"unavailable" adapters), so the paths below are re-read before Phase 1
resumes.

History before the block: created 2026-11-30 when the UI system plan closed.
Phase 1 had started: per-month asset counts landed 2026-12-02 (the toolbar
time jump); no phase is complete. The web app was rebuilt to [DESIGN.md](../../DESIGN.md) with
every designed flow in place; where a design target needs a fact the API does
not expose, the page reads it through a typed adapter that reports the fact
as unavailable and renders the designed "unavailable" state. This plan is the
Server work that turns those adapters on. The decisions behind the frontend
are in
[the UI system decision](../../../.agents/decisions/2026-11-30-ui-system.md).

Goal: every adapter listed below returns real data, and its page shows the
state `DESIGN.md` draws. Nothing here changes a page's structure: each item
ends with the adapter reading a field or endpoint instead of returning
unavailable, plus the flow spec that proves the populated state.

## Non-goals

- Changing the design, the grammars, or a page's layout.
- A Python dependency in the Server (the map's clustering is bisecting
  k-means in Go).
- A second vector index beside Vec1.

## Fixed contracts

- **Data stays honest.** A page never invents a number. Until the Server
  provides a fact, its slot is a dash, its control is absent, or its sentence
  is written without it. No item below may be closed by computing a
  plausible value in the browser.
- **OpenAPI first.** Each item extends a DTO or adds an endpoint through
  [lumilio-api-contract-change](../../../.agents/skills/lumilio-api-contract-change/SKILL.md),
  then replaces the adapter body. The adapter's types are the contract the
  page was built and tested against; change them only together with the page.
- **The map of meaning adapter.** `web/src/features/monitor/model/lumenMap.ts`
  defines `LumenMapState`, `LumenMapData`, `LumenMapAsset`,
  `LumenWaitingAsset`, `LumenRegion`, `LumenAssetDetail`, `LumenArrivalFeed`,
  `LumenRegionActions`, `LumenCoverage`, and `LumenNodeFact`. Coordinates are
  in the unit square. `LumenMapData` keeps one identity across polls, so the
  engine does not rebuild. `useLumenMap` returns `{ status: "unavailable" }`
  today; the engine, the level-of-detail model for 100,000 assets, arrivals,
  labels, and the docked panel are exercised by a deterministic fixture
  (tests and the DEV-only `/lumen?preview=fixture`).

## What each page needs

### Lumen Intelligence: the map of meaning

- Map positions: a stable 2D position per asset in the unit square (x, y in [0,1]) derived from its Image Semantic Analysis embedding (PCA/UMAP-style reduction), stable between visits, a new asset placed from its nearest neighbours so the map does not reshuffle; asset ids with `regionId` of the deepest region.
  Adapter: web/src/features/monitor/model/lumenMap.ts (`LumenMapAsset`), web/src/features/monitor/api/useLumenMap.ts (returns `{ status: "unavailable" }`).
- Regions: hierarchical clusters {id, parentId, level 0..2, name|null, hidden, centroid, extent bbox, count} by bisecting k-means in the Server (5 to 9 top-level), names by distinctiveness (tags/albums/people/places, then BioCLIP species, then the shipped vocabulary), no name below the score and margin threshold, no names below about 150 embedded assets, names stable across recomputation (match by overlap, change only on a margin).
  Adapter: model/lumenMap.ts (`LumenRegion`), api/useLumenMap.ts.
- Region corrections: rename a region (null restores the Server name) and hide/show its name; the override follows the cluster through recomputation.
  Adapter: model/lumenMap.ts (`LumenRegionActions`), flows/lumen/LumenPanel.tsx (Subject section, disabled while unavailable).
- Per-asset average colour (`#rrggbb`), computed at ingest and delivered with the asset list before its thumbnail exists, so assets not yet read can be drawn as waiting points in their own colour; the map lists an asset before its enrichment finishes.
  Adapter: model/lumenMap.ts (`LumenWaitingAsset`, `LumenMapAsset.color`).
- Thumbnail atlases: a small thumbnail per asset served as atlas images with the tile rectangle per asset ({url, rect}) so the map loads one image per many assets; the WebGL atlas renderer (level of detail for 100,000 assets) waits for these, the Canvas 2D renderer in flows/lumen/render/canvas2d.ts stands in behind the `MapRenderer` interface in flows/lumen/render/scene.ts.
  Adapter: model/lumenMap.ts (`LumenThumbnail`).
- Nearest neighbours per asset: up to five ids, nearest first, from the existing Vec1 table with the owner filter (no new index).
  Adapter: model/lumenMap.ts (`LumenMapData.neighbours`).
- The list of assets not yet read (ids and average colours, in reading order), and the count; scoped to the viewer.
  Adapter: model/lumenMap.ts (`LumenMapData.waiting`).
- Feed of finished inferences scoped to the viewer: each event delivers the newly understood asset with its place, colour, thumbnail and region (SSE or a cursor poll; the runtime is polled every five seconds today).
  Adapter: model/lumenMap.ts (`LumenArrivalFeed`).
- What Lumen found per asset for the panel: display name, face count, recognised text excerpt, species list.
  Adapter: model/lumenMap.ts (`LumenAssetDetail`, `LumenMapData.detail`).
- Per-node processing rate (assets finished per minute) on `dto.LumenNodeRuntimeDTO`; today the panel shows a dash.
  Adapter: api/useLumenFacts.ts (`ratePerMinute: null`), model/lumenMap.ts (`LumenNodeFact`).

### Regions and their names (frozen 2026-11-30)

The numbers are starting values to
tune on real collections, since no real embeddings were available when this
was written.

- **Regions come from the collection, not from a fixed taxonomy.** Assets are
  clustered in the embedding space (reduced by PCA), hierarchically, two or
  three levels deep, by bisecting k-means in the Server so that no Python
  dependency is added. A fixed list of categories was rejected: it gives every
  collection the same map and a large "other".
- **A name is chosen by distinctiveness, not by similarity alone.** For a
  cluster and a candidate term, the score is the mean similarity of the
  cluster's assets to the term minus the mean similarity of the comparison
  set (the rest of the collection for a top-level cluster, the sibling
  clusters for a child). Raw similarity favours generic terms; the difference
  cancels that bias and the model's own offset.
- **Candidates, in priority order:** the person's own words where a term
  covers most of the cluster and is rare outside it (tags, album names,
  recognised people, place names), then BioCLIP species, then the shipped
  vocabulary below. A configured LLM may rephrase a chosen name; nothing
  depends on it.
- **The shipped vocabulary is small, curated, and lives in Photos.** About
  1,000 concepts in two tiers: roughly 150 broad ones that may name a
  top-level region, and the rest as their children. Zero-shot accuracy falls
  as the candidate set grows and abstract words do the most damage, so the
  list is pruned, not accumulated. Synonyms are prompts of one concept, never
  competing concepts. Sources, as candidates to curate from: the Recognize
  Anything tag list (4,585 tags with an aligned Chinese file) with its verbs,
  adjectives, and abstractions removed; Places365 for scenes, merged to
  coarser ones; the event types of the photo-album event datasets; and the
  document-like classes the product already has. Excluded: species (BioCLIP
  names them), brands, and any attribute of a person (age, gender, ethnicity,
  body, emotion); people appear only as occasions and compositions (portrait,
  group, selfie). Licences of each source list are confirmed before a term
  ships, with attribution.
- **Storage and scoring reuse the classifier mechanism.** A concept is a row
  like a classifier definition: slug, parent, English and Chinese display
  names, three to seven prompts, an optional threshold. Prototypes are built
  through the node's text embedding task, cached per model and dimension, and
  scored in the Server against stored image vectors, so no asset is
  re-inferred and names keep working with the node offline. Prompts are
  lower-cased English in the form the model documents ("this is a photo of
  …"); Chinese is display only. Lumi stays a generic node: a vocabulary
  belongs in a model package only when it is the model's own label universe
  and too large to embed by request, as BioCLIP's is.
- **No new index.** A thousand prototypes are scored by plain matrix product.
  Neighbours for hovering and for placing a new asset use the existing Vec1
  table with its owner filter. HNSW was rejected: it would be a second derived
  index beside Vec1, and its deletes, filtered recall, and persistence outside
  SQLite transactions are the documented weak points at this scale.
- **The vocabulary is tuned by measurement.** Each concept's wins, margins,
  and collisions are logged per recomputation on a set of real collections
  held for this; a concept that never wins, or wins only narrowly against a
  sibling, is merged or removed. Thresholds are calibrated on the stored
  (truncated) vectors, since the model's sigmoid scores are not calibrated
  for a fixed cut-off. The centroid-difference score is checked against a
  per-term z-score across clusters before either is fixed.
- **To verify first:** whether text reaches the SigLIP 2 text tower
  lower-cased. Neither the Server nor Lumi lower-cases it in code; the
  bundled tokenizer may. The model was trained on lower-cased text.
- **No name is better than a wrong one.** A cluster is named only when its
  best term clears a score threshold and a margin over the runner-up.
  Unnamed regions stay unnamed; there is no "Other". Two regions with the
  same name are merged when adjacent and otherwise told apart by a second
  term.
- **How many.** At most nine names on screen at once, five to nine at the
  overview. A name is drawn only when its region spans at least 140 px and
  holds at least 20 visible assets; larger and more stable regions win
  collisions. The top-level count is chosen by the data within five to nine.
  Below about 150 embedded assets the map shows no names.
- **Names hold still.** Clustering is recomputed on a schedule or after the
  collection grows by a tenth, never per asset. New clusters are matched to
  old ones by overlap and keep the old name and position; a name changes only
  when the new term wins by a margin. Assets arriving in between join the
  nearest existing cluster.
- **The person can correct it.** A region can be renamed or its name hidden;
  the override follows the cluster through recomputation. A region's centroid
  is a prototype vector, so a region can be saved as a classifier-backed view
  in Utilities.

### Processing

- One summarised processing state (idle/busy/attention) readable by non-admin users for the sidebar status line; /api/v1/admin/processing is admin-only so useProcessingSummary returns "unknown" for them.
  Adapter: web/src/features/monitor/api/useProcessingStatus.ts.
- Per-item failure reason beyond three reason codes (unsupported_media, processing_retry_exhausted, processing_failed); Details shows attempts and time but no underlying error text.
  Adapter: web/src/features/monitor/flows/processing/FailureDetails.tsx.

### Storage

- Lifecycle audit events (/api/v1/storage/audit) carry only a machine actor string ("web:user:1") and a target id: no actor display name and no object name, and `details` is untyped. Activity is written without the actor, and names the object only when it is still in the storage view (removed objects read "a Repository"). Needs actor_name and target_name on dto.LifecycleAuditEventDTO.
  Adapter: web/src/features/repositories/flows/storage-panel/ActivityLog.tsx, activityCopy.ts.
- Last scan time per Repository is not in dto.StorageRepositoryViewDTO (its verification summary has no timestamp); the page reads GET /storage/repositories/{id}/verifications/latest once per row (N requests, 404 means never scanned). Needs last_scan_at on the storage view.
  Adapter: web/src/features/repositories/api/useRepositoryLatestScan.ts.
- Storage Location folder, capacity and reachability are only served by the admin diagnostics endpoint (GET /storage/diagnostics), not by dto.StorageLocationViewDTO; the page joins them by target_id and draws a dash while diagnostics are unavailable. Needs path, total_bytes, available_bytes and reachability on the location view.
  Adapter: web/src/features/repositories/flows/storage-panel/storageStatus.ts.

### Assets

- A compact colour placeholder per asset (blurhash, thumbhash or dominant colour) delivered with the asset list before its thumbnail exists; today a new tile is a neutral bg-sunken field that fades to the picture once.
  Adapter: web/src/features/assets/model/assetPlaceholder.ts.
- The Trash retention period as a number of days outside a delete preview (assets/delete-impact returns retention_days only for a selection); the Trash page therefore states retention without a number.
  Adapter: web/src/features/assets/flows/lifecycle/LifecycleAssetsFlow.tsx.
- Asset detail must expose the Repository name and the path of the primary file inside it, so the info panel can fill its Repository and Path rows.
  Adapter: web/src/features/assets/flows/viewer/info/assetRepository.ts (readAssetPlacement returns nulls).

### Events

- Four frames per Event chosen for spread and quality: the list and detail DTOs carry one cover_asset_id, so the contact sheet shows one frame.
  Adapter: web/src/features/events/model/frames.ts (eventFrames).
- A human place name per Event (only a timezone exists today), so the place line under the date range is omitted.
  Adapter: web/src/features/events/flows/index/EventsIndexFlow.tsx.
- Located assets in capture order for the route strip: today it reads /assets/list with event_id plus a whole-world location box, limited to 200 assets, ordered client-side; needs a compact route endpoint (all located points, ordered).
  Adapter: web/src/features/events/api/useEventRoute.ts.
- Total Event count in the list page (cursor only), so the header count shows only once every page is loaded.
  Adapter: web/src/features/events/flows/index/EventsIndexFlow.tsx.

### Places

- Human place names: map points (/assets/map-points) carry coordinates only, so a selected cluster is named only when exactly one geocoded location cluster lies inside it; the API needs a place name per map point or per cluster.
  Adapter: web/src/features/collections/flows/places/placeName.ts.

### Duplicates

- Repository-relative path of each candidate (DuplicateAssetDTO has no path), so the review can show where each copy lives.
  Adapter: web/src/features/collections/flows/duplicates/candidateFacts.ts (Repository name is shown, path is not).
- Undo for a merge (restore the set's Trash entries and reopen the group), so Keep can be a toast with Undo instead of a confirmation.
  Adapter: web/src/features/collections/flows/duplicates/DuplicateSet.tsx.

### Utilities and Insights

- Edited view: the Server keeps no record of Studio edits (they live only in the browser's localStorage under lumilio.studio.recent_edits.v1), so the Edited row has no count and no page; it needs an endpoint listing edited assets and a route /collections/utilities/edited.
  Adapter: web/src/features/collections/flows/utilities/UtilitiesFlow.tsx (Edited row, count null).
- Insights has no count for the Utilities row, and assets per year has no endpoint: the page sums /stats/daily-activity once per year from /stats/available-years (one request per year).
  Adapter: web/src/features/collections/api/useShootingStats.ts (useYearStats).

### Music

- Playlist rows need total duration (seconds) and last-changed time; dto.MusicPlaylistDTO has only entry_count.
  Adapter: web/src/features/music/api/playlistFacts.ts.

### Shared links

- Address of an existing share link (list DTO has no token/url; HMAC-only storage) for Copy and the Link column.
  Adapter: web/src/features/share/api/shareLinkAddress.ts.
- Owner display name and password protection on the public share metadata/create DTOs.
  Adapter: web/src/features/share/flows/public/PublicShareHeader.tsx, ShareLinkCreateModal.tsx.
- Distinct expired/revoked/password states on the public API (all are 404 today).
  Adapter: web/src/features/share/flows/public/PublicShareFlow.tsx.

### Settings

- The running server version (build/release) in dto.RuntimeInfoDTO so About can state "Version"; today the web build only has the optional VITE_APP_VERSION.
  Adapter: web/src/features/settings/api/appVersion.ts.

## Execution phases

Phases are ordered by how much of the design each one turns on, not by
dependency; any of them can land alone.

### Phase 1 — Facts already in the catalog

Fields the Server can read without new computation: Repository and path on
the asset detail, `last_scan_at` and capacity on the storage view, actor and
object names on lifecycle audit events, the retention period, the running
version, playlist duration and change time, Event totals, the candidate path
for duplicates, per-month asset counts for the toolbar time jump (landed as
`POST /api/v1/assets/timeline`), and a processing
summary readable by every signed-in person.

### Phase 2 — Derived at ingest

A compact colour placeholder and an average colour per asset, delivered with
the asset list before a thumbnail exists (Arriving, the waiting points of the
map). The wall lists an asset once its metadata is read, before its
thumbnail exists (landed:
[decision](../../../.agents/decisions/2026-12-01-assets-arrive-once-read.md)),
so the colour must be computed no later than analyze to reach the wall in
time.

### Phase 3 — Events and Places

Four frames per Event chosen for spread and quality, a human place name per
Event and per map point or cluster, and a compact route endpoint.

### Phase 4 — Search and sharing

A marked cut between best matches and the rest (already consumed by the
wall when present), a retrievable address for an existing share link, owner
name and password protection on public shares, and distinct expired and
revoked states.

### Phase 5 — The map of meaning

Positions, regions and their names, neighbours, the not-yet-read list, the
arrival feed, region corrections, per-node rate, and thumbnail atlases; then
the WebGL atlas renderer behind `MapRenderer`
(`web/src/features/monitor/flows/lumen/render/scene.ts`), which the Canvas 2D
renderer stands in for today.

## Validation boundaries

- Each adapter named above reads real data, and no page shows a dash or an
  "unavailable" sentence for a fact the Server now has.
- Each item lands with a flow spec for the populated state against MSW and,
  where the page is on a browser smoke path, a Playwright assertion on the
  real API.
- The map of meaning holds 100,000 assets at an interactive frame rate, names
  at most nine regions, keeps names still across recomputation, and redraws
  only while something changes.
- `task verify:generated` and `task web:test` pass on every PR.
