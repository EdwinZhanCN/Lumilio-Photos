---
title: Lumen Intelligence in depth
description: Understand node discovery, connectivity, readiness, and Docker networking boundaries, and troubleshoot by data path.
---

# Lumen Intelligence in depth

For normal deployment start with [Lumen Intelligence](../features/lumen-intelligence). This page only explains networking boundaries and troubleshooting; it is not another installation guide.

## Discovery and inference are two separate links

~~~text
Lumi node (lumid)
      │
      ├── mDNS announces the node address ───────→ Lumilio Photos
      │
      └── gRPC :50051 ←────────────── Lumilio reads the node's models and sends inference tasks directly
~~~

mDNS only tells Photos “which nodes exist on the LAN”. Which models a node offers, the media-derived data, and the inference results all travel directly between the Lumilio Server and the node over gRPC; discovery never proxies them.

When troubleshooting, check each of these separately:

1. Did the node finish downloading and warming up the model the task needs?
2. Did Photos receive the node's mDNS announcement?
3. Can Photos reach the announced address and `50051` directly?
4. Does the node offer the capability the current task needs?

## The programs involved

| Name | Role | Where it comes from |
| --- | --- | --- |
| **lumid** | The Lumi node: serves Image Semantic Analysis, Person Recognition, OCR Text Recognition, and BioCLIP Species Recognition | Installed with Lumi, run by Desktop, or the Lumi container image |
| **lumi** | Configures the node (`lumid.toml`), starts and stops `lumid`, shows status and logs | Installed beside `lumid` in `~/.lumi/bin`, and inside the container |
| **Lumen SDK** | Used by Lumilio Photos: discovers nodes, connects, and routes tasks | Built into Lumilio Photos; no separate install |

Desktop installs the Lumi release it was built for into its own application data and runs `lumid` itself; it does not use `~/.lumi`. Linux servers, NAS devices, and dedicated GPU hosts use Docker Compose.

## The official Docker networking contract

The published `compose.yml` (Server, with Lumi in the `ml` profile) and `lumi.compose.yml` both use Linux `network_mode: host`. Containers reuse the host's LAN interface directly, so mDNS and gRPC do not go through Docker port translation:

~~~text
LAN
├── NAS host network
│   ├── Lumilio Photos container (host network)
│   └── Lumi container, --profile ml (host network)
├── GPU host network
│   └── Lumi container from lumi.compose.yml (host network)
└── A laptop that is sometimes on
    └── Lumi installed with install.sh
~~~

These nodes can coexist and come online or go offline at any time. Photos routes each task to a ready node that offers it, a GPU node first; media storage does not need to move to the compute device.

### Why the release files do not ship a bridge variant

`ports: 50051:50051` only publishes a TCP port; it does not give a bridge container LAN mDNS. Even with a static address written in, you only get one fixed connection and lose nodes joining, leaving, and being discovered without configuration.

So the releases do not provide bridge networking or extra port mappings. If the container platform cannot create a host-network project, run Lumi natively on that machine instead of modifying the release Compose.

## Startup and readiness

`lumid` opens its gRPC ports and announces itself over mDNS as soon as it starts, then downloads and loads each model:

1. **starting**: the process is up and announced, but models are still downloading, loading, or warming up;
2. **ready**: at least one model accepts tasks; each model reports its own phase, so a large model can still be downloading while the others serve;
3. **Photos connects**: the SDK reads the node's models over gRPC and uses only the ones that are ready.

First-start time depends mainly on the capabilities you chose, the download source, disk, and runtime initialization. The `lumi-home` volume keeps the models; recreating or upgrading the container reuses them.

To see the node's own view:

~~~bash
lumi status                                # native install
docker exec lumi lumi status --watch       # lumi.compose.yml
docker compose exec lumi lumi status       # Server host, --profile ml
~~~

A reachable TCP port is not the same as models being ready; trust the model phases.

## Troubleshoot by symptom

| Symptom | Check first |
| --- | --- |
| A model stays downloading | `lumi logs` (or `docker logs lumi`) for download errors and disk space; try the other download source |
| Vulkan logs show only a CPU or `llvmpipe` device | Does the host have `/dev/dri`? Is `devices: [/dev/dri]` still in the Compose file? |
| CUDA is not used | Host `nvidia-smi`, the NVIDIA Container Toolkit, `gpus: all` in the Compose file; the log line `lumi: runtime cuda` confirms it |
| Node is ready but Photos has no node | Are both sides using host networking? Do the host firewall and LAN allow mDNS? |
| Photos sees the node but cannot connect | From the Photos host, test TCP `50051` on the announced address; check the node host's firewall |
| Desktop says Lumi already runs outside Lumilio Photos | A standalone `lumid` on this computer serves the same port. Desktop uses it; stop it with `lumi stop` to let Desktop run its own |
| Node connected but a task is missing | Is that capability turned on in the node? Does the status page show it? |
| Node and capabilities fine but the queue does not move | Task switches under Web **Settings → AI**, queue failure records, and repository scope |

To verify basic networking from the Lumilio Photos host, test the node's LAN address:

~~~bash
nc -vz 192.168.1.30 50051
~~~

This only confirms TCP reachability; the final authority is the node's model phases and the capabilities shown on the Lumilio status page.

## Lumi maintenance commands

On a computer where you installed Lumi yourself:

~~~bash
lumi              # change capabilities, runtime, or network settings
lumi status       # models and their phases
lumi logs -f      # follow the logs
lumi restart      # restart lumid
lumi prune        # delete models the configuration no longer uses
lumi update       # install the newest Lumi and restart
~~~

Lumi keeps its configuration, logs, and models in `~/.lumi`. In a container, change settings through the `LUMI_*` variables in `.env`; a change made with `docker exec … lumi apply` lasts only until the next start.

## Manual static nodes are only for explicit advanced topologies

The Lumen SDK still supports `discovery_static_nodes` in the Lumilio Server's full TOML. Use it only when you explicitly accept a fixed node address and maintain the full Server manifest yourself; it can also help temporarily distinguish “mDNS not received” from “gRPC cannot connect”.

Static nodes are not part of the official Docker wizard, and they do not give bridge networking dynamic discovery. Ordinary users should keep the release Compose's host networking and let Photos discover nodes.

## Data boundary

A node receives the media-derived data required for its tasks. Run nodes only on LAN devices you trust, and do not forward `50051` to the public internet. Original media and Lumilio SQLite state need backups; Lumi's model cache and logs can be recreated.
