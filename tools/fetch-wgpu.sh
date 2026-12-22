#!/usr/bin/env bash
# Downloads wgpu-native, which Blood's ui library draws with, into pkg/ui/linux.
# It is linked into the binary, so the app needs no separate install of it.
set -euo pipefail

version=v29.0.1.1
sha256=95a4d90c071005a98d03eab348beaa6b07e16eb00d1dcdb9f8348f75eb97ec5a
linux="$(cd "$(dirname "$0")/../pkg/ui/linux" && pwd)"
stamp="$linux/lib/version"

[ "$(cat "$stamp" 2>/dev/null)" = "$version" ] && exit 0

tmp="$(mktemp -d -t usage-stats-wgpu.XXXXXX)"
trap 'rm -rf "$tmp"' EXIT
curl -fsSL -o "$tmp/wgpu.zip" \
  "https://github.com/gfx-rs/wgpu-native/releases/download/$version/wgpu-linux-x86_64-release.zip"
echo "$sha256  $tmp/wgpu.zip" | sha256sum -c --quiet
unzip -q "$tmp/wgpu.zip" -d "$tmp/x"
mkdir -p "$linux/lib" "$linux/third_party/webgpu"
cp "$tmp/x/include/webgpu/"*.h "$linux/third_party/webgpu/"
cp "$tmp/x/lib/libwgpu_native.a" "$linux/lib/"
echo "$version" > "$stamp"
echo "wgpu-native $version: $linux/lib"
