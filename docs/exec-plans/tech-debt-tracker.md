# Tech debt tracker

Keep this list short. Each item describes current behaviour, names the path
that owns it, and says what it costs a user or a release. A fixed item is
deleted; its history is in git.

## Server

- **Known bugs are marked `BUG(port)` in the code.** Each marks behaviour
  that is wrong and kept until it is fixed; `TODO(port)` comments mark known
  gaps (`git grep -n 'BUG(port)\|TODO(port)' -- server`). The markers are
  triaged below, one line per bug with its markers (paths under
  `server/internal/` unless they start with `server/`; line numbers as
  written). Risk: high is security or the loss of originals, catalog or
  sidecars (none is left); medium is a wrong result or API answer; low is
  cosmetic, unreachable or internal.
  - B7, a client error the server does not answer with its 4xx:
    - low: a face result for an Asset with no active occurrence is a plain
      delivery error, retried until terminal (`people/people.go:77`).
    - low: a rebuild that names no known task is a plain error the handler
      never lets through (`search/search.go:75`).
  - medium: an Asset's detail never carries its albums, even with
    `include_albums=true` (`asset/compose/detail.go:111`).
  - medium: duplicate detection's 16-bit chunk filter misses photos at
    Hamming distance 4 to 6 whose differing bits fall in all four chunks:
    fewer groups, never a wrong one (`duplicate/detect.go:96`).
  - low (B14): cancelling a finished scan sets its cancel flag
    (`scan/ops/service.go:272`,
    `server/specs/repository-scan/RepositoryScan.tla:223`).
  - low (B9): a storage target with no risk is admitted before the
    confirmation token is read, so a missing, forged or other target's token
    passes (`storage/policy/consent.go:119`, `:131`).
  - low: `owner.Everyone` says each use is marked `BUG(port)`; none is, and
    every use is an administrator's or the system's scope
    (`kernel/owner/owner.go:40`).
- **The API reference page loads Swagger UI from a CDN.** Owner:
  `server/internal/httpapi/api.go` (`huma.DocsRendererSwaggerUI`). On an
  offline or air-gapped server, or behind a strict CSP, `/api/docs` is blank;
  `/api/openapi.json` is unaffected.

## Client

- **A desktop app cannot upload.** Owner: `client/src/platform/upload.ts` and
  `client/src/platform/files.ts`. A picked file hashes (`ext/lumilio-hash`),
  but the multipart request that sends it (`uploadForm`) exists only in the web
  host, so every upload fails after the hash. Files dropped on the window are
  not taken, and nsh's `Picker` reads each picked file into memory, 512 MiB at
  most. The fix keeps paths, not bytes: `nsh_core`'s `pick_paths` gives them
  to an `ext/` crate, which hashes (`content_hash::hash_file`) and sends the
  file as a stream. Cost: photos reach the Server only through a browser.
- **A desktop Studio export cannot open AVIF or HEIC originals.** Owner:
  `client/crates/studio-export/src/photo.rs`, which decodes JPEG, PNG, WebP,
  GIF and BMP; a browser also decodes AVIF, and Safari HEIC. Cost: such an
  export fails with the dialog's generic message.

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
