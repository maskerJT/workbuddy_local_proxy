#!/bin/sh
# Run from a checkout on macOS or Linux. Requires Go, zip and shasum/sha256sum.
set -eu
export TZ=UTC LC_ALL=C
umask 022
case "${1-}" in
    "") pin=no ;;
    --pin-installer) pin=yes ;;
    *) echo "Usage: $0 [--pin-installer]" >&2; exit 2 ;;
esac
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
    CGO_ENABLED=0 GOOS=windows GOARCH=$arch go build -trimpath -buildvcs=false \
        -ldflags="-s -w -H=windowsgui -X main.desktopBuild=1" -o "$stage/WorkBuddy Proxy.exe" .
    label=$arch
    if [ "$arch" = amd64 ]; then label=x64; fi
    cp "$stage/WorkBuddy Proxy.exe" "dist/WorkBuddy-Proxy-$label.exe"
    # Keep ZIP metadata stable across consecutive builds of the same tree.
    touch -t 200001010000 "$stage/"*
    zip -j -X -q "$stage/$name-windows-$arch.zip" "$stage/WorkBuddy Proxy.exe" "$stage/$name.exe" "$stage/"*.cmd "$stage/START-HERE.txt" "$stage/LICENSE"
    mv "$stage/$name-windows-$arch.zip" dist/
done
cd dist
set -- "$name-windows-amd64.zip" "$name-windows-arm64.zip" WorkBuddy-Proxy-x64.exe WorkBuddy-Proxy-arm64.exe
if command -v sha256sum >/dev/null; then
    sha256sum "$@" > SHA256SUMS.txt
else
    shasum -a 256 "$@" > SHA256SUMS.txt
fi
cat SHA256SUMS.txt
if [ "$pin" = yes ]; then
    cd ..
    version=$(awk '/^const Version = / {gsub(/"/, "", $4); print $4}' internal/buildinfo/version.go)
    [ -n "$version" ]
    # Only the release maintainer opts into updating the installer.
    awk -v tag="$version" -v amd="$(awk 'NR==1 {print $1}' dist/SHA256SUMS.txt)" \
        -v arm="$(awk 'NR==2 {print $1}' dist/SHA256SUMS.txt)" '
        /[$]tag = / { $0=sprintf("    $tag = %c%s%c",39,tag,39); tags++ }
        /^        amd64 = / { $0=sprintf("        amd64 = %c%s%c",39,amd,39); a++ }
        /^        arm64 = / { $0=sprintf("        arm64 = %c%s%c",39,arm,39); b++ }
        {print}
        END {if (tags!=1 || a!=1 || b!=1 || length(arm)!=64 || length(amd)!=64) exit 1}
    ' install.ps1 > "$stage/install.ps1"
    mv "$stage/install.ps1" install.ps1
fi
