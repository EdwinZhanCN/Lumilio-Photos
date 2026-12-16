# Frontend Phase 0 probes

Use nsh 0.9.0 with its web component, Rust with wasm32-unknown-unknown,
and Node. Run these commands from the repository root on the worker.
Install browser tools once in the probe directory.

```sh
(cd spikes/nsh && npm install --no-package-lock && npx playwright install chromium)
export CHROME_PATH="$(cd spikes/nsh && node -p 'require("playwright").chromium.executablePath()')"
```

## Router

```sh
(
  cd spikes/router
  nsh check && nsh test && nsh test --target web --browser "$CHROME_PATH" &&
    nsh package --target web
)
(cd spikes/nsh && node history.mjs)
```

Set `LUMILIO_GO_BUILDER` to a local Lumilio Go builder image with the
native dependencies and Go caches. On Radxa the existing image is
`20c6e29f1267`. The rootless Podman process mounts the current Server
and the packaged router read-only. It binds an ephemeral loopback port
using Go's test server. Closing the driver's input pipe stops the server.
The browser script derives its route cases independently from the frozen
router. The UI renders route labels and a real asset information dialog.

## Session

```sh
(cd spikes/session && nsh check && nsh test && nsh package --target web)
(cd spikes/nsh && node session.mjs && node session.mjs --control)
```

The driver runs the frozen Server image (`LUMILIO_SERVER_IMAGE`, default
`localhost/lumilio-photos-demo:44d47d07`) under rootless Podman on a loopback
port. It mounts the packaged probe as `web_root` and keeps state in a
throwaway volume. Its manifest shortens the access token to 8 s and the media
token to 20 s. It seeds an admin, a primary repository and one JPEG
through the HTTP API. `--control` disables the cross-tab lock and only reports.

## Login spec and cold start

```sh
(cd spikes/shell && npm install --no-package-lock && nsh check && nsh package --target web)
(cd spikes/nsh && npx playwright test -c e2e.config.mjs && node coldstart.mjs)
```

`e2e/specs/login.spec.ts` and `e2e/pages/login.page.ts` are byte-identical
copies of the frozen `web/e2e` files. The fixture is replaced by one admin
that the global setup seeds through the HTTP API. `coldstart.mjs` compares
the image's own `web/` build with the shell. Each sample uses a fresh
context on loopback, then on an emulated 10 Mbit/s, 40 ms link, then on the
same link behind a gzip proxy.

The frontend package runs the same spec through a ported page object that
finds fields by role (plan, "E2E parity rules"):

```sh
(cd frontend && task package)
(cd spikes/nsh && E2E_DIR=./e2e-ported/specs PROBE_BUNDLE="../../frontend/.nsh/out/Lumilio Photos" npx playwright test -c e2e.config.mjs)
```

`e2e-mfa/specs/mfa-signout.spec.ts` (`E2E_DIR=./e2e-mfa/specs`, same command)
turns on TOTP for the seeded admin, signs in through the MFA step, and signs
out from the account menu.

`e2e-lang/specs/language-settings.spec.ts` covers the settings half of the
frozen `language-switch` spec, with its helpers copied unchanged.

`e2e-boot/specs/auth-totp-bootstrap.spec.ts` is the frozen first-run spec,
with field locators by role and the final `localStorage` check replaced. It
needs an uninitialized Server: `PROBE_FRESH=1 E2E_DIR=./e2e-boot/specs …`.

`e2e-session/specs/` holds the browser-logout and exhausted-session tests of
`auth-session.spec.ts`. `e2e-wall/specs/assets-wall.spec.ts` uploads photos and
checks the wall and the viewer. `e2e-trash/specs/trash.spec.ts` is the frozen
Trash spec; it checks files with `podman exec` in the probe's container
(`PROBE_CONTAINER`, set by `e2e/setup.mjs`). `e2e-upload`, `e2e-scan`,
`e2e-storage`, `e2e-backup` and `e2e-recovery` are the frozen Phase 4 specs;
the recovery port's reinstall test recreates the container with the setup's
run command (`PROBE_RUN_ARGS`). `e2e-passkey/specs/passkey-sign-in.spec.ts` is new: it
enrols a passkey in first-run setup and signs in with it, with Chromium's
virtual authenticator (`PROBE_FRESH=1`).

## Viewer

```sh
(cd spikes/viewer && nsh check && nsh package --target web)
(cd spikes/nsh && node viewer.mjs && node touch.mjs)
```

`viewer.mjs` writes five 4000×3000 PNGs into the package's `img/` and serves
it on loopback. It checks key, wheel and touch paging, Ctrl+wheel and pinch
zoom, stripe sharpness at about 5×, prefetch and both dismiss gestures.
`touch.mjs` compares zoomable pages with plain ones (`?plain=1`) under raw
CDP touch events.

## Shared element

```sh
(cd spikes/shared && nsh check && nsh package --target web)
(cd spikes/nsh && node shared.mjs)
```

Run `viewer.mjs` first: `shared.mjs` copies its images. The driver samples
the overlay's and the tile's frames on every animation frame on open and on
close. It runs for `?mode=bounds` and the default `sharedElement`, unscrolled
and with the tile clipped.

## Places

```sh
(cd spikes/places && node gen.mjs)   # where web/node_modules exists
(cd spikes/places && nsh check && nsh package --target web)
(cd spikes/nsh && node places.mjs)
```

`gen.mjs` inlines the frozen `web/`'s Leaflet, its CSS and Supercluster into
`map-html.ts`, which is committed. The driver serves the package through the
frozen Server image, so its COOP/COEP headers apply. It needs internet
access for OSM tiles.

## Media

```sh
(cd spikes/media && nsh check && nsh package --target web)
(cd spikes/nsh && node media.mjs)
```

The driver uses ffmpeg (VP9, Opus) to build a 30-minute 2.2 GB WebM
(`MINUTES`) and three tones under `~/.cache/lumilio-s11`, once. It serves
them with HTTP Range next to the package.

## Agent transcript

```sh
(cd spikes/agent && nsh check && nsh package --target web)
(cd spikes/nsh && node agent.mjs && node agent.mjs --warm)
```

This streams a long markdown reply into `TextView` and samples frames and
long tasks. It checks the cards from the `[[asset:…]]` extension, then feeds
CDP IME composition to `RichEditor` and to a multiline `Input`. `--warm`
renders a hidden formula and code block first.

## Studio develop

```sh
(cd spikes/studio && node gen.mjs)   # regenerates develop-wgsl.ts from web/
(cd spikes/studio && nsh check && nsh package --target web)
(cd spikes/nsh && node studio.mjs && node studio-webgl.mjs)
```

`studio.mjs` checks the `ShaderEffect` preview pixel by pixel against
`develop-cpu.mjs`, a CPU port of the frozen develop maths, for three
settings. It also times a slider drag with the develop shader and with a
one-sample shader. `studio-webgl.mjs` times the frozen GLSL develop shader in
raw WebGL2 on the same browser.

## Split bundles

```sh
(cd spikes/nsh && node split.mjs "split=../agent/.nsh/out/Agent,,10000" "warm=../agent/.nsh/out/Agent,?prefetch=1,10000")
(cd spikes/nsh && OPEN="Open studio" READY="^Studio " node split.mjs "split=../studio/.nsh/out/Studio,?prefetch=1,10000")
```

The agent and Studio spikes load their screens with `import()`. With
`?prefetch=1` they mount a hidden `Warm` view a second after the first
screen. Each argument is `label=dir[,query[,idle ms]]`. Each sample is a
fresh context on an emulated 10 Mbit/s, 40 ms link. It reports the first
screen, the first open after the idle time, and the bytes before the first
screen. `DEBUG=1` prints the request timeline.

## Passkeys

```sh
(cd spikes/passkeys && nsh check && nsh package --target web)
(cd spikes/nsh && node passkeys.mjs)
```

The fixture uses a Chromium virtual authenticator in a fresh browser
context. The page creates a credential and requests an assertion. It checks
the client challenge and origin. The probe tests activation and host
transport only. Server verification and session creation belong to the
real sign-in flow.

## Grid

```sh
(
  cd spikes/nsh
  cargo test --release --manifest-path crates/timeline-core/Cargo.toml
  nsh check && nsh test --trace && nsh test --target web --browser "$CHROME_PATH"
  nsh package --target web && node browser.mjs ".nsh/out/Timeline probe"
)
```

`FLINGS=5` repeats the fling and samples frames and DOM nodes after each.
`grid-web.mjs` measures the frozen `web/` grid the same way. It runs the
image's own `web/` build behind the real Server, and fakes only
`POST /api/v1/assets/list`, `POST /api/v1/assets/timeline` and thumbnails
for the same 100,000 synthetic photos.

```sh
(cd spikes/nsh && FLINGS=5 node grid-web.mjs)
```

The synthetic grid isolates the list and its Rust model. Its numbered
tiles do not measure media decoding. Record performance only on an idle
worker, including the reference run on the same seed.

## Upload

```sh
bash spikes/upload/package.sh
(cd spikes/nsh && node upload.mjs --smoke && node upload.mjs)
```

The worker uses the checked-in BLAKE3 web bundle and the frozen 5 MiB
fallback chunk size. The loopback receiver hashes each request stream,
checks offsets and rejects digest mismatches. The full case uses a sparse
5,000,000,000-byte file with a nonzero tail plus a 2,000-file directory.
Both directory paths must produce the same unique digest set. The browser
samples the page heap and backing storage through CDP. Those samples exclude
the worker and do not alone prove a process-wide memory bound.

## Styling facts

```sh
(cd spikes/styling && nsh check && nsh test && nsh package --target web)
```

The test prints `FACT` lines. Unknown-class warnings come from `nsh test`
and `nsh package`, not `nsh check`.

## Ubuntu 24.04 build

```sh
bash spikes/ci/ubuntu-24.04.sh ~/.local/share/lumilio-nsh/cli.tgz
```

This builds the mixed grid probe in a clean `ubuntu:24.04` container. It uses
the system clang that GitHub's image also ships and no Zig override. It
needs network access for apt, rustup, the web component and crates.

## Icon tint

```sh
(cd frontend/packages/ui/gallery && nsh package --target web)
(cd spikes/nsh && node icons.mjs)
```

This screenshots the packaged `lumilio-ui` gallery's icon row in light and
dark and checks that the icons draw in `text-primary`.

## Frontend host

```sh
node frontend/scripts/build-host.mjs
(cd spikes/nsh && node host.mjs)
```

This loads the built `frontend/host/host.js` in Chromium with a stand-in
player and checks every host function against a loopback sink and Node's
BLAKE3: locks, picking, hashing, chunked upload with progress and abort,
folder drop, download, and WebAuthn on a virtual authenticator.

## Frontend CI job

```sh
bash spikes/ci/frontend-job.sh
```

This dry-runs the `frontend` job of `.github/workflows/ci.yml` in a clean
Node 24 container: the pinned nsh download and digest check, the web
component, then `frontend:install:ci`, `check`, `test` and `package`.

## Worker without clang

On Radxa the mixed build reached zstd-sys and needed a C compiler for
wasm32. Zig 0.14.1 in an isolated Python environment supplied it. Export
these overrides only for the bare WebAssembly target.

```sh
compiler="$HOME/.local/share/lumilio-nsh/compiler"
python3 -m venv "$compiler"
uv pip install --python "$compiler/bin/python" ziglang==0.14.1
export ZIG="$("$compiler/bin/python" -c 'import pathlib,ziglang; print(pathlib.Path(ziglang.__file__).parent / "zig")')"
export CC_wasm32_unknown_unknown="$PWD/spikes/wasm-clang"
export AR_wasm32_unknown_unknown="$ZIG ar"
```
