#!/bin/bash
# Build only from the same named inputs shipped with the application.
set -euo pipefail
umask 022
export TZ=UTC LC_ALL=C COPYFILE_DISABLE=1
export CGO_ENABLED=1 GOOS=darwin GOWORK=off GOFLAGS=-mod=readonly MACOSX_DEPLOYMENT_TARGET=13.0
# Include the deployment target in the Go cache key, including runtime/cgo.
export CGO_CFLAGS="-O2 -g -mmacosx-version-min=$MACOSX_DEPLOYMENT_TARGET"
export CGO_LDFLAGS="$CGO_CFLAGS"
unset ZIP ZIPOPT TAR_OPTIONS GZIP CDPATH

die() { echo "$*" >&2; exit 1; }
[[ $(uname -s) == Darwin ]] || die "请在 macOS 上构建。"
[[ $# -le 1 ]] || die "用法：$0 [输出目录]"
root=$(cd -P "$(dirname "$0")/.." && pwd)
out=${1:-"$root/dist/macos"}
mkdir -p -- "$out"
out=$(cd -P -- "$out" && pwd)
cd "$root"

case "$(go env GOARCH)" in
    arm64) arch=arm64 ;;
    amd64) arch=x64 ;;
    *) die "仅支持 arm64 和 amd64。" ;;
esac
app="WorkBuddy Proxy.app"
zip="WorkBuddy-Proxy-macOS-$arch.zip"
outputs=("$app" "$zip" SHA256SUMS.txt)
for name in "${outputs[@]}"; do
    [[ ! -e "$out/$name" && ! -L "$out/$name" ]] || die "拒绝覆盖 $out/$name，请指定新的输出目录。"
done

# Never archive a working directory, a user's settings, or unlisted source.
inputs=(
    LICENSE go.mod go.sum scripts/build-macos.sh scripts/build-macos-icon.sh
    packaging/macos/{Info.plist,Proxy.icns,ProxyKey.png,README.md,Go-LICENSE}
    app_darwin.go macstate_darwin.go macstate_darwin_test.go native_darwin.m controls_darwin.h
    dashboard.go dashboard_layout.go dashboard_test.go
    sources.go sources_darwin.go sources_darwin.m sources_darwin_test.go
    cli.go desktop_other.go desktop_workbuddy_other.go main.go providers.go proxy_port.go server.go
    cli_test.go mcp_mac_darwin_test.go outbound_test.go providers_test.go
    internal/bridge/{bridge,bridge_darwin,bridge_test}.go
    internal/buildinfo/version.go
    internal/chat/index.html
    internal/chat/{diagnose,gemini,gemini_signatures,model,probe,proxy,request,response,transform}.go
    internal/chat/{diagnose,gemini,model,probe,proxy,transform}_test.go
    internal/connector/{config,files,files_unix,profiles,connector_test,profiles_test}.go
    internal/images/{commands,confirmation,confirmation_darwin,credential_other,desktop_other}.go
    internal/images/{gemini,generate,mcp,session,signal_darwin,sources,sources_test}.go
    internal/images/{binding_store,binding_store_test,binding_store_darwin,binding_store_darwin_test}.go
    internal/images/{confirmation,confirmation_darwin,gemini,generate,mcp,session}_test.go
    internal/update/{release,download_test,install_darwin,install_darwin_test,channel_darwin,channel_darwin_test}.go
    internal/upstream/{errors,errors_test,google,google_test,transport}.go
)
stage=$(mktemp -d "$out/.build-macos.XXXXXXXX")
trap 'rm -rf -- "$stage"' EXIT
src="$stage/src"
contents="$stage/$app/Contents"
res="$contents/Resources"
mkdir -p "$src" "$contents/MacOS" "$res"
for file in "${inputs[@]}"; do
    if [[ $file == */* ]]; then
        dir=${file%/*}
        [[ $(cd -P "$dir" && pwd) == "$root/$dir" ]] || die "无效的源码目录 $dir"
        mkdir -p "$src/$dir"
    fi
    [[ -f $file && ! -L $file && $(stat -f %l "$file") == 1 ]] || die "缺少源码或文件为链接 $file"
    cat "$file" > "$src/$file"
done
cd "$src"
chmod 755 scripts/build-macos.sh
touch -t 200001010000 "${inputs[@]}"
tar --format=ustar --uid 0 --gid 0 --uname root --gname wheel --no-xattrs --no-mac-metadata \
    -cf - "${inputs[@]}" | gzip -n > "$res/source.tar.gz"

version=$(awk -F'"' '/^const Version = / {print $2}' internal/buildinfo/version.go)
[[ $version =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]] || die "版本号格式无效。"
plutil -replace CFBundleShortVersionString -string "${version#v}" -o "$contents/Info.plist" packaging/macos/Info.plist
build=$(echo "${version#v}" | awk -F. '{print $1*1000000+$2*1000+$3}')
plutil -replace CFBundleVersion -string "$build" "$contents/Info.plist"
plutil -lint "$contents/Info.plist"
cat packaging/macos/Proxy.icns > "$res/Proxy.icns"
{ cat LICENSE; printf '\nGo and golang.org/x/sys\n\n'; cat packaging/macos/Go-LICENSE; } > "$res/LICENSE"
go build -trimpath -buildvcs=false -ldflags='-s -w -X main.desktopBuild=1' \
    -o "$contents/MacOS/WorkBuddyProxy" .

cd "$stage"
codesign --force --sign - --timestamp=none "$app"
codesign --verify --deep --strict --verbose=2 "$app"
[[ -z $(find "$app" ! -type f ! -type d -print) ]] || die "应用包包含链接或特殊文件。"
find "$app" -exec touch -t 200001010000 {} +
find "$app" -print | sort | zip -Xq "$zip" -@
shasum -a 256 "$zip" > SHA256SUMS.txt
# Refresh the unpacked application for Finder when replacing an existing build.
touch "$app/Contents/Info.plist" "$app"
for name in "${outputs[@]}"; do
    mv -n "$name" "$out/"
    [[ ! -e "$name" ]] || die "输出已存在 $out/$name"
done
echo "WorkBuddy Proxy $version ($arch) — $out"
cat "$out/SHA256SUMS.txt"
