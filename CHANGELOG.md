# Changelog

Release notes are taken from the section matching the tag: the release workflow
uses the `## [x.y.z]` block below as the GitHub Release body. Keep the first
~500 characters user-facing and self-contained — that is what the update prompt
shows.

## [0.1.0] - unreleased

First public build of Vane: an observable sing-box routing console and CLI for
macOS, with a menubar popover, topology view, policy-group switching, traffic and
connection telemetry, a declarative YAML config with invariant checks and
transactional apply/rollback, and a `vaned` daemon shared by the app, the CLI and
the TUN launch daemon.

### Added
- Desktop console (`Vane.app`) and CLI (`vane`, `vaned`) built on a bundled
  `sing-box` runtime, with isolated `--demo` mode for previews.
- Declarative YAML config: Clash/mihomo import, `route.rule_set` and DNS
  resolution compiled for sing-box, `sing-box check` validation, revision ledger
  with rollback.
- Clash API telemetry: live throughput, connections with process names, policy
  group selection and per-node latency history.
- macOS System Proxy takeover and an optional TUN launch daemon
  (`scripts/install-tun-daemon.sh`), both off by default so Vane can run
  alongside another proxy client on port 17890.
