#!/usr/bin/env bash
# Build Vane.app, install it into /Applications, and sign it with the local
# codesigning identity when one is available (see github.com/abcdlsj/macos-codesign),
# so macOS TCC/network permissions survive rebuilds. Falls back to ad-hoc signing,
# so a fresh clone or an open-source contributor can still run it.
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
APP_NAME="Vane"
TARGET="/Applications/${APP_NAME}.app"
KEYCHAIN="${HOME}/Library/Keychains/login.keychain-db"
BUILT_APP="${ROOT_DIR}/bin/${APP_NAME}.app"

[[ "$(uname -s)" == "Darwin" ]] || { echo "install-macos.sh only runs on macOS" >&2; exit 1; }

# Resolve a local code-signing identity without committing any identity name.
# Order: VANE_SIGN_IDENTITY -> MACOS_SIGN_IDENTITY -> APPLE_SIGNING_IDENTITY ->
# ~/.config/macos-codesign/identity (written by abcdlsj/macos-codesign install.sh)
# -> ad-hoc "-".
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

SIGN_ID="$(resolve_sign_identity)"
if [[ "$SIGN_ID" == "-" ]]; then
  echo "⚠️  No local codesigning identity found. Falling back to ad-hoc signing."
else
  echo "==> Using stable signing identity: ${SIGN_ID}"
fi

export VANE_SIGN_IDENTITY="$SIGN_ID"
bash "${ROOT_DIR}/scripts/build-macos-app.sh"

[[ -d "$BUILT_APP" ]] || { echo "build did not produce ${BUILT_APP}" >&2; exit 1; }

echo "==> Replacing ${TARGET}..."
osascript -e "tell application \"${APP_NAME}\" to quit" 2>/dev/null || true
wait_app_exit() {
  local ticks="$1"
  for _ in $(seq 1 "$ticks"); do
    pgrep -x "$APP_NAME" >/dev/null 2>&1 || return 0
    sleep 0.1
  done
  return 1
}
if ! wait_app_exit 20; then
  pkill -TERM -x "$APP_NAME" 2>/dev/null || true
  if ! wait_app_exit 20; then
    echo "⚠️  ${APP_NAME} did not exit on SIGTERM; forcing SIGKILL..."
    pkill -KILL -x "$APP_NAME" 2>/dev/null || true
    wait_app_exit 10 || true
  fi
fi
# Reap any orphaned bundled sing-box process left behind by a force-quit
pkill -f "${TARGET}/Contents/Resources/sing-box" 2>/dev/null || true
sleep 0.3

rm -rf "$TARGET"
ditto "$BUILT_APP" "$TARGET"

echo "==> Verifying installed signature & designated requirement:"
codesign --verify --deep --strict "$TARGET"
codesign -d -r - "$TARGET" 2>&1

echo "==> Launching ${TARGET}..."
open -a "$TARGET"
sleep 0.8
pgrep -fl "${TARGET}/Contents/MacOS/${APP_NAME}" || true
