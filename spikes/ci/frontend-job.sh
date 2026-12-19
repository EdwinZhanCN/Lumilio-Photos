#!/usr/bin/env bash
# Dry run of .github/workflows/ci.yml's `frontend` job in a clean Node 24
# container: the pinned nsh download and digest check, the web component,
# then the Task targets (web-engine tests run natively, not here).
set -euo pipefail
repo="$(cd "$(dirname "$0")/../.." && pwd)"
exec podman run --rm -i --security-opt label=disable -v "$repo:/src:ro" \
  docker.io/library/node:24.16.0-trixie-slim bash -s <<'IN'
set -euo pipefail
start=$(date +%s); stamp() { echo "== $1 at $(( $(date +%s) - start ))s"; }
apt-get update -qq && DEBIAN_FRONTEND=noninteractive apt-get install -y -qq --no-install-recommends ca-certificates curl clang llvm build-essential >/dev/null
# The runner image has rustup; the container installs it (ci.yml's Rust step).
curl -sSf https://sh.rustup.rs | sh -s -- -y -q --profile minimal --default-toolchain stable --target wasm32-unknown-unknown
. "$HOME/.cargo/env"
curl -fsSL https://github.com/go-task/task/releases/download/v3.52.0/task_linux_amd64.tar.gz | tar -xz -C /usr/local/bin task
corepack enable pnpm >/dev/null 2>&1 || npm i -g pnpm >/dev/null
NSH_VERSION=v0.9.0
NSH_SHA256=d6fd87bed647299bafbe81da9b1f5d65a035e4c8af420a237c285cbd632cd200
curl -fsSL -o nsh.tar.gz "https://github.com/longbridge/nsh/releases/download/${NSH_VERSION}/nsh-linux-x86_64.tar.gz"
echo "${NSH_SHA256}  nsh.tar.gz" | sha256sum -c -
mkdir -p ~/.local/share/nsh-cli && tar -xzf nsh.tar.gz -C ~/.local/share/nsh-cli && rm nsh.tar.gz
export PATH="$HOME/.local/share/nsh-cli/nsh/bin:$PATH"
nsh component add web
stamp "toolchain"
mkdir -p /work && cd /src && tar --exclude=node_modules --exclude=.nsh --exclude=target -cf - frontend web/src/locales web/src/app/router/routes.tsx web/src/lib/http-commons/schema.d.ts web/src/lib/http-commons/problemRecovery.ts web/src/wasm/blake3 taskfile.yml server/taskfile.yml web/taskfile.yml desktop/taskfile.yml site/taskfile.yml | tar -xf - -C /work
cd /work
task frontend:install:ci
task frontend:check
task frontend:test
task frontend:package
stamp "frontend job"
IN
