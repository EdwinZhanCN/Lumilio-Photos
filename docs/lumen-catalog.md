# Pinned Lumi release (`lumen.lock.json`)

The Docker deployment runs one immutable [Lumi](https://github.com/EdwinZhanCN/lumi)
release's container image, for the `ml` profile of `deploy/compose/compose.yml`
and for `deploy/compose/lumi.compose.yml`. Lumi owns its product model: the
capability catalog, model revisions and its own configuration. The server
reaches Lumi nodes through the Lumen SDK's Home Native client and finds them
with mDNS.

## Owned files

- `lumen.lock.json` (schemaVersion 4). `release` is the selected Lumi tag;
  `revision` (the tag's commit) and `image`
  (`ghcr.io/edwinzhancn/lumi:<version>@sha256:…`) are derived from it.
- The Lumi `image:` lines of `deploy/compose/compose.yml` and
  `deploy/compose/lumi.compose.yml`, rewritten to the locked image.

## Commands

```sh
task lumen:check                  # offline, every pull request
task lumen:verify                 # prove the current pin against GitHub and GHCR
task lumen:sync                   # reconcile the derived fields for the current release
task lumen:sync RELEASE=vX.Y.Z    # select and reconcile a new Lumi release
```

`lumen:check` validates the lock and that both compose files run exactly the
locked image, whose tag is the release. It needs no network.

`lumen:verify` and `lumen:sync` resolve the tag to its commit and the image
tag to its manifest digest. `sync` writes the lock and the compose files only
after both resolve. The tool is `tools/lumenlock`.

## Upgrade order

1. Publish the Lumi release and its image.
2. If its Home Native contract changed, release the Lumen SDK and bump it in
   `server/go.mod` first.
3. `task lumen:sync RELEASE=<tag>`, then commit the lock and the compose files
   together.
