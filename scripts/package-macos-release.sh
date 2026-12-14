#!/usr/bin/env bash
# Builds signed Vane.app bundles for arm64 and x86_64 and packs them into dmgs,
# zips and SHA256SUMS.txt for a GitHub release.
#
#   scripts/package-macos-release.sh 0.1.0
#   APPLE_SIGNING_IDENTITY="-" scripts/package-macos-release.sh 0.1.0
#
# VANE_SING_BOX may point at a directory holding `sing-box-arm64` / `sing-box-x64`
# (the release job downloads both); otherwise the host `sing-box` is bundled into
# the host-arch build only.
#
# Without a signing identity the app is ad-hoc signed: Homebrew installs carry no
# quarantine attribute, so it launches normally; a dmg downloaded through a
# browser needs right-click -> Open, or
# `xattr -dr com.apple.quarantine /Applications/Vane.app`.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "${ROOT}"

VERSION="${1:-}"
if [[ -z "${VERSION}" ]]; then
  echo "usage: scripts/package-macos-release.sh <version>" >&2
  exit 1
fi
VERSION="${VERSION#v}"
FILE_VERSION="$(sed -n '1p' VERSION 2>/dev/null | tr -d '\r\n')"
if [[ -n "${FILE_VERSION}" && "${FILE_VERSION}" != "${VERSION}" ]]; then
  echo "version ${VERSION} does not match VERSION file (${FILE_VERSION})" >&2
  exit 1
fi

BUILD_NUMBER="${VANE_BUILD_NUMBER:-$(date -u +%Y%m%d%H%M)}"
OUT_DIR="${VANE_DIST_DIR:-dist}"
KEYCHAIN="${HOME}/Library/Keychains/login.keychain-db"

[[ "$(uname -s)" == "Darwin" ]] || { echo "package-macos-release.sh only runs on macOS" >&2; exit 1; }

resolve_sign_identity() {
  local cand="${VANE_SIGN_IDENTITY:-${MACOS_SIGN_IDENTITY:-${APPLE_SIGNING_IDENTITY:-}}}"
  if [[ -z "$cand" && -f "${HOME}/.config/macos-codesign/identity" ]]; then
    cand="$(sed -n '1p' "${HOME}/.config/macos-codesign/identity" | sed 's/\r$//')"
  fi
  if [[ "$cand" == "-" ]]; then
    printf '%s\n' "-"
    return 0
  fi
  if [[ -n "$cand" ]] && security find-identity -v -p codesigning "${KEYCHAIN}" 2>/dev/null | grep -Fq "\"${cand}\""; then
    printf '%s\n' "$cand"
    return 0
  fi
  printf '%s\n' "-"
}

IDENTITY="$(resolve_sign_identity)"
echo "==> Vane ${VERSION} (${BUILD_NUMBER}), signing with: ${IDENTITY}"

mkdir -p "${OUT_DIR}"
echo "==> Building frontend once for both architectures"
(cd frontend && ([ -d node_modules ] || npm ci) && npm run build)
touch frontend/dist/.gitkeep

ARCH_TAGS=()
for pair in "arm64:arm64" "amd64:x64"; do
  GOARCH="${pair%%:*}"
  TAG="${pair##*:}"
  ARCH_DIR="${OUT_DIR}/Vane-${TAG}"
  echo "==> Building darwin/${GOARCH} -> ${ARCH_DIR}"
  VANE_VERSION="${VERSION}" \
  VANE_BUILD_NUMBER="${BUILD_NUMBER}" \
  VANE_GOARCH="${GOARCH}" \
  VANE_OUT_DIR="${ARCH_DIR}" \
  VANE_SIGN_IDENTITY="${IDENTITY}" \
  VANE_SKIP_FRONTEND="${VANE_SKIP_FRONTEND:-1}" \
    bash scripts/build-macos-app.sh

  APP="${ARCH_DIR}/Vane.app"
  [[ -d "${APP}" ]] || { echo "missing ${APP}" >&2; exit 1; }
  if [[ ! -x "${APP}/Contents/Resources/sing-box" ]]; then
    echo "==> Warning: ${TAG} build has no bundled sing-box" >&2
  fi

  DMG="${OUT_DIR}/Vane_v${VERSION}_macos_${TAG}.dmg"
  ZIP="${OUT_DIR}/Vane_v${VERSION}_macos_${TAG}.app.zip"
  STAGING="$(mktemp -d)"
  ditto "${APP}" "${STAGING}/Vane.app"
  ln -s /Applications "${STAGING}/Applications"
  rm -f "${DMG}" "${ZIP}"
  hdiutil create -quiet -volname "Vane" -srcfolder "${STAGING}" -ov -format UDZO "${DMG}"
  rm -rf "${STAGING}"
  ditto -c -k --sequesterRsrc --keepParent "${APP}" "${ZIP}"
  ARCH_TAGS+=("${TAG}")
done

echo "==> Writing checksums"
(
  cd "${OUT_DIR}"
  files=()
  for tag in "${ARCH_TAGS[@]}"; do
    files+=("Vane_v${VERSION}_macos_${tag}.dmg" "Vane_v${VERSION}_macos_${tag}.app.zip")
  done
  shasum -a 256 "${files[@]}" > SHA256SUMS.txt
  cat SHA256SUMS.txt
)

echo "==> Done: ${OUT_DIR}"
