---
title: Lumen Intelligence
description: "Enable Image Semantic Analysis, Person Recognition, OCR Text Recognition, and BioCLIP Species Recognition with Lumi on Desktop, a standalone computer, or Docker."
---

<script setup lang="ts">
import DockerComposeConfigurator from "../../../.vitepress/components/DockerComposeConfigurator.vue";
</script>

# Lumen Intelligence

Lumen Intelligence is the media-understanding layer that runs on **your own device or your LAN**: Image Semantic Analysis, Person Recognition, OCR Text Recognition, and BioCLIP Species Recognition. **Everything is optional**: without it, importing, browsing, albums, sharing, and backups keep working.

| Capability | What you get |
| --- | --- |
| Image Semantic Analysis | Find “boats by the sea” or “birthday party” in natural language, or similar media from one photo |
| Video semantics | Search for scenes inside videos |
| Person Recognition | Faces clustered automatically; name and organize them on the people page |
| OCR Text Recognition | Text in receipts, screenshots, and documents recognized and indexed |
| BioCLIP Species Recognition | Identify plants and animals, organized in the nature catalog album |

The models run in [Lumi](https://github.com/EdwinZhanCN/lumi), the Lumen Intelligence node. Lumilio Photos sends tasks only to nodes that are **discovered and ready**. Tasks run through background queues on demand; enabling a task does not process existing media immediately. Check coverage on the [Server Monitor](./monitor) page and backfill or rebuild there.

## Which path

Where the media lives and where the compute lives decide the path:

| Path | When to use it |
| --- | --- |
| [Desktop, on this machine](#path-1-desktop-on-this-machine) | You use Lumilio Photos Desktop on a Mac (Apple Silicon) or Windows computer |
| [Lumi on another computer](#path-2-lumi-on-another-computer) | A Mac, Linux, or Windows computer on your LAN has the compute |
| [Docker (Linux/NAS)](#path-3-docker-linux-nas) | The Server runs in Docker, or the compute is a Linux server, NAS, or GPU host |

Nodes from all three paths can serve one Lumilio Photos at the same time. When more than one node offers a capability, Lumilio prefers a GPU node and falls back to the others when it goes away.

## Path 1: Desktop, on this machine

1. Open **Settings…** from the menu bar or tray and go to **Lumen Intelligence**;
2. Turn on the capabilities you want, and choose the semantic model, the species catalog, the **runtime**, and the **model cache** (see [Configuration](#configuration));
3. **Install**: Desktop downloads the Lumi release this version of Lumilio Photos is built for and verifies its checksum, then starts it;
4. Wait for **Ready**. The first start downloads the models, with progress per model; tasks cannot run before that;
5. In the web app, turn the tasks on under **Settings → AI**.

Desktop's node serves only this computer: it listens on loopback and does not announce itself on the LAN. Changing the configuration later checks the new choices first, restarts Lumi on them, and returns to the previous configuration if the restart fails. Quitting Desktop stops Lumi.

If Lumi already runs on this computer outside Desktop, for example from Path 2, Desktop says so and uses that node instead of starting a second one.

## Path 2: Lumi on another computer

macOS (Apple Silicon) and Linux (x86-64, ARM64):

~~~bash
curl -fsSL https://lumi.lumilio.org/install.sh | sh
lumi
~~~

Windows (x86-64, ARM64), in PowerShell:

~~~powershell
irm https://lumi.lumilio.org/install.ps1 | iex
lumi
~~~

The installer puts `lumi` and `lumid` in `~/.lumi/bin`. `lumi` opens an interface to choose capabilities, a runtime (CPU, Metal, CUDA, or Vulkan), and network settings; applying starts `lumid`, which downloads the models and serves them. The status tab shows progress and logs.

| Command | |
| --- | --- |
| `lumi` | Configure and watch the node |
| `lumi start` · `stop` · `restart` | Control `lumid` |
| `lumi status` · `logs -f` | Show models and logs |
| `lumi apply --enable face --yes` | Configure without the interface |
| `lumi update` | Install the newest release and restart `lumid` |

The node listens on `0.0.0.0:50051` and announces itself over mDNS; allow TCP 50051 and mDNS in that computer's firewall.

## Path 3: Docker (Linux/NAS)

**On the Server's host**: the published `compose.yml` already contains a Lumi node in the `ml` profile. Start the Server with it:

~~~bash
docker compose --profile ml up -d
~~~

Without `--profile ml` only Lumilio runs, and Lumen Intelligence stays absent.

**On another Linux machine**: download `lumi.compose.yml` from the same release and run it there:

~~~bash
docker compose -f lumi.compose.yml up -d
~~~

Both use host networking, so Lumilio finds the node over mDNS with no Server configuration. The first start downloads the models into the `lumi-home` volume; follow it with `docker exec lumi lumi status --watch`, or on the Server's host with `docker compose exec lumi lumi status --watch`. **Do not switch to bridge networking**: mDNS does not cross a bridge network.

The defaults are Image Semantic Analysis, Person Recognition, and OCR Text Recognition on the CPU (or on CUDA when an NVIDIA driver is visible). For a GPU, other capabilities, or the mainland-China download source, generate the settings below:

<DockerComposeConfigurator lang="en" />

Each Lumilio Photos release pins the Lumi image it was tested with. To update, take `compose.yml` or `lumi.compose.yml` from the newer release and run `docker compose up -d` again; keep your `.env` and `compose.override.yml`. `lumi update` does not run inside a container.

## Configuration

| Item | Meaning | Advice |
| --- | --- | --- |
| **Capabilities** | Which of the four capabilities the node serves | Start with Image Semantic Analysis, Person Recognition, and OCR Text Recognition |
| **Semantic model** | SigLIP 2 Base or SigLIP 2 SO400M for Image Semantic Analysis | Base unless you have memory to spare; changing it rebuilds the semantic index |
| **Species catalog** | The label set for BioCLIP Species Recognition: Core or Full | Core; Full covers more species |
| **Runtime** | CPU, Metal (Apple Silicon), CUDA (NVIDIA), or Vulkan (Intel and AMD, experimental) | The GPU your computer has; CPU works everywhere |
| **Model cache** | Where model weights are downloaded | Not part of any repository; do not put it in media backups |
| **Download source** | huggingface.co, or hf-mirror.com for mainland China | Desktop follows its region preference |

Approximate needs per choice (disk for the download, memory while running):

| Choice | Disk | Memory |
| --- | --- | --- |
| Image Semantic Analysis, SigLIP 2 Base | 0.8 GB | 1.5 GB |
| Image Semantic Analysis, SigLIP 2 SO400M | 2.3 GB | 3.5 GB |
| Person Recognition | 0.04 GB | 0.3 GB |
| OCR Text Recognition | 0.05 GB | 0.5 GB |
| BioCLIP Species Recognition, Core | 4.1 GB | 4.5 GB |
| BioCLIP Species Recognition, Full | 5.2 GB | 5.5 GB |

## Data boundary

A node receives only the **media-derived data** required for each task (images, frames, text), never the database or account data. The operator of a remote node can see this data and its logs, so only use devices you trust; do not expose `50051` to the public internet. Back up original media and the database; model caches can be downloaded again.

Troubleshooting in depth: [Lumen Intelligence in depth](../help/lumen-intelligence-details).
