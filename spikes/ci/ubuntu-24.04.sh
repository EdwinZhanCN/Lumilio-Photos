#!/usr/bin/env bash
# S14 CI viability: the mixed grid probe on a clean ubuntu:24.04 with the
# system clang (as GitHub's ubuntu-24.04 image ships), no Zig override.
# zstd-sys needs llvm-ar for wasm32; clang alone does not provide it.
# Usage: spikes/ci/ubuntu-24.04.sh /path/to/nsh-v0.9.0-linux-x86_64.tgz
set -euo pipefail
cli="$(realpath "${1:?release tarball}")"
repo="$(cd "$(dirname "$0")/../.." && pwd)"
exec podman run --rm -i --security-opt label=disable \
  -v "$repo/spikes:/src:ro" -v "$cli:/cli.tgz:ro" \
  docker.io/library/ubuntu:24.04 bash -s <<'IN'
set -euo pipefail
export DEBIAN_FRONTEND=noninteractive
stamp() { echo "== $1 at $(( $(date +%s) - start ))s"; }
start=$(date +%s)
apt-get update -qq
apt-get install -y -qq --no-install-recommends ca-certificates curl clang llvm lld build-essential pkg-config git >/dev/null
command -v llvm-ar
clang --version | head -1
stamp "apt"
curl -sSf https://sh.rustup.rs | sh -s -- -y -q --profile minimal --default-toolchain stable --target wasm32-unknown-unknown
. "$HOME/.cargo/env"
rustc --version
stamp "rustup"
mkdir -p /opt && tar -xzf /cli.tgz -C /opt
export PATH="/opt/nsh/bin:$PATH"
nsh --version
nsh component add web
stamp "nsh and web component"
mkdir -p /work && cd /src/nsh && tar --exclude=node_modules --exclude=.nsh --exclude=target -cf - . | tar -xf - -C /work
cd /work
nsh check
stamp "nsh check (cold cargo)"
nsh package --target web
stamp "nsh package --target web"
ls -la ".nsh/out/Timeline probe" | head -5
IN
