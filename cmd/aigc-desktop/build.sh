#!/usr/bin/env bash
# Build local native artifacts only. No install, upload or publishing.
set -euo pipefail
root="$(cd "$(dirname "$0")/../.." && pwd)"
host_os="$(go env GOHOSTOS)"
host_arch="$(go env GOHOSTARCH)"
target="$host_os/$host_arch"
skip_ui=false
version=0.1.0

usage() {
  echo "用法: cmd/aigc-desktop/build.sh [--skip-ui] [--target darwin/arm64] [--version 0.1.0]"
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --skip-ui) skip_ui=true; shift ;;
    --target) [[ $# -gt 1 ]] || { usage; exit 2; }; target="$2"; shift 2 ;;
    --version) [[ $# -gt 1 ]] || { usage; exit 2; }; version="$2"; shift 2 ;;
    -h|--help) usage; exit 0 ;;
    *) usage; exit 2 ;;
  esac
done
case "$target" in
  darwin/amd64|darwin/arm64|linux/amd64|linux/arm64|windows/amd64|windows/arm64) ;;
  *) echo "不支持目标: $target" >&2; exit 2 ;;
esac
if [[ ! "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  echo "版本号须为数字.数字.数字" >&2
  exit 2
fi
target_os="${target%/*}"
target_arch="${target#*/}"
out="$root/build/desktop/$target_os-$target_arch"
mkdir -p "$out"

if [[ "$skip_ui" = false ]]; then
  cd "$root/web"
  if command -v yarn >/dev/null 2>&1; then
    yarn_cmd=(yarn)
  elif command -v corepack >/dev/null 2>&1; then
    yarn_cmd=(corepack yarn@1.22.22)
  else
    echo "请安装 Yarn Classic 或启用 Corepack" >&2
    exit 1
  fi
  "${yarn_cmd[@]}" install --frozen-lockfile
  "${yarn_cmd[@]}" build
fi
[[ -s "$root/web/dist/index.html" ]] || { echo "缺少 web/dist/index.html，先构建 Web" >&2; exit 1; }

cd "$root"
binary="$out/AIGC Studio"
[[ "$target_os" != windows ]] || binary="$out/AIGC Studio.exe"
args=(-trimpath -ldflags "-s -w" -o "$binary" ./cmd/aigc-desktop)
if [[ "$target_os" == "$host_os" && "$target_arch" == "$host_arch" && "$target_os" == darwin ]]; then
  GOOS="$target_os" GOARCH="$target_arch" CGO_ENABLED=1 go build "${args[@]}"
elif [[ "$target_os" == linux || "$target_os" == darwin ]]; then
  # Wails3 purego backends allow cross-compilation without a foreign C
  # toolchain. Native platform runtime dependencies still need testing.
  GOOS="$target_os" GOARCH="$target_arch" CGO_ENABLED=0 go build -tags purego "${args[@]}"
else
  GOOS="$target_os" GOARCH="$target_arch" CGO_ENABLED=0 go build "${args[@]}"
fi
echo "可执行文件: $binary"

# Only Darwin hosts can create/sign the macOS bundle using Apple tools.
if [[ "$target_os" == darwin && "$host_os" == darwin ]]; then
  app="$out/AIGC Studio.app"
  mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"
  cp "$binary" "$app/Contents/MacOS/AIGC Studio"
  chmod 755 "$app/Contents/MacOS/AIGC Studio"

  tmp="$(mktemp -d "${TMPDIR:-/tmp}/aigc-icon.XXXXXX")"
  trap 'rm -rf -- "$tmp"' EXIT
  setdir="$tmp/AIGCStudio.iconset"
  mkdir "$setdir"
  icon="$root/cmd/aigc-desktop/assets/icon.png"
  for size in 16 32 128 256 512; do
    sips -z "$size" "$size" "$icon" --out "$setdir/icon_${size}x${size}.png" >/dev/null
    doubled=$((size*2))
    sips -z "$doubled" "$doubled" "$icon" --out "$setdir/icon_${size}x${size}@2x.png" >/dev/null
  done
  iconutil -c icns "$setdir" -o "$app/Contents/Resources/AppIcon.icns"
  cat > "$app/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
  <key>CFBundleName</key><string>AIGC Studio</string>
  <key>CFBundleDisplayName</key><string>AIGC Studio</string>
  <key>CFBundleExecutable</key><string>AIGC Studio</string>
  <key>CFBundleIdentifier</key><string>space.golang.aigcstudio</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>CFBundleInfoDictionaryVersion</key><string>6.0</string>
  <key>CFBundleShortVersionString</key><string>$version</string>
  <key>CFBundleVersion</key><string>$version</string>
  <key>CFBundleIconFile</key><string>AppIcon</string>
  <key>NSHighResolutionCapable</key><true/>
</dict></plist>
PLIST
  plutil -lint "$app/Contents/Info.plist"
  codesign --force --sign - "$app"
  codesign --verify --deep --strict "$app"
  echo "本地 ad-hoc 签名应用（未公证）: $app"
fi
