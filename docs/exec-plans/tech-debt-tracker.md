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
  - B7, a client error answered 500 (the registry rows'
    `kernel/problem/rows.go:55`, `:73`, `:347`):
    - medium: a deactivated user's refresh is a 500 that keeps the cookie,
      not `auth/session-expired` (`auth/http/http.go:483`,
      `auth/http/http_test.go:237`).
    - medium: deleting a passkey on an account with none
      (`auth/http/passkeys.go:238`).
    - medium: an administrator's `PATCH /users/{id}` with a bad avatar
      (`auth/http/users.go:130`, `auth/http/http_test.go:425`).
    - medium: an empty album type, or a cover that names no Asset
      (`album/ops/service.go:226`).
    - medium: an event merge into or from an absorbed event, or one that
      leaves the survivor empty; nothing is written (`event/event.go:68`,
      `:73`, `event/store/events.go:707`, `:721`,
      `kernel/table/tabletest/machines/event-status.md:63`, `:64`).
    - medium: an unknown cloud credential (`kernel/problem/rows.go:69`).
    - medium: a track `release_precision` that is valid in another case or
      blank ("DAY", " ") passes validation and fails the column's CHECK
      (`kernel/problem/rows.go:107`, `music/music.go:301`,
      `music/store/tracks.go:354`, `:399`).
    - medium: an unsupported LLM provider, or enabling the Agent without
      provider, model and key; and claude, gemini, qwen and openrouter pass
      validation but the settings column cannot store them, so four of the
      eight providers cannot be chosen (INV-65) (`kernel/problem/rows.go:116`,
      `:120`, `:124`, `settings/http/http.go:211`, `settings/settings.go:27`,
      `settings/store/schema.sql:11`, `settings/store/settings.go:135`,
      `settings/store/settings_test.go:163`).
    - medium: an administrator's list, timeline or search filtered by
      `event_id` without an owner (`kernel/problem/rows.go:128`).
    - medium: a person merge whose only source is the target
      (`kernel/problem/rows.go:134`, `people/people.go:73`,
      `people/store/clusters_test.go:229`, `people/tables_test.go:191`).
    - medium: a Storage Location detach-impact with a malformed id; its
      siblings answer 404 (`storage/http/http.go:527`,
      `storage/http/http_test.go:396`).
    - low: a face result for an Asset with no active occurrence is a plain
      delivery error, retried until terminal (`people/people.go:80`).
    - low: a rebuild that names no known task is a plain error the handler
      never lets through (`search/search.go:75`).
  - medium (B8): another user's Asset answers 403 `auth/permission-denied`
    from `asset.Authorize` where an unknown id answers 404, so a caller
    learns that an id exists (ids are random UUIDs; nothing else is
    disclosed); the `asset/forbidden` row is registered but unused
    (`kernel/problem/rows.go:66`).
  - medium: an Asset's detail never carries its albums, even with
    `include_albums=true` (`asset/compose/detail.go:111`).
  - medium: duplicate detection's 16-bit chunk filter misses photos at
    Hamming distance 4 to 6 whose differing bits fall in all four chunks:
    fewer groups, never a wrong one (`duplicate/detect.go:96`).
  - medium: search's place channel fails whenever a matching place holds an
    Asset the filter lets through (SQLite flattens the CTE and refuses
    `bm25`), so search answers without places; `AS MATERIALIZED` would fix
    it (`search/compose/search.go:477`, `search/compose/compose_test.go:327`).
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

- **Hashing and Studio's CPU develop run only in the web host, so a native
  build cannot upload or export from Studio.** Owner:
  `client/host/crates/blake3-wasm` and `client/host/crates/studio-wasm`,
  behind the host calls `files.hash`, `studio.sample` and `studio.export`
  (`client/src/platform/hash.ts`, `client/src/platform/download.ts`). Both are
  wasm-bindgen crates that only the web host's workers load
  (`client/host/src/host.js`); `hashFile` throws on any platform but web, and
  no native host implements the two Studio calls. The fix follows
  `client/crates/timeline-core` and `client/ext/lumilio-timeline`: move both
  into `client/crates/` as core crates with no nsh or wasm-bindgen types, keep
  thin wasm builds for the web host, and add `ext/` crates that answer the
  same calls natively (hashing streams the file in Rust). The CPU develop has
  no tests and nothing compares it with the preview shader
  (`client/src/features/studio/develop.wgsl`); add a parity test when it
  moves. The BLAKE3 build is also scalar: `blake3` lacks its `wasm32_simd`
  feature and `task client:wasm` builds without `+simd128`, so hashing runs
  at about 560 MiB/s where SIMD reaches about 1250 MiB/s (one thread, 1 GiB,
  2.1 GHz Xeon under node). Enable both when it moves; a SIMD-only module
  will not load in Safari before 16.4, so either accept that or ship two
  builds chosen with `WebAssembly.validate`. Cost: the desktop app cannot
  ship upload or Studio export until this lands, and every web upload hashes
  at about half the speed it could.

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
