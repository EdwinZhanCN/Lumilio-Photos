# Decision: Photos speaks Home Native v2

Status: implemented

## Problem

Lumi replaces Lumen Hub as the inference server. Lumen Hub spoke the v1
`Inference` protocol: a task string, a payload MIME, a free-form `meta` map,
and per-task JSON schemas (`embedding_v1`, `face_v1`, ...). Photos also
carried a v1-only tensor fast path, with libvips preprocessing that had to
match each model's resize and crop byte for byte. A v2 draft replaced that
with a closed `Task` enum and one typed `oneof` per task in the proto. That
draft selects a model by ID just as v1 could. It also makes every new
capability a breaking proto change. Neither shape can carry standard APIs
(OpenAI, Anthropic, ASR, TTS) or the zero-config, multi-vendor discovery
Home Native is meant for.

## Decision

Photos uses Home Native v2, specified in the Lumen SDK
(`docs/home-native/protocol.md`, `docs/home-native/contracts.md`). The SDK
package `pkg/homenative` is the only client.

- **Frozen envelope, evolving contracts.** `Describe` streams a node's
  offerings, each a (contract, model, attributes) triple. `Invoke` carries
  a contract ID, an optional model, an opaque body, and JSON params. A new
  capability is a new contract ID such as `hn.ocr/1`, never a proto change.
- **Photos tasks map to contracts** in `service.lumenTasks`. Species
  classification is `hn.classify.image/1` with `classify.domain=species`.
  The capabilities API keeps its five task names.
- **Embedding spaces, not model IDs, key the catalog.** Semantic and face
  vectors are stored under the space their contract result names. A text
  or image query is pinned to the space of the default semantic index, so
  it never compares across spaces. Every frame of one video is pinned to
  the space of its first frame. Ingest embeds unpinned, so swapping the
  model starts a new space instead of failing.
- **Encoded images only.** Photos sends the medium WebP derivative, or a
  JPEG video frame, with a sniffed content type. The node decodes and
  preprocesses it. The tensor path, `imagesource.MLImage` pixels, and the
  libvips ML decoders are gone.
- **Discovery** browses `_homenative._tcp` (manifest
  `lumen.discovery_service_type`). The v1 chunk and failure-cooldown keys
  are removed from the manifest. Health is `grpc.health.v1` for the service
  `home_native.v2.HomeNative`.
- **Mixed nodes route GPU-first** (SDK `v1.6.0`, 2026-11-28). Every node
  that offers a contract is a candidate, so a bundled CPU node and a LAN GPU
  node serve side by side. The common attribute `exec.device` (`gpu|cpu`)
  ranks GPU offerings first; within a class, fewer in-flight calls, then
  rotation; the CPU class is the fallback. Photos adds no routing of its
  own.
- **fakelumen is a Home Native node.** Fixtures are keyed by (contract,
  sha256(body)) under `records/<contract with / as @>/`. The manifest
  (`schemaVersion` 2) keeps recorded offerings per contract. This is the
  same record/replay decision as
  [2026-08-14-lumen-record-replay](2026-08-14-lumen-record-replay.md), on
  the new boundary. The five face fixtures were recorded from Lumi v0.1.1
  (`yunet-sface/v1`, 128-d) on 2026-11-28.

## Alternatives considered

**Restore v1** — rejected. v1's extensibility came from untyped task
strings and `meta`. Each new task still needed a side-channel JSON schema,
and model selection and embedding-space identity were implicit. Home Native
v2 keeps v1's open-endedness, but versions each contract and names the
space in the result.

**The typed-oneof v2 draft** — rejected. Every task, and every vendor's
task, would edit the shared proto. A closed enum cannot carry OpenAI or
Anthropic bodies verbatim. Choosing a model by ID was already possible in
v1, so the draft gained nothing.

**Triton / KServe Open Inference Protocol** — rejected as the core. It
models tensors, not tasks, so preprocessing and postprocessing move back
into every client. It has no discovery, no notion of a default offering or
embedding space, and no streaming of standard API bodies. It can sit behind
a node as an implementation detail.

**Per-vendor HTTP APIs (OpenAI-compatible only)** — rejected as the only
surface. No discovery, no capability description, and no face or OCR
contracts. They are carried instead as mirror contracts
(`openai.embeddings/1`), with reserved IDs for chat, ASR, TTS, and
Anthropic messages.
