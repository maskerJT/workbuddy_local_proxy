#!/bin/sh
# Run from a checkout on macOS or Linux. Requires Go, zip and shasum/sha256sum.
set -eu
cd "$(dirname "$0")/.."
mkdir -p dist
stage=$(mktemp -d)
trap 'rm -rf "$stage"' EXIT
name=workbuddy-local-proxy
cp LICENSE "$stage/"
# BOM + CRLF for Windows text editors.
printf '\357\273\277' > "$stage/START-HERE.txt"
awk '{printf "%s\r\n", $0}' START-HERE.txt >> "$stage/START-HERE.txt"
for script in Start-with-proxy.cmd Setup-Images.cmd Remove-Images-Key.cmd; do
    awk '{printf "%s\r\n", $0}' "$script" > "$stage/$script"
done
for arch in amd64 arm64; do
    CGO_ENABLED=0 GOOS=windows GOARCH=$arch go build -trimpath -buildvcs=false \
        -ldflags="-s -w" -o "$stage/$name.exe" .
    zip -j -X -q "$stage/$name-windows-$arch.zip" "$stage/$name.exe" "$stage/"*.cmd "$stage/START-HERE.txt" "$stage/LICENSE"
    mv "$stage/$name-windows-$arch.zip" dist/
done
cd dist
set -- "$name-windows-amd64.zip" "$name-windows-arm64.zip"
if command -v sha256sum >/dev/null; then
    sha256sum "$@" > SHA256SUMS.txt
else
    shasum -a 256 "$@" > SHA256SUMS.txt
fi
cat SHA256SUMS.txt
