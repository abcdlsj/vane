#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
OUT_DIR="${ROOT}/docs/screenshots"
PORT="${VANE_SCREENSHOT_PORT:-19198}"
URL="http://127.0.0.1:${PORT}"
CHROME="${CHROME_BIN:-/Applications/Google Chrome.app/Contents/MacOS/Google Chrome}"

BIN="${ROOT}/bin/Vane.app/Contents/MacOS/Vane"
if [[ ! -x "${BIN}" ]]; then
  BIN="${ROOT}/bin/vane-desktop"
fi
if [[ ! -x "${BIN}" ]]; then
  echo "Error: build Vane first (e.g. ./scripts/build-macos-app.sh)" >&2
  exit 1
fi
if [[ ! -x "${CHROME}" ]]; then
  echo "Error: Google Chrome not found at ${CHROME}" >&2
  exit 1
fi

mkdir -p "${OUT_DIR}"

"${BIN}" --demo --serve-http "127.0.0.1:${PORT}" >/tmp/vane-demo-shot.log 2>&1 &
PID=$!
trap 'kill "${PID}" 2>/dev/null || true' EXIT

# Wait until loopback demo HTTP is ready
for _ in $(seq 1 40); do
  if curl -fsS "${URL}/api/v1/status" >/dev/null 2>&1; then
    break
  fi
  sleep 0.15
done

set_prefs() {
  local theme="$1"
  local lang="$2"
  curl -fsS -X PUT "${URL}/api/v1/prefs" \
    -H "Content-Type: application/json" \
    -d "{\"theme\":\"${theme}\",\"font\":\"geist\",\"language\":\"${lang}\"}" >/dev/null
}

shot() {
  local path="$1"
  local w="$2"
  local h="$3"
  local out="$4"
  "${CHROME}" --headless=new --disable-gpu --hide-scrollbars \
    --force-device-scale-factor=2 \
    --window-size="${w},${h}" \
    --virtual-time-budget=2500 \
    --screenshot="${OUT_DIR}/${out}" \
    "${URL}${path}" >/dev/null 2>&1
  echo "Captured ${OUT_DIR}/${out} (${w}x${h}@2x)"
}

# 1. Light EN (Topology, Config, Doctor, Popover)
set_prefs "light" "en"
shot "/#/topology" 1180 760 "topology-light.png"
shot "/#/config"   1180 760 "config-light.png"
shot "/#/doctor"   1180 760 "doctor-light.png"
shot "/#/popover"  336  328 "popover-light.png"

# 2. Dark EN (Topology & Popover)
set_prefs "dark" "en"
shot "/#/topology" 1180 760 "topology-dark.png"
shot "/#/popover"  336  328 "popover-dark.png"

# 3. Light 中文 (Topology i18n)
set_prefs "light" "zh"
shot "/#/topology" 1180 760 "topology-zh.png"

echo "==> All demo screenshots regenerated cleanly."
