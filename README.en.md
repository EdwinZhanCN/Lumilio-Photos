<div align="center">

# Lumilio Photos

[简体中文](README.md) | **English**

<img width="128" height="148" alt="Lumilio Photos logo" src="https://github.com/user-attachments/assets/9e51f2dd-af9c-47da-9232-cff9a6e6bf4f" />

Local-first photo and video management for your own Repositories.

[![Go](https://img.shields.io/badge/Go-1.25-00ADD8?style=for-the-badge&logo=go)](https://go.dev/)
[![SQLite](https://img.shields.io/badge/SQLite-3-003B57?style=for-the-badge&logo=sqlite&logoColor=f5f5f5)](https://sqlite.org/)
[![License: GPL v3](https://img.shields.io/badge/License-GPLv3-blue?style=for-the-badge&logo=gnu)](LICENSE)

</div>

> [!WARNING]
> Lumilio Photos is free, open-source beta software under active development. Back up important Repositories before upgrading and review the release notes for known limitations.

Lumilio Photos keeps your originals and application data on infrastructure you control. It provides one workspace for browsing, importing, organizing, searching, and processing media across Repositories. AI-assisted features are optional: core media management remains usable without a model server or external AI provider.

## Features

- Local-first photo and video management with explicit Repositories
- Albums, people, places, stacks, favorites, and duplicate management
- Upload, folder scanning, metadata extraction, thumbnails, and transcoding
- Search and filters across Repository metadata
- Optional Image Semantic Analysis, Person Recognition, OCR Text Recognition,
  BioCLIP Species Recognition,
  and classification through Lumen
- A responsive web interface served by the server
- Multi-user authentication with optional MFA and passkeys

## Install

The current version has no published image or installer yet, so it is built
from source; the bundles on
[GitHub Releases](https://github.com/EdwinZhanCN/Lumilio-Photos/releases) are
the previous version. On a Linux host or NAS with Git, Docker Engine and
Compose 2.23.1 or newer, run:

```bash
git clone https://github.com/EdwinZhanCN/Lumilio-Photos.git
cd Lumilio-Photos
docker compose -f deploy/compose/dev.compose.yml up -d --build
```

The first build takes a while. Then open `http://<Linux-host-IP>:6680`. No
domain, HTTPS or hand-written TOML is needed. Started this way, media and
application state live in Docker volumes, which suits a trial.

To keep them in directories of your own, start the deployment Compose file
with the image you just built. It is a new instance and does not carry over
what is in the Docker volumes:

```bash
docker compose -f deploy/compose/dev.compose.yml down
export LUMILIO_IMAGE=lumilio-photos:dev
export LUMILIO_STORAGE="$HOME/lumilio/media" LUMILIO_STATE="$HOME/lumilio/app-state"
mkdir -p "$LUMILIO_STORAGE" "$LUMILIO_STATE"
docker compose -f deploy/compose/compose.yml up -d --wait
```

The Compose file uses long bind-mount syntax with `create_host_path: false`,
so the directories must exist, and a mistyped path fails instead of silently
creating an empty directory.

For HTTPS at a domain, keep those exports and start the same Compose file with
its `caddy` profile:

```bash
LUMILIO_CONFIG=/app/config/docker-caddy.toml LUMILIO_DOMAIN=photos.example.com \
  docker compose -f deploy/compose/compose.yml --profile caddy up -d --wait
```

## Contributing

Development setup, generated files, tests, and commit conventions live
in [CONTRIBUTING.md](CONTRIBUTING.md).

## Optional AI with Lumen

Image Semantic Analysis, Person Recognition, OCR Text Recognition,
BioCLIP Species Recognition, and
classification are provided by a separate
[Lumi](https://github.com/EdwinZhanCN/lumi) inference node. They are
opt-in and are not required for importing, browsing, or organizing media.

With the same exports, `docker compose -f deploy/compose/compose.yml --profile ml up -d`
runs Lumi beside the server. Another computer can run Lumi from its install
script or `lumi.compose.yml`, and Lumilio Photos discovers it over mDNS. See
[Lumen Intelligence](site/docs/en/user-manual/features/lumen-intelligence.md)
for setup details.

## Documentation

- [User manual](site/docs/en/user-manual/features/index.md) (still describes the previous version)
- [Contributing](CONTRIBUTING.md)
- [Engineering guide](AGENTS.md)

## License

Lumilio Photos is licensed under the [GNU General Public License v3.0](LICENSE).
