#!/bin/bash
# Convert the transparent master to Apple's iconset sizes.
set -euo pipefail
cd "$(dirname "$0")/.."
assets=packaging/macos
src="$assets/ProxyKey.png"
out=${1:-"$assets/Proxy.icns"}
stage=$(mktemp -d)
trap 'rm -rf -- "$stage"' EXIT
setdir="$stage/Proxy.iconset"
mkdir "$setdir"
for edge in 16 32 128 256 512; do
    for scale in 1 2; do
        suffix=""
        if [[ $scale == 2 ]]; then suffix=@2x; fi
        pixels=$((edge * scale))
        sips -z "$pixels" "$pixels" "$src" --out "$setdir/icon_${edge}x${edge}${suffix}.png" >/dev/null
    done
done
iconutil --convert icns --output "$out" "$setdir"
