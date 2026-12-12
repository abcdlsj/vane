#!/usr/bin/env bash
set -euo pipefail

# Installs Vane's privileged macOS LaunchDaemon so TUN mode works seamlessly
# while Vane.app and `vane` CLI run as your normal user.
#
# Usage: sudo bash scripts/install-tun-daemon.sh

if [[ "$(id -u)" -ne 0 ]]; then
  echo "Please run with sudo: sudo bash $0" >&2
  exit 1
fi

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
REAL_USER="${SUDO_USER:-$(stat -f '%Su' /dev/console)}"
REAL_HOME="$(dscl . -read "/Users/${REAL_USER}" NFSHomeDirectory | awk '{print $2}')"
DATA_DIR="${REAL_HOME}/Library/Application Support/Vane"

VANED_SRC="${ROOT}/bin/vaned"
if [[ ! -x "${VANED_SRC}" ]]; then
  echo "Missing ${VANED_SRC}; run 'bash scripts/build-macos-app.sh' first." >&2
  exit 1
fi

SING_BOX_SRC="${VANE_SING_BOX:-}"
if [[ -z "${SING_BOX_SRC}" && -x "${ROOT}/bin/Vane.app/Contents/Resources/sing-box" ]]; then
  SING_BOX_SRC="${ROOT}/bin/Vane.app/Contents/Resources/sing-box"
elif [[ -z "${SING_BOX_SRC}" && -x "/opt/homebrew/bin/sing-box" ]]; then
  SING_BOX_SRC="/opt/homebrew/bin/sing-box"
elif [[ -z "${SING_BOX_SRC}" && -x "/usr/local/bin/sing-box" ]]; then
  SING_BOX_SRC="/usr/local/bin/sing-box"
fi
if [[ -z "${SING_BOX_SRC}" || ! -x "${SING_BOX_SRC}" ]]; then
  echo "sing-box binary not found; install via 'brew install sing-box'." >&2
  exit 1
fi

INSTALL_DIR="/usr/local/libexec/vane"
PLIST="/Library/LaunchDaemons/com.abcdlsj.vaned.plist"

mkdir -p "${INSTALL_DIR}" /var/run/vane /var/log/vane "${DATA_DIR}"
chown -R "${REAL_USER}":staff "${DATA_DIR}"

cp "${VANED_SRC}" "${INSTALL_DIR}/vaned"
cp "${SING_BOX_SRC}" "${INSTALL_DIR}/sing-box"
chmod 755 "${INSTALL_DIR}/vaned" "${INSTALL_DIR}/sing-box"

cat > "${PLIST}" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key>
  <string>com.abcdlsj.vaned</string>
  <key>ProgramArguments</key>
  <array>
    <string>${INSTALL_DIR}/vaned</string>
    <string>--data-dir</string>
    <string>${DATA_DIR}</string>
    <string>--socket</string>
    <string>unix:///var/run/vane/vaned.sock</string>
    <string>--sing-box</string>
    <string>${INSTALL_DIR}/sing-box</string>
  </array>
  <key>RunAtLoad</key>
  <true/>
  <key>KeepAlive</key>
  <true/>
  <key>StandardOutPath</key>
  <string>/var/log/vane/vaned.log</string>
  <key>StandardErrorPath</key>
  <string>/var/log/vane/vaned.err.log</string>
</dict>
</plist>
EOF

chmod 644 "${PLIST}"
chown root:wheel "${PLIST}"

launchctl bootout system "${PLIST}" 2>/dev/null || true
launchctl bootstrap system "${PLIST}"
launchctl enable system/com.abcdlsj.vaned

echo "Installed & started com.abcdlsj.vaned (socket: /var/run/vane/vaned.sock)"
echo "Vane.app and 'vane' CLI will attach automatically."
