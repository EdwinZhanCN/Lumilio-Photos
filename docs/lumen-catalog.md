# Pinned Lumi release (`lumen.lock.json`)

Photos embeds one immutable [Lumi](https://github.com/EdwinZhanCN/lumi)
release. Desktop installs and supervises it, and the Docker deployment runs
the same release's container image. Lumi owns its product model: the
capability catalog, model revisions, and the derived `lumid.toml`.

## Owned files

- `lumen.lock.json` — schema version 3. `release` is the selected Lumi tag;
  every other field is derived: the tag's commit (`revision`), the hash of the
  release's `SHA256SUMS`, the image `ghcr.io/edwinzhancn/lumi:<version>@sha256:…`,
  the hash of the generated catalog, and the hash of Lumi's
  `proto/lumi/control/v2/control.proto` at the revision.
- `desktop/internal/lumen/release_catalog.go` — generated; the archive name,
  URL, and SHA-256 for each Desktop platform (`darwin/arm64`,
  `windows/amd64`, `windows/arm64`).
- The `image:` lines of `deploy/compose/compose.yml` and
  `deploy/compose/lumi.compose.yml` — rewritten to the locked image.

Desktop speaks Lumi's control API through the Lumen SDK's generated
`proto/lumi/control/v2` package; Photos vendors no proto.

## Deterministic and remote commands

```sh
task lumen:check                  # offline, every PR
task lumen:verify                 # prove the current pin against GitHub
task lumen:sync                   # reconcile derived fields for the current release
task lumen:sync RELEASE=vX.Y.Z    # select and reconcile a new Lumi release
```

`lumen:check` validates the lock, the catalog hash and its release, and that
both compose files run exactly the locked image whose tag is the release. It
needs no network.

`lumen:verify` and `lumen:sync` prove against GitHub and GHCR:

1. `SHA256SUMS` of the release lists an archive for every Desktop platform;
2. the tag resolves to a commit;
3. Lumi's `control.proto` at that commit declares the same services,
   messages, fields, and enums as the SDK's generated `controlv2` that Desktop
   compiles against;
4. the image tag resolves to a manifest digest.

`sync` writes the lock, the catalog, and the compose images only after every
check passes.

## Runtime ownership

Desktop persists its setup: capabilities, SigLIP model, BioCLIP dataset,
runtime, and model-cache directory. Before every start it applies the setup
with the installed `lumi apply --no-start`, so Lumi alone derives
`lumid.toml`; the managed node serves `127.0.0.1:50051` with discovery off.
Desktop's supervisor runs `lumid`, reads readiness and status from
`WatchStatus`, and stops it with `Shutdown` and the `lumid.token` bearer
before it kills.

## Upgrade order

1. Publish the Lumi release (archives, `SHA256SUMS`, and the image).
2. If its control API changed, release the Lumen SDK with the regenerated
   `controlv2` and bump it in Photos first; `sync` refuses a proto the SDK
   does not match.
3. `task lumen:sync RELEASE=<tag>`, then commit the lock, the catalog, and the
   compose files together.
