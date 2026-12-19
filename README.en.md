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

Lumilio Photos ships as a Linux Docker image, for a Linux host or NAS with
Docker Engine and Compose 2.23.1 or newer. Download the server bundle attached
to a [GitHub Release](https://github.com/EdwinZhanCN/Lumilio-Photos/releases);
its `.env` pins the multi-architecture image by OCI digest:

```bash
VERSION=release-version
tar -xzf "Lumilio-Photos-v${VERSION}-server.tar.gz"
cd "Lumilio-Photos-v${VERSION}-server"
mkdir -p ./lumilio/media ./lumilio/app-state
docker compose up -d --wait
```

Open `http://<Linux-host-IP>:6680`. No domain, HTTPS or hand-written TOML is
needed. Media and application state default to `./lumilio/media` and
`./lumilio/app-state`; set `LUMILIO_STORAGE` and `LUMILIO_STATE` for other
paths. The Compose file uses long bind-mount syntax with
`create_host_path: false`, so custom directories must exist and a mistyped
path fails instead of silently creating an empty directory.

For HTTPS at a domain, start the same Compose file with its `caddy` profile:

```bash
LUMILIO_CONFIG=/app/config/docker-caddy.toml LUMILIO_DOMAIN=photos.example.com \
  docker compose --profile caddy up -d --wait
```

The [installation guide](site/docs/en/user-manual/introduction/installation.md)
covers persistent paths and the HTTPS options.

## Contributing

Development setup, generated files, tests, and commit conventions live
in [CONTRIBUTING.md](CONTRIBUTING.md).

## Optional AI with Lumen

Image Semantic Analysis, Person Recognition, OCR Text Recognition,
BioCLIP Species Recognition, and
classification are provided by a separate
[Lumi](https://github.com/EdwinZhanCN/lumi) inference node. They are
opt-in and are not required for importing, browsing, or organizing media.

`docker compose --profile ml up -d` runs Lumi beside the server; another
computer can run Lumi from its install script or `lumi.compose.yml`, and
Lumilio Photos discovers it over mDNS. See
[Lumen Intelligence](site/docs/en/user-manual/features/lumen-intelligence.md)
for setup details.

## Documentation

- [User installation guide](site/docs/en/user-manual/introduction/installation.md)
- [User manual](site/docs/en/user-manual/features/index.md)
- [Contributing](CONTRIBUTING.md)
- [Engineering guide](AGENTS.md)

## License

Lumilio Photos is licensed under the [GNU General Public License v3.0](LICENSE).
