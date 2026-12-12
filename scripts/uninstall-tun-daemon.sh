#!/usr/bin/env bash
set -euo pipefail

if [[ "$(id -u)" -ne 0 ]]; then
  echo "Please run with sudo: sudo bash $0" >&2
  exit 1
fi

PLIST="/Library/LaunchDaemons/com.abcdlsj.vaned.plist"
launchctl bootout system "${PLIST}" 2>/dev/null || true
rm -f "${PLIST}" /var/run/vane/vaned.sock
rm -rf /usr/local/libexec/vane

echo "Uninstalled com.abcdlsj.vaned."
