# Decision: Lumi is the only inference node Photos knows

Status: implemented

## Problem

Lumen Intelligence ran on Lumen Hub: a Python service with YAML presets
(`minimal|basic|brave`), per-backend Compose files and images, a
`lumen-cli` installer, and a Desktop path that rendered Hub YAML and
verified Ed25519 package manifests. Lumi (`EdwinZhanCN/lumi`) is a Rust
node (`lumi` configures, `lumid` serves) that speaks Home Native v2
([2026-11-26-home-native-v2](2026-11-26-home-native-v2.md)), runs CPU,
Metal, CUDA, and Vulkan from one binary per platform, and owns its own
capability catalog. Keeping both would mean two installers, two
configuration models, and two sets of documentation for one feature.

## Decision

Lumi replaces Lumen Hub everywhere: Server, Desktop, the Docker deployment,
fixtures, and documentation. Nothing installs, pins, supervises, or
documents the Hub; only decision records and postmortems still name it.

- **Product naming.** Lumen Intelligence is the feature; Lumi is the node
  program. The four capability labels stay the canonical terminology
  (Image Semantic Analysis, Person Recognition, OCR Text Recognition,
  BioCLIP Species Recognition).
- **Setup is capabilities, not presets.** Every surface (Desktop Settings,
  `.env` for Docker, `lumi` on a standalone computer) chooses capabilities,
  the SigLIP model, the BioCLIP dataset, a runtime, and a cache or volume.
  Lumi alone turns that into `lumid.toml` (`lumi apply`); Photos never
  writes node configuration itself.
- **The SDK is released, not replaced.** SDK work is tagged and Photos
  requires the tag (`lumen-sdk v1.6.0`); no `replace` directive or
  `go.work` lands in Photos. The SDK stays the only Home Native client and
  the owner of the protocol and contract registry. Lumi keeps verbatim
  copies of the contracts checked by its `home-native.lock`.
- **No upgrader.** Hub installs and Hub-era embeddings (512-d
  `antelopev2` faces) are not migrated; nothing is in production before
  rc.1 and development environments are rebuilt.

Deployment and Desktop specifics:
[2026-11-27-lumi-docker-deployment](2026-11-27-lumi-docker-deployment.md),
[2026-11-28-desktop-managed-lumi](2026-11-28-desktop-managed-lumi.md).

## Alternatives considered

**Support Hub and Lumi side by side** — rejected. Both speak Home Native
v2, so the Server could use either, but Desktop and Docker would carry two
installers and two configuration models, and the docs two of everything,
for a node nobody would choose once Lumi covers the same capabilities.

**Keep Hub's preset model on top of Lumi** — rejected. Presets were a
bundle of capability, model, and resource choices that users had to map
back to what they wanted; Lumi's catalog states the choices directly and
validates them. A Photos-side preset table would be a second catalog to
keep in step with Lumi's.

**Point Photos at the SDK source with `replace` or `go.work`** — rejected.
Builds would depend on a sibling checkout and CI could not reproduce them;
releasing the SDK first keeps every Photos commit buildable from tags.
