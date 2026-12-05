# Decision: Docker runs one Lumi image, opt-in beside the Server

Status: implemented

## Problem

The Hub-era deployment shipped `lumen-{cpu,cuda,vulkan}.compose.yml` and a
separate image per backend. Users had to pick a file and an image tag that
matched their hardware, and a mismatch silently ran on the CPU. A bundled
node also has a cost: SigLIP, faces, and OCR hold about 2.5 GB of memory
even when no task runs, which a small NAS may not have to spare.

## Decision

- **One image.** `ghcr.io/edwinzhancn/lumi:<version>` (amd64, arm64) serves
  CPU, CUDA, and Vulkan. Linux `lumid` links all three IREE HAL drivers, so
  the binary is the same. The image is debian-slim with `libvulkan1` and
  Mesa; `libcuda` comes from the NVIDIA Container Toolkit at run time.
- **The runtime is detected, the GPU is passed in.** `LUMI_RUNTIME=auto`
  is CUDA when the NVIDIA driver is visible, otherwise CPU; Vulkan is
  experimental and only runs when `LUMI_RUNTIME=vulkan`. The only thing a
  user adds for a GPU is the passthrough (`gpus: all`, or
  `devices: [/dev/dri]`), written as commented lines in the compose file so
  single-file platforms (Unraid, Portainer) work unchanged. lumid runs as
  root in the container, so no `render` group is needed.
- **Environment, not files.** The entrypoint turns `LUMI_*` variables
  (`CAPABILITIES`, `RUNTIME`, `REGION`, `SIGLIP_MODEL`, `BIOCLIP_DATASET`,
  and others) into `lumi apply --no-start` on every start, then runs lumid
  in the foreground under tini. One volume (`/lumi`) holds configuration
  and models. `lumi update` refuses to run in the container; an update is a
  newer image.
- **Same host is opt-in.** `deploy/compose/compose.yml` has a `lumi`
  service in the `ml` profile; `docker compose --profile ml up -d` starts it
  beside the Server. Without the profile only the Server runs and Lumen
  Intelligence is absent.
- **Another machine** runs `deploy/compose/lumi.compose.yml`, or Lumi
  natively from its install script.
- **Host networking everywhere.** The Server, the bundled node, and the
  remote node all use `network_mode: host`, so nodes announce
  `_homenative._tcp` over mDNS and the Server finds them with no
  configuration. A bundled node and LAN nodes serve together, GPU first.
- **The image is pinned by `lumen.lock.json`.** Both compose files carry
  `tag@digest`, written by `task lumen:sync` and checked by `lumen:check`
  ([2026-11-28-desktop-managed-lumi](2026-11-28-desktop-managed-lumi.md)).
- The site's Docker wizard writes `.env` lines plus, for a GPU, a
  `compose.override.yml` that survives replacing `compose.yml`, or a
  complete `lumi.compose.yml` for another machine.

Verified on radxa (Intel N100) on 2026-11-28: with `--profile ml`,
`LUMI_RUNTIME=vulkan`, and the override, the bundled node served SigLIP,
faces, and OCR on the iGPU, and the Mac's native node served BioCLIP; a
fresh upload of the demo profile reached full coverage on all four tasks.

## Alternatives considered

**Immich-style tag suffix plus an `hwaccel` extends file** — rejected. Two
settings must agree (the tag and the extends file); a mismatch silently
falls back to the CPU, and `extends` breaks platforms that take a single
compose file.

**One image per backend** — rejected. The binary is the same; separate
images triple the publishing and pinning for nothing.

**Per-backend compose files (the Hub layout)** — rejected for the same
reason as the tags: the user picks a file to match hardware the container
can detect itself.

**Bundled node always on** — rejected. It costs gigabytes of memory on
hosts that run ML elsewhere or not at all; the profile keeps ML optional,
as the product promises. Idle unload in lumid would remove the cost and is
later lumid work.

**Bridge networking with published ports** — rejected. mDNS does not cross
a bridge, so every node would need a static address in the Server
manifest, losing nodes that join and leave without configuration.
