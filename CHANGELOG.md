# Changelog

Release notes are taken from the section matching the tag: the release workflow
uses the `## [x.y.z]` block below as the GitHub Release body. Keep the first
~500 characters user-facing and self-contained — that is what the update prompt
shows.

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
