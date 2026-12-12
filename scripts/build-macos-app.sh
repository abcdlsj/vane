#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
APP_BUNDLE="${ROOT}/bin/Vane.app"
BUNDLE_ID="${VANE_BUNDLE_ID:-com.abcdlsj.vane}"
VERSION="${VANE_VERSION:-0.1.0}"
KEYCHAIN="${HOME}/Library/Keychains/login.keychain-db"
IDENTITY_FILE="${HOME}/.config/macos-codesign/identity"

echo "==> Building frontend..."
(cd "${ROOT}/frontend" && npm run build)
touch "${ROOT}/frontend/dist/.gitkeep"

echo "==> Building Go binaries (vane, vaned, Vane.app)..."
mkdir -p "${ROOT}/bin"
(cd "${ROOT}" && go build -trimpath -ldflags="-w -s" -o bin/vaned ./cmd/vaned)
(cd "${ROOT}" && go build -trimpath -ldflags="-w -s" -o bin/vane ./cmd/vane)

rm -rf "${APP_BUNDLE}"
mkdir -p "${APP_BUNDLE}/Contents/MacOS" "${APP_BUNDLE}/Contents/Resources"

(cd "${ROOT}" && CGO_ENABLED=1 MACOSX_DEPLOYMENT_TARGET=13.0 \
  go build -tags production -trimpath -ldflags="-w -s" \
  -o "${APP_BUNDLE}/Contents/MacOS/Vane" ./cmd/desktop)

if [[ -f "${ROOT}/build/darwin/icon.icns" ]]; then
  cp "${ROOT}/build/darwin/icon.icns" "${APP_BUNDLE}/Contents/Resources/icon.icns"
fi

# Bundle sing-box inside Vane.app/Contents/Resources/sing-box when available
SING_BOX_BIN="${VANE_SING_BOX:-$(command -v sing-box || true)}"
if [[ -z "${SING_BOX_BIN}" && -x "/opt/homebrew/bin/sing-box" ]]; then
  SING_BOX_BIN="/opt/homebrew/bin/sing-box"
elif [[ -z "${SING_BOX_BIN}" && -x "/usr/local/bin/sing-box" ]]; then
  SING_BOX_BIN="/usr/local/bin/sing-box"
fi
if [[ -n "${SING_BOX_BIN}" && -x "${SING_BOX_BIN}" ]]; then
  echo "==> Bundling sing-box from ${SING_BOX_BIN}..."
  cp "${SING_BOX_BIN}" "${APP_BUNDLE}/Contents/Resources/sing-box"
  chmod 755 "${APP_BUNDLE}/Contents/Resources/sing-box"
else
  echo "==> Warning: sing-box not found; Vane.app will fall back to PATH discovery or isolated mode." >&2
fi

cat > "${APP_BUNDLE}/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleDevelopmentRegion</key>
  <string>en</string>
  <key>CFBundleDisplayName</key>
  <string>Vane</string>
  <key>CFBundleExecutable</key>
  <string>Vane</string>
  <key>CFBundleIconFile</key>
  <string>icon.icns</string>
  <key>CFBundleIdentifier</key>
  <string>${BUNDLE_ID}</string>
  <key>CFBundleInfoDictionaryVersion</key>
  <string>6.0</string>
  <key>CFBundleName</key>
  <string>Vane</string>
  <key>CFBundlePackageType</key>
  <string>APPL</string>
  <key>CFBundleShortVersionString</key>
  <string>${VERSION}</string>
  <key>CFBundleVersion</key>
  <string>1</string>
  <key>LSMinimumSystemVersion</key>
  <string>13.0</string>
  <key>NSHighResolutionCapable</key>
  <true/>
  <key>NSSupportsAutomaticGraphicsSwitching</key>
  <true/>
</dict>
</plist>
PLIST

# Resolve signing identity via macos-codesign convention (never hardcoding personal identity in repo):
# VANE_SIGN_IDENTITY -> APPLE_SIGNING_IDENTITY -> MACOS_SIGN_IDENTITY -> ~/.config/macos-codesign/identity -> ad-hoc "-"
IDENTITY="${VANE_SIGN_IDENTITY:-${APPLE_SIGNING_IDENTITY:-${MACOS_SIGN_IDENTITY:-}}}"
if [[ -z "${IDENTITY}" && -f "${IDENTITY_FILE}" ]]; then
  IDENTITY="$(sed -n '1p' "${IDENTITY_FILE}" | sed 's/\r$//')"
fi
if [[ -z "${IDENTITY}" ]]; then
  echo "==> No local signing identity found; signing ad-hoc (-)." >&2
  IDENTITY="-"
fi

SIGN_ARGS=(--force --deep --sign "${IDENTITY}")
if [[ "${IDENTITY}" != "-" && -f "${KEYCHAIN}" ]]; then
  SIGN_ARGS=(--force --deep --keychain "${KEYCHAIN}" --sign "${IDENTITY}")
fi

echo "==> Signing Vane.app, vane, and vaned with '${IDENTITY}'..."
codesign "${SIGN_ARGS[@]}" "${ROOT}/bin/vane"
codesign "${SIGN_ARGS[@]}" "${ROOT}/bin/vaned"
if [[ -x "${APP_BUNDLE}/Contents/Resources/sing-box" ]]; then
  codesign "${SIGN_ARGS[@]}" "${APP_BUNDLE}/Contents/Resources/sing-box"
fi
codesign "${SIGN_ARGS[@]}" "${APP_BUNDLE}"

echo "==> Verifying Vane.app signature & Designated Requirement..."
codesign --verify --deep --strict "${APP_BUNDLE}"
codesign -dv --verbose=2 "${APP_BUNDLE}" 2>&1 | grep -E "Identifier=|Authority=|CDHash=" || true
codesign -dr - "${APP_BUNDLE}" 2>&1 || true

# Refresh macOS LaunchServices icon cache for the rebuilt bundle
touch "${APP_BUNDLE}"
/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister -f "${APP_BUNDLE}" >/dev/null 2>&1 || true

echo "==> Built & signed: ${APP_BUNDLE}"
