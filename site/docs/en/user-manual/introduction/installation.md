# Installation

If every administrator is locked out after installation, follow [Recover administrator access](./break-glass.md) instead of editing the database.

Lumilio Photos is local-first: your photos, videos, and database live on your
own machine. Pick the install path that matches where you want it to run:

| Where it runs | Method |
|---|---|
| A Mac (Apple Silicon) | [macOS app](#macos-apple-silicon) — menu-bar app, everything bundled |
| A Windows 10/11 PC (x64) | [Windows installer](#windows) — per-user setup, everything bundled |
| A Linux server or NAS | [Docker Compose](#docker-linux-server-nas) |

The desktop apps use an embedded machine-local SQLite catalog and bundle their
media tools, so there is no database service to install. All downloads are on the
[GitHub Releases page](https://github.com/EdwinZhanCN/Lumilio-Photos/releases).

## macOS (Apple Silicon)

1. Download the `.dmg` from the latest release, open it, and drag
   **Lumilio Photos** into **Applications**.
2. Verify the download first: run `shasum -a 256 Lumilio-Photos-<version>-macos-arm64.dmg`
   and compare the output with the SHA-256 checksum published on the release page.
   If they do not match, stop, delete the file, and download again from the official release.
3. Launch it. The app is not notarized yet, so macOS shows a Gatekeeper prompt
   the first time: open **System Settings → Privacy & Security** and click
   **Open Anyway** (once). Only do this for the single downloaded file that came
   from the project's GitHub Releases and matched the checksum — do not lower
   your system-wide security settings.
4. Lumilio Photos lives in the **menu bar** (no Dock icon). On first run a
   setup window shows the machine-local default media location, download
   region, and open-source terms. External Storage Locations can be authorized
   later in the Desktop Control Panel; the database and credentials remain on
   the local disk.
5. The app initializes its private database, then opens your default browser at
   `http://localhost:6680`.
6. In the browser, the first-run wizard creates your **admin account**
   (password now; adding an authenticator app, passkey, and recovery codes is
   offered right after and can be skipped).

::: tip Updates
`v26.1.0-rc.1` has no in-app update: **Settings → Updates** reports that no
signed update provider is configured in this build. To update, download the
new `.dmg` from the Releases page, verify it, and replace the app in
Applications; your Repositories and database are untouched (see
[Upgrade](./upgrade)).
:::

App data (database, secrets, logs) lives under
`~/Library/Application Support/Lumilio Photos/`. To uninstall, quit from the
menu bar, delete the app, and delete that folder if you also want the data gone
(your Repository storage is separate and is never deleted).

## Windows

1. Download `Lumilio-Photos-<version>-windows-amd64-setup.exe` from the latest
   release. Verify it first with
   `Get-FileHash -Algorithm SHA256 .\Lumilio-Photos-<version>-windows-amd64-setup.exe`
   and compare the output with the SHA-256 checksum on the release page; if they
   do not match, delete the file and download again from the official release.
   SmartScreen may warn about an unknown publisher — confirm the file is from
   the project's GitHub Releases and matched the checksum, then choose
   **More info → Run anyway**. Only do this for the single verified file, and do
   not lower system-wide security settings.
2. The installer is **per-user** (no administrator prompt), creates Start Menu
   shortcuts, and installs the Microsoft Edge WebView2 runtime automatically if
   it is missing (needed by the first-run setup window).
3. Launch **Lumilio Photos** from the Start Menu. It runs in the **system
   tray** and shows the same first-run setup window as macOS: review the local
   default location, accept the terms, and the browser opens at
   `http://localhost:6680` for the admin-account wizard.

Uninstall from **Settings → Apps & features**; the uninstaller stops the app
and its database, and can optionally remove the app data.

::: tip Updates
`v26.1.0-rc.1` has no in-app update: **Settings → Updates** reports that no
signed update provider is configured in this build. To update, download the
new `setup.exe` from the Releases page, verify it, and run it over the
existing install; your Repositories and database are untouched (see
[Upgrade](./upgrade)).
:::

## Desktop network access

The Desktop Control Panel offers two network modes:

- **Local only** is the default. Lumilio listens on loopback and opens
  `http://localhost:6680`. Use this unless another device needs access.
- **LAN HTTP** listens on the local network. It is intended only for a trusted
  home LAN and requires acknowledging that traffic from other devices is
  unencrypted. Passkeys remain available from localhost but not a remote HTTP
  address. Your firewall may also require an inbound rule.

Domain, certificate, and reverse-proxy configuration remains outside the
Desktop Control Panel. Lumilio derives the browser and passkey identity from
the address currently used.

## Docker (Linux server / NAS)

Requires Docker Engine with Compose 2.23.1 or newer on Linux. Download the
Server bundle and `SHA256SUMS.txt` from the same GitHub Release, verify the
archive, and start its digest-pinned host-network deployment:

```bash
sha256sum --check SHA256SUMS.txt --ignore-missing
VERSION=release-version
tar -xzf "Lumilio-Photos-v${VERSION}-server.tar.gz"
cd "Lumilio-Photos-v${VERSION}-server"
mkdir -p ./lumilio/media ./lumilio/app-state
docker compose up -d --wait
```

Open `http://<Linux-host-IP>:6680`. No domain, HTTPS URL, or hand-written TOML
is required. The bundle's `.env` pins `LUMILIO_IMAGE` by OCI digest and keeps
media and application state at `./lumilio/media` and `./lumilio/app-state` by
default. Edit `LUMILIO_STORAGE` and `LUMILIO_STATE` before startup to use other
host paths; retain the previous bundle and database snapshot for rollback.

The default Compose uses host networking so mDNS discovery of Lumi nodes
works on the LAN. It does not need a `ports` mapping.

Remote HTTP is unencrypted and cannot use passkeys. For HTTPS at a public
domain, start the same Compose file with its `caddy` profile and the
docker-caddy manifest:

```bash
LUMILIO_CONFIG=/app/config/docker-caddy.toml LUMILIO_DOMAIN=photos.example.com \
  docker compose --profile caddy up -d --wait
```

Caddy then owns host ports 80 and 443 and obtains the certificate, and
Lumilio listens on `127.0.0.1:6680` only. An existing reverse proxy can
forward to port 6680 instead; it must remove any `Forwarded` header the
client sent.

::: warning Back up through Lumilio
While Lumilio is running, do not copy or open `library.sqlite3`, `-wal`, or
`-shm` with a host SQLite tool. Crossing the container mount boundary can
violate WAL locking. Use the snapshot and download actions under
**Settings → Server**, and back up the media directory separately. Removing
and recreating the application container is safe when both host mounts are
retained.
:::

## Optional: AI features

Image Semantic Analysis, Person Recognition, OCR Text Recognition, and BioCLIP
Species Recognition are optional and provided by
[Lumi](https://github.com/EdwinZhanCN/lumi), the Lumen Intelligence node.
Nothing is downloaded until you enable it.

- **Desktop (same machine):** **Settings… → Lumen Intelligence**, choose the
  capabilities and runtime, then **Install**. Desktop downloads the Lumi
  release it was built for, verifies it, and manages it for you; the first
  start also downloads the models (under 1 GB for the default three
  capabilities).
- **Another machine:** install Lumi there with
  `curl -fsSL https://lumi.lumilio.org/install.sh | sh` (Windows:
  `irm https://lumi.lumilio.org/install.ps1 | iex`) and run `lumi`. It
  announces itself over LAN mDNS.
- **Linux server or NAS:** start the Server with `docker compose --profile ml
  up -d` to run Lumi beside it, or run `lumi.compose.yml` on another Linux
  machine. The [Lumen Intelligence guide](../features/lumen-intelligence)
  generates the settings for a GPU. Lumilio Photos discovers the node
  automatically; no server manifest edit or static address is required.
