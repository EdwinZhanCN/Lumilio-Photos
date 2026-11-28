---
name: lumilio-lumen-fixtures
description: Use when changing Lumen inference, fakelumen, semantic/face/OCR/
  species E2E behavior, or recorded fixtures in Lumilio Photos — record real
  Home Native node (Lumi) responses once, replay them keyless and GPU-less in
  CI, and review every fixture diff.
---

# Record And Replay Lumen Inference

`server/tools/fakelumen` is the external inference boundary used by the
isolated E2E stack (`lumen-fixture` in `web/e2e/compose.yml`). It is a Home
Native v2 node (`home_native.v2.HomeNative` plus `grpc.health.v1`; the
protocol and contract registry live in the Lumen SDK repository under
docs/home-native). Product code still
exercises discovery, gRPC streaming, derivative loading, queues, SQLite
vector storage, retrieval, and best-frame selection; only model inference is
faked.

Default mode is **replay**. Lookups are `(contract, sha256(body))`, where
the body is the encoded derivative Photos sends. Offerings are per contract:
a contract with recorded fixtures advertises its recorded upstream
offerings, every other contract keeps the builtin deterministic offering
(text and image embedding in `lumilio-e2e-deterministic/v1`, species
classification, OCR, face recognition). Misses fall back to builtin results
(one constant 768-dimensional vector for embeddings, empty face and species
results, two fixed OCR lines) and increment `fixture_misses` on
`GET :16658/metrics`. Only face recognition for the `@people` portraits is
recorded today, from Lumi (`yunet-sface/v1`). `-strict` turns a miss
into an error; do not enable it in CI until the recorded set covers the
slices that run.

Recording is explicit and never implicit in CI. Every fixture diff is
reviewed.

## Record

A real Home Native node (Lumi) must be reachable from Docker at
`host.docker.internal:50051` (override with
`LUMILIO_LUMEN_RECORD_UPSTREAM`). The recording container's health check
proxies the node's `grpc.health.v1` status. Then, from the repository root:

```sh
task lumen:record          # compose.yml + compose.record.yml, rebuilds lumen-fixture
# seed and run the slices whose fixtures you want to refresh, e.g.:
task web:test:browser
task web:test:video-semantic
task web:e2e:down
```

`compose.record.yml` mounts `server/tools/fakelumen/fixtures` into the
container and runs fakelumen with `-record -upstream … -fixtures /record-out`.
The recording container runs as root so it can write the bind mount; `chown`
the resulting files if your umask leaves them root-owned.

With a remote daemon (`DOCKER_CONTEXT=radxa`) that relative bind mount
resolves on the **remote** filesystem. What works (2026-11-28):

1. Copy `server/tools/fakelumen/fixtures` to a remote directory and delete
   the records of the contract you re-record, so no stale record survives.
   Drop macOS `._*` files the copy carries.
2. Write an untracked overlay equal to `compose.record.yml` but binding
   `/record-out` to that remote directory, and pass it as
   `LUMILIO_E2E_COMPOSE_EXTRA` (only one extra file is supported).
3. `DOCKER_CONTEXT=radxa LUMILIO_LUMEN_RECORD_UPSTREAM=<mac-lan-ip>:50051
   task web:e2e:up` builds on the remote daemon. Lumi must bind a LAN
   address.
4. Run the slice from the Mac with
   `LUMILIO_E2E_BASE_URL=http://<remote-lan-ip>:16657`; tunnel
   `ssh -L 16658:127.0.0.1:16658` to read metrics.
5. `task web:e2e:down`, copy the recorded tree back.

Record only the contract the change needs. General seeding enables semantic
indexing, so a recording run also records text and image embeddings: keep
only the target contract's records and its manifest offering, or the
deterministic builtin offerings the other slices depend on are replaced.


What to review in the diff:

- `fixtures/manifest.json` (`schemaVersion` 2) — `recordedFrom`,
  `recordedAt`, and the protojson offerings of each contract that has a
  recorded fixture. Replay advertises these in place of the builtin offering
  of the same contract.
- `fixtures/records/<contract>/<sha256>.json`, with `/` in the contract ID
  written as `@` (`records/hn.face.recognize@1/`) — body hash, content type,
  params, optional inline text (small `text/*` only), the response model, and
  the response `items` as JSON. Binary image bodies stay hash-only on
  purpose; do not paste them in.

Re-recording the same `(contract, body)` pair overwrites in place. A
derivative change (libvips, thumbnail size, seed media) produces new hashes;
delete stale records in the same PR rather than accumulating orphans.

## Replay locally

```sh
task web:e2e:up            # default: embedded fixtures, builtin fallback on miss
```

Inspect `http://127.0.0.1:16658/metrics` after a slice. `requests`,
`fixture_hits`, `fixture_misses`, `recorded`, and `injected_failures` are
counted per contract ID. `POST :16658/fail-next` with
`{"contract":"hn.ocr/1","count":1}` arms replay-only `UNAVAILABLE`
failures.

## Unit tests vs E2E

Queue and service tests stub `LumenService` in-process — they do not talk to
fakelumen. Do not replace those stubs with recorded gRPC fixtures; the
record/replay boundary is the external Home Native contract, not the Go
interface. `server/internal/service/lumen_service_test.go` runs the service
against an in-test Home Native node to pin the contract mapping.

## Verify

```sh
cd server && go test ./tools/fakelumen/
task compose:test          # includes compose.record.yml
```

Then run the E2E slice whose fixtures changed. A fixture-only change still
needs `web:test:browser`, `web:test:video-semantic`, or `web:test:people`
according to which records moved.
