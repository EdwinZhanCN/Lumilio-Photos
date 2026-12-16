#!/usr/bin/env bash
# Unpacks nsh-testing 0.9.0 from crates.io (digest pinned) into
# target/vendor and applies longbridge/nsh#5115: Screen::chain builds for
# wasm32. See .cargo/config.toml.
set -euo pipefail
cd "$(dirname "$0")/.."
dest=target/vendor/nsh-testing-0.9.0
[ -f "$dest/.patched" ] && exit 0
sha=e834d0eda17583fe27dbd4aaee162104a3d513beb5887507eb2621645d5fcf1a
mkdir -p target/vendor
tmp=$(mktemp)
trap 'rm -f "$tmp"' EXIT
curl -fsSL -o "$tmp" https://static.crates.io/crates/nsh-testing/nsh-testing-0.9.0.crate
echo "$sha  $tmp" | sha256sum -c - >/dev/null
rm -rf "$dest"
tar -xzf "$tmp" -C target/vendor
file="$dest/src/screen.rs"
before=$(grep -c 'pub(crate) fn chain(' "$file")
perl -0pi -e 's/    #\[cfg\(not\(target_arch = "wasm32"\)\)\]\n(    pub\(crate\) fn chain\()/$1/' "$file"
[ "$before" = 1 ] && ! grep -B1 'pub(crate) fn chain(' "$file" | grep -q wasm32 || { echo "nsh-testing patch did not apply" >&2; exit 1; }
touch "$dest/.patched"
