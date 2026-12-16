#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
# Use the existing Lumilio Go builder for native dependencies and Go caches.
# Mount the current sources over the image's checkout.
exec podman run --rm -i --network host --security-opt label=disable \
  -v "$PWD/../../server:/app/server:ro" \
  -v "$PWD/probe:/app/server/routerprobe:ro" \
  -v "$PWD/.nsh/out/Router probe:/bundle:ro" \
  -e GOMAXPROCS=2 --entrypoint go "${LUMILIO_GO_BUILDER:?}" \
  run -tags=sqlite_fts5 ./routerprobe /bundle
