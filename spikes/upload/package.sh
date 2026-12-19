#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
nsh check
nsh package --target web
cp upload-worker.js ../../web/src/wasm/blake3/blake3_wasm{.js,_bg.wasm} .nsh/out/Upload/
