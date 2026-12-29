# Changelog

Release notes are taken from the section matching the tag: the release workflow
uses the `## [x.y.z]` block below as the GitHub Release body. Keep the first
~500 characters user-facing and self-contained — that is what the update prompt
shows.

## [0.1.5] - 2026-12-29

### Added
- **Optional E2EE account sync (`id`):** Desktop and iOS support connecting to a self-hosted `id` server (`vane/default` namespace) to end-to-end encrypt and sync Vane profiles, selected nodes/exits, and shared theme preference.
- **Pure-local default:** Account features stay hidden when unconfigured (no Keychain reads or network calls on launch) with a subtle `Connect server…` footer in Settings / Config; Tailscale auth keys are excluded from upload by default unless explicitly opted in.

## [0.1.4] - 2026-12-26

Vane 0.1.4 recovers automatically when a Wi-Fi switch or elevator disconnects and reconnects on the same address, allows host wildcards in DNS rules, drops stale status polls, and makes the iOS app follow the real tunnel state in Control Center, widgets and the power button.

### Fixed
- **Egress after a link flap:** when a network drops and reconnects with the same interface and IP, the daemon restarts `sing-box` if egress dies, with a 30-second watchdog and restart throttling.
- **Stale status polling:** after toggling TUN, system proxy, node or scene, a poll sent before the action can no longer overwrite the new value on screen for 2.5 seconds.
- **iOS tunnel state:** the power button, Control Center and widget switches follow the real VPN state — connecting spins, connected turns green only when up, failures return to standby, and on-demand reconnects show up. The widget no longer flashes "disconnected" at launch.

### Added
- **DNS host wildcards:** `domain_policies` now accepts wildcard hostnames such as `*.example.com`.

### Improved
- **Preferences:** preference rows use spacing instead of divider lines while data lists keep their rules.
- **Menu bar:** the speed item keeps a constant width.

## [0.1.3] - 2026-12-22

Fixes the console occasionally falling into a "rendering error" screen after sleep/wake or a Wi-Fi switch, recovers a blank console window on its own, and switches scenes automatically when the network changes.

### Fixed
- Topology snapshots no longer encode empty lists as `null` when no network interface is up, which crashed the topology canvas; the console also tolerates `null` from older daemons.
- A blank macOS console window (WKWebView content lost) now reloads itself, and rendering errors show a recoverable screen with a reload button.

### Changed
- The daemon re-evaluates and switches the active scene when network interfaces change.

## [0.1.2] - 2026-12-19

Fixes Intel (`x64`) macOS release packaging so the bundled `sing-box` runtime is properly included inside `Vane.app/Contents/Resources/sing-box`.

### Fixed
- Map Go `amd64` to Mach-O `x86_64` when validating `lipo -archs` in `scripts/build-macos-app.sh`, fixing a packaging issue where Intel macOS builds skipped bundling `sing-box`.

## [0.1.1] - 2026-12-19

Fixes macOS menubar popover visibility over native fullscreen Spaces and stale-Space window recovery, adds built-in Tailscale mesh and MagicDNS support across desktop and iOS, moves default config to `~/.config/vane`, and hardens TUN/DNS stability and dark menu bar icon contrast.

### Added
- Built-in `sing-box` Tailscale endpoint, MagicDNS resolution, and dedicated mesh UI across macOS desktop and iOS.
- Unified `~/.config/vane` config directory with clean `app.json` + `state/` layout and explicit `--data-dir` migration.
- Reinstall TUN button in desktop UI with live TUN health verification and forced cleanup of stale processes.

### Fixed
- Menubar popover now uses a non-activating floating `NSPanel` so it appears directly over native macOS fullscreen Spaces without switching Spaces, and self-heals off-screen or stale-Space windows on activation.
- TUN & DNS reliability: flush macOS `mDNSResponder` cache on TUN start/reload/restore, set FakeIP TTL to 1s, fail-open DNS heal on startup crash, reap orphan `sing-box` processes, and auto-reclaim TUN on peer exit.
- Dark menu bar icon contrast and colored TUN/Proxy tray icon rendering (`NSImage` template flag).
- Topology canvas hover/selection visual clash and gap flicker; avoid `rule_set` crash loops on placeholder nodes.

## [0.1.0] - 2026-12-15

First public build of Vane: an observable sing-box routing console and CLI for
macOS, featuring a 4-layer interactive topology canvas with detour chain
visualization and diff-preview editing, a menubar popover, policy-group
switching, traffic/connection telemetry, declarative YAML config with
transactional apply/rollback, and a `vaned` daemon with zero-downtime
self-upgrade.

### Added
- Desktop console (`Vane.app`) and CLI (`vane`, `vaned`) built on a bundled
  `sing-box` runtime, with isolated `--demo` mode for previews.
- Complex Topology v2 canvas: 4-layer crossing-free lane layout, detour chain
  DAG cycle guard and two-segment capsules, process/port rules, coexist
  presets, and an interactive editor with unified diff preview and atomic apply.
- Declarative YAML config: Clash/mihomo import, `route.rule_set` and DNS
  resolution compiled for sing-box, `sing-box check` validation, revision ledger
  with rollback.
- Clash API telemetry: live throughput, connections with process names, policy
  group selection and per-node latency history.
- macOS System Proxy takeover, automatic zero-downtime `vaned` self-upgrade
  with sing-box handoff, corp DHCP DNS steering, and an optional TUN launch
  daemon (`scripts/install-tun-daemon.sh`), both off by default so Vane can run
  alongside another proxy client on port 17890.
