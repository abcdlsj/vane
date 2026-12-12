#!/usr/bin/env bash
set -euo pipefail

# Downloads official SagerNet/sing-box Libbox.xcframework into apps/ios/Frameworks/
# so VaneTunnel can link the real sing-box core on physical iOS devices.

SINGBOX_VERSION="${SINGBOX_VERSION:-1.11.9}"
SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
IOS_DIR="$(cd "$SCRIPT_DIR/.." && pwd)"
FW_DIR="$IOS_DIR/Frameworks"

mkdir -p "$FW_DIR"
TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT

ARCHIVE="sing-box-${SINGBOX_VERSION}-apple-xcframework.tar.gz"
URL="https://github.com/SagerNet/sing-box/releases/download/v${SINGBOX_VERSION}/${ARCHIVE}"

echo "Downloading Libbox.xcframework (sing-box v${SINGBOX_VERSION})..."
curl -fL "$URL" -o "$TMP_DIR/$ARCHIVE"
tar -xzf "$TMP_DIR/$ARCHIVE" -C "$TMP_DIR"

FOUND="$(find "$TMP_DIR" -maxdepth 3 -name 'Libbox.xcframework' -type d | head -n 1)"
if [[ -z "$FOUND" ]]; then
  echo "Error: Libbox.xcframework not found in downloaded archive." >&2
  exit 1
fi

rm -rf "$FW_DIR/Libbox.xcframework"
mv "$FOUND" "$FW_DIR/Libbox.xcframework"
echo "Installed: $FW_DIR/Libbox.xcframework"
echo "Next: add Libbox.xcframework to VaneTunnel in apps/ios/project.yml and run 'xcodegen generate'."
