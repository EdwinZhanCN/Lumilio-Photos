# Lumi migration

Status: active, created 2026-11-27. Lumi `v0.1.1` is released
(`EdwinZhanCN/lumi`, 2026-11-28: tarballs and zips, no container image;
adds `lumi update`) and runs locally on the owner's Mac (`~/.lumi`, Metal, all four capabilities ready).
Photos speaks Home Native v2 on branch `feat/lumi-migration`
([decision](../../../.agents/decisions/2026-11-26-home-native-v2.md)).
Directions below were agreed with the owner on 2026-11-27.
L0 done 2026-11-27: Lumen SDK `v1.5.0` tagged (Lumen-SDK PR #8; control
v2 stubs regenerated from Lumi's `control.proto`, adding `Shutdown` and
`pid`); Server and Desktop require it. L1.1 and L1.2 done 2026-11-28
(evidence below). L2 done 2026-11-28: Lumen SDK `v1.6.0` (PR #9) and Lumi
`main` (PR #1) route GPU-first. L3 done 2026-11-28: Lumi `v0.1.2` ships
`ghcr.io/edwinzhancn/lumi` (public, amd64 + arm64). L4 done 2026-11-28:
the Docker deployment runs Lumi. L5 done 2026-11-28: Desktop installs and
supervises Lumi. Next: L6.

Goal: Lumi is the only inference node Photos knows. Server, Desktop,
Docker deployment, fixtures, and documentation name Lumi; nothing installs,
pins, supervises, or documents Lumen Hub. `git grep -i "lumen hub"` matches
only decision records and postmortems.

## Non-goals

- New ML capabilities, models, or contracts beyond the five Photos uses.
- Idle unload in lumid (Immich-style model TTL). It is a later lumid
  feature; this plan keeps the bundled container opt-in instead.
- An upgrader for Hub installs or Hub-era embeddings. Nothing is in
  production; dev environments are rebuilt.
- macOS GPU in Docker. Metal users run Lumi natively (Desktop or
  `install.sh`).

## Decisions (frozen 2026-11-27)

### Lumen SDK is released, not replaced

The SDK work is pushed and tagged, then Photos and Desktop require the
tag. No `replace` directive and no `go.work` land in Photos. The SDK stays
the only Home Native client and owner of the protocol and contract
registry; Lumi keeps verbatim copies checked by `home-native.lock`.

### One container image, runtime detected

Linux `lumid` already links the CPU, CUDA, and Vulkan HAL drivers into one
binary, so Lumi ships **one** image, `ghcr.io/edwinzhancn/lumi:<version>`,
multi-arch (amd64, arm64). There are no `-cuda` or `-vulkan` tags and no
`hwaccel`-style `extends` file: the only thing a user adds for a GPU is the
device passthrough (`gpus: all`, or `devices: [/dev/dri]`), written as
commented lines in the compose file so Unraid and Portainer work unchanged.

- The image is debian-slim plus `libvulkan1` and `mesa-vulkan-drivers`.
  CUDA's `libcuda` comes from nvidia-container-toolkit at run time, so the
  image carries no CUDA runtime.
- The entrypoint uses `LUMI_HOME=/lumi` (one volume for config and
  models). It turns environment variables (`LUMI_CAPABILITIES`,
  `LUMI_RUNTIME`, `LUMI_DISCOVERY`, `LUMI_INFERENCE_ADDR`,
  `LUMI_NODE_NAME`, `LUMI_SIGLIP_MODEL`, `LUMI_BIOCLIP_DATASET`,
  `LUMI_REGION`) into `lumi apply --yes --no-start`, then
  `exec lumid --config /lumi/lumid.toml` in the foreground under `tini`.
  `docker exec <c> lumi status` and `lumi logs` work as on a host.
  `LUMI_NODE_NAME` defaults to `auto`, re-derived from the host name on
  every start. `lumi update` refuses to install inside the image
  (`LUMI_CONTAINER`); users pull a newer image.
- `LUMI_RUNTIME=auto` (default) reuses the `lumi` driver probe: CUDA when
  the NVIDIA driver is visible, otherwise CPU. Vulkan is experimental and
  only runs when `LUMI_RUNTIME=vulkan`. The chosen runtime is logged and
  shown by `lumi status`; for Vulkan, the entrypoint logs the devices
  `vulkaninfo` finds and warns when the only one is a CPU (llvmpipe). The
  IREE Rust bindings cannot enumerate devices, so lumid does not.
- Intel/AMD passthrough is `devices: [/dev/dri]` only. lumid runs as root
  in the container, so no `group_add` is needed (the image has no `render`
  group, so `group_add: [render]` fails to start).

Rejected: Immich's tag suffix plus `hwaccel.ml.yml` (two settings that must
agree; mismatch silently falls back to CPU; breaks on single-file compose
platforms); per-backend images (the binary is the same).

### Bundled and LAN nodes merge; routing is per contract and GPU-first

The SDK client already merges mDNS, broker, and static resolvers and
matches offerings per contract, so one Photos can use a bundled CPU node
for OCR and Face and a LAN GPU node for SigLIP at the same time. The
catalog keys vectors by embedding space, so mixed nodes never compare
across spaces.

Before L2 the client rotated requests across every matching node, so a
CPU node took as many calls as a GPU node. The protocol now has a common
attribute `exec.device` (`gpu|cpu`, listed in the SDK's
`contracts/common.json`, valid on every contract). Lumi sets it from the
model's backend (Metal, CUDA, and Vulkan are `gpu`). The SDK tries `gpu`
offerings first; within a class it prefers nodes with fewer of its calls in
flight, then rotates; the other class is the fallback. An offering without
the attribute counts as `cpu`.

### Docker deployment shapes

- **Same host (opt-in).** `deploy/compose/compose.yml` gains a `lumi`
  service under `profiles: ["ml"]`. The Server already uses
  `network_mode: host` for mDNS, so `lumi` does too: it advertises
  `_homenative._tcp` and the Server finds it with no config change. Enable
  with `docker compose --profile ml up -d`.
- **Remote node.** `deploy/compose/lumi.compose.yml` runs the same image
  with host networking on another machine, or the user runs `install.sh`.
  Photos discovers it; no URL is entered.
- `lumen-{cpu,cuda,vulkan}.compose.yml` are deleted.

### Desktop installs a pinned Lumi and supervises lumid itself

- `lumen.lock.json` pins a Lumi release: tag, revision, per-platform
  archive SHA-256 (darwin-arm64, windows-x64, windows-arm64), and the
  control proto SHA-256. The generated release catalog comes from that
  release, not from Lumen-Hub. One artifact per platform; the backend is
  configuration, not a profile.
- Desktop keeps its own `LUMI_HOME` under private app data, separate from
  a user's `~/.lumi`.
- Settings asks for capabilities (SigLIP model, Face, OCR, BioCLIP
  dataset), runtime, region, and cache directory, replacing the Hub
  `minimal|basic|brave` presets. Desktop writes config with
  `lumi apply --yes --no-start --json`, replacing Hub's `config render`.
- Desktop's existing supervisor runs `lumid --config <home>/lumid.toml`
  directly, so the owner lock and parent liveness still bind lumid to the
  Desktop session. It stops lumid through control `Shutdown` with the
  `lumid.token` bearer (graceful mDNS goodbye), and kills only after the
  timeout. Readiness and status stay on control v2 `WatchStatus`.
- If a standalone Lumi already answers on the managed endpoint, Desktop
  reports it and uses it instead of starting a second lumid on the same
  port.

## Execution phases

### L0 — Build green on a released SDK (done 2026-11-27)

SDK `v1.5.0` tagged; Photos requires it. Evidence: `task desktop:test`,
`task web:test`, `task verify:generated`, `task atlas:check`, and Go tests
of every touched Server package. The full `task server:test` runs on
radxa at the next section end.

### L1 — Prove Photos against real Lumi, re-record fixtures

1. Done 2026-11-27 against Lumi v0.1.0 (Metal, M2 Pro). The SDK
   `hn-conformance` passed 55/55 on all five contracts. A throwaway test
   drove `service.LumenService` with Photos' own medium WebP derivatives
   of Lumilio-Assets photos: every task available; semantic image and text
   share `siglip2-base-patch16-224/v1` (768-d, aesthetic score) and rank a
   portrait above an unrelated caption; faces `yunet-sface/v1` (128-d, 5
   landmarks) give 0.954 for the same person vs 0.079 across people; OCR
   reads 17 and 33 regions; BioCLIP returns `TreeOfLife200MCore` taxa.
2. Done 2026-11-28 on radxa with the Mac's lumid (v0.1.1) as upstream. `@people`
   passed in record mode: upload, ingest, Lumi face recognition, clustering,
   and merge end to end. The five face records were rewritten in place
   (identical body hashes, so derivatives are unchanged); face embeddings
   are now 128-d `yunet-sface/v1` instead of 512-d `antelopev2`. Only the
   face contract was kept. Replay: 6/6 face hits and `@people` passed. The
   tested remote-daemon recording procedure is in the fixtures skill.
3. Remove the remaining Server-side Hub references
   (`server/config/profiles.go`, `server/tools/lumenlock`), regenerate
   config examples.

### L2 — GPU-first routing (SDK + Lumi) (done 2026-11-28)

1. SDK `v1.6.0` (Lumen-SDK PR #9): `exec.device` in `protocol.md`
   (Selection step 6, Common attributes) and `contracts/common.json`; the
   registry accepts it on every contract and rejects other values, so
   `hn-conformance` checks it. Routing tests cover GPU over CPU and
   unmarked nodes, a node's GPU offering over its CPU one, CPU fallback
   when the GPU node is Unavailable, and busy nodes behind idle ones (a
   mutation check fails it without the load ordering).
2. Lumi PR #1 (merged, unreleased): every offering carries `exec.device`;
   `home-native-sync.py` also copies `common.json`; `home-native.lock` is
   at SDK `v1.6.0`. A Metal build passed `hn-conformance` 33/33, and beside
   the v0.1.1 node the SDK sent it 8/8 calls.
3. Photos requires SDK `v1.6.0`; fakelumen's builtin offerings say `cpu`.
   Recorded offerings keep what the recording node advertised.

### L3 — Lumi container image (lumi repo) (done 2026-11-28)

1. `lumi apply --runtime auto` and `--node-name auto` (Lumi PR #2).
2. `docker/Dockerfile`, `docker/entrypoint.sh`, and `docker/README.md` as
   frozen above; lumid runs under tini and exits 0 on `docker stop`.
3. `release.yml`: `image-smoke` runs `docker/smoke.sh` natively on amd64
   and arm64 before publishing; `image` pushes the multi-arch image on
   tags. The package was public on first push.
4. Lumi `v0.1.2` released (run 46115918908, every job green). Evidence on
   radxa: the published image passes `smoke.sh`; a CI-built image with
   `devices: [/dev/dri]` and `LUMI_RUNTIME=vulkan` ran SigLIP 2 and
   YuNet/SFace on `Intel(R) Graphics (ADL-N)`, passed `hn-conformance`
   33/33 from the Mac, and was discovered over mDNS as `radxa-x4`. CUDA is
   unverified on real NVIDIA hardware (no such host); `auto` falls back to
   CPU without the driver, as the smoke checks. Image size 512 MB.

### L4 — Photos Docker deployment (done 2026-11-28)

1. `compose.yml` gains `lumi` (profile `ml`, host network, `lumi-home`
   volume, `LUMI_*` from `.env` with defaults, commented GPU lines);
   `lumi.compose.yml` runs a node on another machine; the
   `lumen-*.compose.yml` files are deleted. The Server release bundle
   ships `lumi.compose.yml` and its README names the `ml` profile.
2. The image is pinned as `tag@digest` in both compose files, not in
   `lumen.lock.json`: Renovate's docker-compose manager updates that form
   natively (rule "lumi image", never automerged), and the lock is still
   the Hub's until L5 rewrites it with Desktop's catalog. `compose:test`
   asserts both files pin the same `version@sha256` image. `lumenlock`
   no longer reads Compose presets. The site reads the image from
   `lumi.compose.yml` at build time (`__LUMI_IMAGE__`), so it is never a
   third copy; the site CI filter includes that file.
3. `DockerComposeConfigurator.vue`: location (this host / another
   machine), hardware (CPU, NVIDIA, Intel/AMD Vulkan), capabilities and
   download source. This host gets `.env` lines plus, for a GPU, a
   `compose.override.yml` that survives replacing `compose.yml`; another
   machine gets a complete `lumi.compose.yml`. Checked in a browser.
4. Evidence: `task compose:test` (a mutation without the profile fails
   it), `lumen:check`, `site:build`, `site:checks`, `atlas:check`,
   `terminology:check`. On radxa, a Server image built from this branch
   with `--profile ml`, `LUMI_RUNTIME=vulkan`, and the override: both
   containers healthy, the Server discovered `container-radxa-x4` over
   mDNS (and the Mac's node), and SigLIP 2 and YuNet/SFace were ready on
   the Intel iGPU.
5. For L5: `renovate-config-validator` rejects the Hub custom manager's
   fixed fields (`depName`, `datasource`, ... must be `*Template`). This
   predates L4; L5 replaces that manager with the Lumi lock.

### L5 — Desktop manages Lumi (done 2026-11-28)

1. `lumen.lock.json` is schema 3 and pins the Lumi release: `release` is
   chosen; the tag's revision, the `SHA256SUMS` hash, the image
   `tag@digest`, the catalog hash, and the hash of Lumi's
   `proto/lumi/control/v2/control.proto` are derived. This supersedes
   L4 item 2: `task lumen:sync` now writes the compose `image:` lines from
   the lock, `lumen:check` checks them offline, and Renovate bumps only
   the lock (custom manager on `EdwinZhanCN/lumi`, group "lumi"; its
   docker-compose updates of the image are disabled). `sync` and `verify`
   also compare Lumi's proto structurally with the SDK's generated
   `controlv2`, so a Lumi whose control API the SDK lacks is refused.
2. The installer downloads the platform archive (`darwin/arm64`,
   `windows/amd64`, `windows/arm64`), verifies its SHA-256 against the
   generated catalog, extracts only regular files under the archive root,
   probes `lumi` and `lumid`, and promotes them through `current.json`.
   Ed25519 package manifests and `controlv1` are deleted.
3. Setup is capabilities, SigLIP model, BioCLIP dataset, runtime, and
   cache directory (`dto.LumenSetup`; Settings shows the model or dataset
   select under its capability and the runtimes Lumi supports here, CUDA
   first only with `nvcuda.dll`). Before every start Desktop runs the
   installed `lumi apply --no-start` with discovery off, inference
   `127.0.0.1:50051` and control `127.0.0.1:50052` stated explicitly
   (Lumi otherwise defaults control to 50052 whatever the inference port).
   A reconfiguration is applied to a disposable home first.
4. The factory refuses to start beside a node already answering control
   (`lumen_external`), and stops lumid with control `Shutdown` and the
   `lumid.token` bearer, killing the tree only after 10 s. The status watch
   and failure monitor start after the readiness handshake: started
   before it, they had no instance ID, dropped every status, and stopped a
   healthy lumid after a second (found on the Mac run; regression test
   `TestCurrentFactoryFollowsTheInstanceItStarted` fails on the old order).
5. Evidence: `task desktop:test`, `go vet` (also `GOOS=windows`, amd64 and
   arm64, with the tests compiled), `go tool mygo i18n check` and `vet`,
   `lumen:check`, `lumen:verify`, `atlas:check`, `terminology:check`,
   `renovate-config-validator` (valid; its remaining migration notes are
   unrelated `matchPackagePatterns` rules). Mac run of the production
   factory with the real v0.1.2 release and the built Desktop binary as
   supervisor: the archive downloaded and verified in under a second;
   beside the owner's running `~/.lumi` node the start failed with
   `lumen_external` and did not touch it; `lumi apply` wrote the config;
   from a cold cache Person Recognition and OCR Text Recognition reported
   byte progress, then Ready on Metal; `Shutdown` with the token made
   lumid exit by itself in 11 ms with no process left. The Settings window
   was checked through the panel tests, not by clicking through the app.

### L6 — Documentation and completion

1. Site docs (en, zh-cn): installation, Lumen Intelligence pages,
   developer integration, landing sections. `README.md`, `README.en.md`,
   `CONTRIBUTING.md`, `desktop/README.md`, `docs/lumen-catalog.md`,
   `docs/test-assets.md`, skills that still name the Hub.
2. Complete the plan: extract the frozen decisions into
   `.agents/decisions/`, delete this file.

## Validation boundaries

- Photos and Desktop build against a tagged SDK; no `replace` or `go.work`.
- Against real Lumi: semantic search, People, OCR, and species all
  populate from a fresh upload; replayed fixtures are Lumi recordings.
- Two nodes, one CPU and one GPU, both offering SigLIP: requests go to the
  GPU node; with the GPU node gone, requests fall back without errors.
  Capabilities split across nodes are all used.
- Docker: `--profile ml` on Linux yields a discovered node with no Server
  config change; without the profile, Photos boots with ML absent and
  healthy; a remote `lumi.compose.yml` node is discovered.
- Desktop on macOS: pinned install, Ready status, graceful stop, standalone
  coexistence, as in L5.
- `task server:test`, `task web:test`, `task desktop:test`,
  `task compose:test`, `task verify:generated`, `task atlas:check` green.
- `git grep -i "lumen hub\|lumen-hub"` matches only `.agents/decisions/`
  and `.agents/postmortems/`.
