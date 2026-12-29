#!/usr/bin/env bash
# Builds (and signs) Vane.app, plus the vane/vaned CLI binaries.
#
# Version comes from the repo-root VERSION file; CI overrides it with VANE_VERSION
# taken from the tag, and the same value is injected into all three binaries via
# ldflags so `Vane.app`, `vane --version` and `vaned --version` can never drift.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
BUNDLE_ID="${VANE_BUNDLE_ID:-com.abcdlsj.vane}"
FILE_VERSION="$(sed -n '1p' "${ROOT}/VERSION" 2>/dev/null | tr -d '\r\n')"
VERSION="${VANE_VERSION:-${FILE_VERSION:-0.1.0}}"
BUILD_NUMBER="${VANE_BUILD_NUMBER:-1}"
HOST_ARCH="$(go env GOARCH)"
ARCH="${VANE_GOARCH:-${HOST_ARCH}}"
OUT_DIR="${VANE_OUT_DIR:-${ROOT}/bin}"
APP_BUNDLE="${OUT_DIR}/Vane.app"
KEYCHAIN="${HOME}/Library/Keychains/login.keychain-db"
IDENTITY_FILE="${HOME}/.config/macos-codesign/identity"
LDFLAGS="-w -s -X main.version=${VERSION}"
# Scheme 2: CI builds stay pure-local; only local non-CI builds with ACCOUNT_URL set inject a default account server.
if [[ -z "${CI:-}" && -n "${ACCOUNT_URL:-}" ]]; then
  LDFLAGS="${LDFLAGS} -X main.buildAccountURL=${ACCOUNT_URL}"
fi

echo "==> Vane ${VERSION} (${BUILD_NUMBER}) for darwin/${ARCH}"

if [[ "${VANE_SKIP_FRONTEND:-0}" != "1" ]]; then
  echo "==> Building frontend..."
  (cd "${ROOT}/frontend" && npm run build)
  touch "${ROOT}/frontend/dist/.gitkeep"
fi

echo "==> Building Go binaries (vane, vaned, Vane.app)..."
mkdir -p "${OUT_DIR}"
(cd "${ROOT}" && GOOS=darwin GOARCH="${ARCH}" go build -trimpath -ldflags="${LDFLAGS}" -o "${OUT_DIR}/vaned" ./cmd/vaned)
(cd "${ROOT}" && GOOS=darwin GOARCH="${ARCH}" go build -trimpath -ldflags="${LDFLAGS}" -o "${OUT_DIR}/vane" ./cmd/vane)

rm -rf "${APP_BUNDLE}"
mkdir -p "${APP_BUNDLE}/Contents/MacOS" "${APP_BUNDLE}/Contents/Resources"

(cd "${ROOT}" && CGO_ENABLED=1 GOOS=darwin GOARCH="${ARCH}" \
  MACOSX_DEPLOYMENT_TARGET=13.0 \
  CGO_CFLAGS="-mmacosx-version-min=13.0" \
  CGO_LDFLAGS="-mmacosx-version-min=13.0" \
  go build -tags production -trimpath -ldflags="${LDFLAGS}" \
  -o "${APP_BUNDLE}/Contents/MacOS/Vane" ./cmd/desktop)

if command -v vtool >/dev/null 2>&1; then
  MINOS="$(vtool -show-build "${APP_BUNDLE}/Contents/MacOS/Vane" 2>/dev/null | awk '/minos/{print $2; exit}')"
  if [[ -n "${MINOS}" && "${MINOS}" != "13.0" ]]; then
    echo "==> Error: Vane binary minos is ${MINOS}, expected 13.0 (check CGO_CFLAGS/CGO_LDFLAGS)" >&2
    exit 1
  fi
fi

if [[ -f "${ROOT}/build/darwin/icon.icns" ]]; then
  cp "${ROOT}/build/darwin/icon.icns" "${APP_BUNDLE}/Contents/Resources/icon.icns"
fi

# Bundle vaned inside Vane.app/Contents/Resources/vaned so the desktop app can
# install the privileged TUN LaunchDaemon directly from Settings without a repo checkout.
cp "${OUT_DIR}/vaned" "${APP_BUNDLE}/Contents/Resources/vaned"
chmod 755 "${APP_BUNDLE}/Contents/Resources/vaned"

# Bundle sing-box inside Vane.app/Contents/Resources/sing-box when available.
# VANE_SING_BOX may be a file (any arch) or a directory holding sing-box-<arch>
# binaries, which is what the release job downloads for arm64 + amd64.
SING_BOX_BIN="${VANE_SING_BOX:-}"
if [[ -n "${SING_BOX_BIN}" && -d "${SING_BOX_BIN}" ]]; then
  if [[ -x "${SING_BOX_BIN}/sing-box-${ARCH}" ]]; then
    SING_BOX_BIN="${SING_BOX_BIN}/sing-box-${ARCH}"
  else
    SING_BOX_BIN=""
  fi
fi
if [[ -z "${SING_BOX_BIN}" || ! -x "${SING_BOX_BIN}" ]]; then
  SING_BOX_BIN="$(command -v sing-box || true)"
fi
if [[ -n "${SING_BOX_BIN}" && -x "${SING_BOX_BIN}" ]]; then
  LIPO_ARCH="${ARCH}"
  if [[ "${ARCH}" == "amd64" ]]; then
    LIPO_ARCH="x86_64"
  fi
  SING_ARCHS="$(lipo -archs "${SING_BOX_BIN}" 2>/dev/null || true)"
  if [[ -n "${SING_ARCHS}" && " ${SING_ARCHS} " != *" ${LIPO_ARCH} "* ]]; then
    echo "==> Warning: ${SING_BOX_BIN} is ${SING_ARCHS}, not ${LIPO_ARCH}; not bundling it." >&2
  else
    echo "==> Bundling sing-box from ${SING_BOX_BIN}..."
    cp "${SING_BOX_BIN}" "${APP_BUNDLE}/Contents/Resources/sing-box"
    chmod 755 "${APP_BUNDLE}/Contents/Resources/sing-box"
  fi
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
  <string>${BUILD_NUMBER}</string>
  <key>LSMinimumSystemVersion</key>
  <string>13.0</string>
  <key>NSHighResolutionCapable</key>
  <true/>
  <key>NSSupportsAutomaticGraphicsSwitching</key>
  <true/>
  <key>CFBundleURLTypes</key>
  <array>
    <dict>
      <key>CFBundleURLName</key>
      <string>com.abcdlsj.vane</string>
      <key>CFBundleURLSchemes</key>
      <array>
        <string>vane</string>
      </array>
    </dict>
  </array>
</dict>
</plist>
PLIST

# Resolve signing identity via the family convention (never hardcoding a personal
# identity in the repo): VANE_SIGN_IDENTITY -> MACOS_SIGN_IDENTITY ->
# APPLE_SIGNING_IDENTITY -> ~/.config/macos-codesign/identity -> ad-hoc "-".
IDENTITY="${VANE_SIGN_IDENTITY:-${MACOS_SIGN_IDENTITY:-${APPLE_SIGNING_IDENTITY:-}}}"
if [[ -z "${IDENTITY}" && -f "${IDENTITY_FILE}" ]]; then
  IDENTITY="$(sed -n '1p' "${IDENTITY_FILE}" | sed 's/\r$//')"
fi
if [[ -z "${IDENTITY}" ]]; then
  echo "==> No local signing identity found; signing ad-hoc (-)." >&2
  IDENTITY="-"
fi

SIGN_ARGS=(--force --deep --options runtime --timestamp=none --sign "${IDENTITY}")
if [[ "${IDENTITY}" != "-" && -f "${KEYCHAIN}" ]]; then
  SIGN_ARGS=(--force --deep --options runtime --timestamp=none --keychain "${KEYCHAIN}" --sign "${IDENTITY}")
fi

echo "==> Signing Vane.app, vane, and vaned with '${IDENTITY}'..."
codesign "${SIGN_ARGS[@]}" "${OUT_DIR}/vane"
codesign "${SIGN_ARGS[@]}" "${OUT_DIR}/vaned"
if [[ -x "${APP_BUNDLE}/Contents/Resources/vaned" ]]; then
  codesign "${SIGN_ARGS[@]}" "${APP_BUNDLE}/Contents/Resources/vaned"
fi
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
