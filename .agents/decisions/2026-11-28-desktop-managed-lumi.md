# Decision: Desktop installs a pinned Lumi and supervises lumid itself

Status: implemented

## Problem

Desktop offers Lumen Intelligence on the same computer without the user
installing anything. Under Lumen Hub it downloaded a release profile,
verified Ed25519 package manifests, rendered Hub YAML from presets, and
spoke a vendored `controlv1`. With Lumi it must install the right release,
configure it without duplicating Lumi's catalog, keep lumid's lifetime
bound to the Desktop session, and not collide with a Lumi the user runs
on the same computer. The pin also has to stay one version across Desktop
and the Docker deployment.

## Decision

- **One lock pins everything.** `lumen.lock.json` (schema 3) chooses only
  `release`. `task lumen:sync` derives the tag's revision, the hash of the
  release's `SHA256SUMS`, the image `tag@digest`, the generated Desktop
  catalog (`desktop/internal/lumen/release_catalog.go`, one archive per
  Desktop platform: `darwin/arm64`, `windows/amd64`, `windows/arm64`), and
  the `image:` lines of both compose files. `sync` and `verify` also compare
  Lumi's `control.proto` structurally with the SDK's generated `controlv2`
  and refuse a mismatch, so the SDK is released first.
  `lumen:check` proves lock, catalog, and compose images agree offline.
- **Renovate bumps only `release`** (custom manager on `EdwinZhanCN/lumi`,
  group "lumi", never automerged); the PR author runs `lumen:sync`.
  Renovate's own docker-compose updates of the Lumi image are disabled.
- **Install** streams the platform archive into staging, checks its SHA-256
  against the catalog, extracts only regular files under the archive root,
  probes `lumi` and `lumid`, and promotes them through `current.json`.
  Desktop's Lumi home is private app data (`lumen/home`), never `~/.lumi`.
- **Configuration is `lumi apply`.** Before every start Desktop runs the
  installed `lumi apply --yes --no-start` with the saved setup
  (`dto.LumenSetup`: capabilities, SigLIP model, BioCLIP dataset, runtime,
  cache directory) and the download region. A reconfiguration is first
  applied to a disposable home, then restarts lumid, and rolls back to the
  previous setup if the start fails.
- **The managed node is loopback-only.** Inference `127.0.0.1:50051`,
  control `127.0.0.1:50052`, both stated to `lumi apply` (Lumi's control
  default does not follow the inference port), discovery off. The Desktop
  Server names it as a static node.
- **Desktop's supervisor runs lumid.** The owner lock and parent liveness
  bind lumid to the Desktop session. Readiness is a control v2 handshake
  that proves the version and runtime; status is `WatchStatus` of that
  instance, started only after the handshake has learned the instance ID.
  Stop is control `Shutdown` with the `lumid.token` bearer, then a kill
  after 10 seconds.
- **A node already on the endpoint is external.** If control answers before
  Desktop starts lumid, the start fails with `lumen_external` and Desktop
  uses that node; it never starts a second lumid on the same ports.

## Alternatives considered

**Let Lumi manage its own daemon (`lumi start`, `~/.lumi`)** — rejected.
lumid would outlive Desktop and escape the owner lock and parent liveness,
and Desktop would share configuration with whatever the user does in a
terminal. A standalone Lumi remains welcome, as an external node.

**Desktop writes `lumid.toml` itself** — rejected. It would duplicate
Lumi's catalog: model revisions, manifest paths, and validation rules that
change with every Lumi release. `lumi apply` of the installed release is
always in step with the lumid it configures.

**Ed25519 package manifests (the Hub installer)** — rejected. The archive
digest from the release's `SHA256SUMS`, embedded in the Desktop binary at
build time, already fixes the exact bytes; a second signature chain added
keys to manage without a new guarantee.

**Pin the image only in the compose files** (the interim of the Docker
change, with Renovate's docker-compose manager) — superseded. Desktop and
Docker could then drift to different Lumi releases; one `release` field
now drives both.

**Announce the managed node on the LAN** — rejected. Desktop's node exists
for this computer's Server and stops when Desktop quits; announcing it
would make other Photos instances depend on a laptop's session. A user who
wants a LAN node runs Lumi standalone.

**Kill lumid on stop (the Hub behaviour)** — rejected. On Windows the
supervisor kills the tree hard; `Shutdown` lets lumid finish requests and
withdraw its state cleanly, with the kill kept as the bound.
