# Tech debt tracker

Keep this list short. Each item describes current behaviour, names the path
that owns it, and says what it costs a user or a release. A fixed item is
deleted; its history is in git.

## Server

- **Known gaps are marked `TODO(port)` in the code**
  (`git grep -n 'TODO(port)' -- server`).
- **The API reference page loads Swagger UI from a CDN.** Owner:
  `server/internal/httpapi/api.go` (`huma.DocsRendererSwaggerUI`). On an
  offline or air-gapped server, or behind a strict CSP, `/api/docs` is blank;
  `/api/openapi.json` is unaffected.

## Client

- **Utilities' Edited lists only this device's Studio edits.** Owner:
  `client/src/features/collections/utilities/EditedPage.tsx`. A Studio record
  lives in the Repository and the catalog does not index it, so an edit made
  on another device is not in the list.
- **Keeping one of a duplicate set has no Undo.** Owner:
  `client/src/features/collections/duplicates`. The others can be restored
  from the Trash, but the merge also gives the keeper their albums, tags and
  rating, and nothing records what it had before.
- **Studio cannot export a raw original.** Owner:
  `client/src/features/studio/exportSource.ts`. Neither a browser nor
  `client/crates/studio-export` decodes one, and the Server's export of it can
  be a smaller embedded preview, which the edit's crop (in the original's
  pixels) does not fit. Cost: such an export fails with the dialog's generic
  message.

## Documentation

- **The user manual does not explain trusted proxies.** Owner: `site/docs`
  (frozen; change it when the freeze ends). The server believes `Forwarded`
  and `X-Forwarded-*` only from `server.proxy.trusted_cidrs`, so a
  `docker-http` install behind its own HTTPS reverse proxy must list that
  proxy (`lumilio-server config init --trusted-proxy <cidr>`) or sign-in is
  refused. The installation pages and the HTTPS / reverse-proxy pages, in
  `en` and `zh-cn`, must say so; until then only `server/README.md` and the
  release notes (`docs/releases/unreleased*.md`) do.

## Browser E2E

- **Video semantic E2E does not prove reprocess completion or persisted
  per-video frame counts.** Owner: `e2e/specs/video-semantic-regression.spec.ts`.
  Per-asset reprocess receipts have no read endpoint, so that step asserts
  acceptance only; `queued_jobs` stays a global backlog even when filtered by
  repository, so a slice cannot read queue-idle as proof that its own video
  finished.
- **Two music specs flaked once and never reproduced.** Owner:
  `e2e/specs/music.spec.ts` and `e2e/specs/music-agent.spec.ts`. Playback
  stuck at the position before navigation, and the second "Music selection"
  region did not render after Refine; 41 runs did not reproduce either. Only
  a browser playing through a real audio device has shown it. If either
  recurs, capture a trace before touching a timeout.
- **The Compose E2E stack exposes one filesystem.** Owner: `e2e/compose.yml`.
  A non-default Storage Location on its own volume cannot be mounted into the
  stack, so that journey is covered by server tests only.

## Lumi

- **Lumi's CUDA path is unverified on NVIDIA hardware.** Owner:
  `deploy/compose/compose.yml` (`lumi`, `gpus: all`). Vulkan (Intel N100),
  Metal and CPU ran against real Lumi; CUDA is proven only up to the CPU
  fallback.
- **The bundled Lumi node holds its models while idle.** Owner: Lumi
  (`lumid`), run by the `ml` profile of `deploy/compose/compose.yml`. SigLIP,
  faces and OCR keep about 2.5 GB resident with no tasks queued, which is why
  the bundled node is opt-in.
- **A node's rate is unknown when several nodes offer one model.** Owner:
  `server/internal/lumen/meter.go`. The Lumi SDK does not say which node
  served a request, so a request counts only for the one node that could have
  served it; with two nodes of the same model Lumi Intelligence shows a dash
  for both. It needs the node in the SDK's response.
- **On the web the map of meaning keeps every sheet it drew.** Owner: nsh's
  web canvas (`canvasImage` in `nsh.js`), drawn by
  `client/src/features/monitor/lumen/map/MeaningMap.tsx`. It holds each image a
  canvas drew until the page is closed, so panning all over a map of 100,000
  assets leaves about 1,500 sheets of some 60 KB, and their decoded pixels for
  as long as the browser keeps them. It needs images let go once a drawing no
  longer names them, as the native canvases do.
- **The map of meaning is not tuned on a real collection.** Owners:
  `server/internal/meaning/regions.go` (`topGain`, `childGain`) and
  `names.go` (`mostInside`, `rareOutside`, `minScore`, `minMargin`,
  `changeScore`, `changeShare`). They were set on synthetic vectors. Each
  naming logs at debug level what every region's name won by: score, lead on
  the best concept of another family, and z-score over its siblings. Tuning
  needs real vectors from a Lumi node: drop or join concepts of
  `words/vocabulary.txt` that never win or win narrowly, then set the
  thresholds.
