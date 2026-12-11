# Vane Architecture

## Design Principles

1. **Daemon / UI Separation**: `vaned` owns configuration compilation, `sing-box` lifecycle management, revision persistence, and network observation. The Wails v3 desktop shell (`cmd/desktop`) and CLI (`cmd/vane`) are thin IPC clients.
2. **Deterministic Compilation**: Users author a compact declarative YAML (`VaneConfig`). `internal/config.Compile` merges the active `SceneConfig`, validates safety invariants, emits a canonical `sing-box` 1.11+ JSON document, and computes a unified line diff against the active runtime.
3. **Safety Invariants**:
   - `reality-utls-fingerprint`: Ensures VLESS + Reality nodes always define a `uTLS` client fingerprint.
   - `fake-ip-filter-syntax`: Rejects partial-label wildcards (`uat-*.example.com`) that fail core parsing.
   - `tun-required-excludes`: Guarantees corporate SDP (`198.18.0.0/16`) and mesh VPN (`100.64.0.0/10`) prefixes stay excluded from TUN.
   - `tun-cidr-isolation`: Verifies TUN (`198.19.0.1/30`) and FakeIP (`198.19.0.1/16`) pools do not overlap forbidden CIDRs.
   - `policy-groups-integrity`: Ensures critical groups (`PROXY`, `AI`) remain non-empty and reference valid outbounds.
   - `proxy-server-loop-guard`: Automatically pins every proxy server endpoint IP to `DIRECT`.
4. **Transactional Apply & Auto-Rollback**:
   - `ApplyConfig` validates first, snapshots the previous known-good configuration, reloads the engine (`soft-reload` or `atomic-swap`), and executes verification probes.
   - If reload or any post-apply probe fails, the daemon automatically restores the previous configuration and logs a `rollback` event in SQLite (`vane.db`).
5. **Cross-Platform & Future iOS Reuse**:
   - Platform-independent packages (`internal/model`, `internal/config`, `internal/engine`, `internal/probe`, `internal/store`) contain zero Wails or AppKit imports and can be compiled into an `XCFramework` alongside `libbox` for a future SwiftUI + `NEPacketTunnelProvider` iOS app.

## Local IPC API (`/v1/*`)

Transport defaults to `unix://<UserCacheDir>/vane/vaned.sock` on macOS/Linux and `tcp://127.0.0.1:19190` on Windows (override with `VANE_SOCKET` or `--socket`).

| Method & Path | Description |
| --- | --- |
| `GET /v1/status` | Full `TopologySnapshot` (interfaces, coexisting tunnels, groups, nodes, recent flows, traffic series, alerts) |
| `GET /v1/doctor` | One-shot `DoctorReport` combining snapshot, invariants, same-window benchmarks, and recent events |
| `POST /v1/switch` | Zero-downtime outbound switch (`{"group":"PROXY","outbound":"tw-vless"}`) |
| `POST /v1/scene` | Activate a scene profile (`{"scene_id":"office"}`) |
| `POST /v1/tun` | Toggle TUN configuration transactionally (`{"enabled":true}`) |
| `POST /v1/trace` | Rule match & waterfall timing trace (`{"domain":"api.github.com","live":false}`) |
| `POST /v1/bench` | Concurrent same-window benchmark across all exits |
| `GET /v1/config` | Returns active YAML, compiled `sing-box` JSON, validation checks, and revision number |
| `POST /v1/config/validate` | Dry-run compile + invariant checks + unified diff |
| `POST /v1/config/apply` | Transactional apply with optional `dry_run` and automatic rollback |
| `POST /v1/config/rollback` | Restore a historical revision by number |
| `GET /v1/revisions` | Revision ledger history |
| `GET /v1/events` | Structured operational event log |
| `GET /v1/prefs` & `PUT /v1/prefs` | Persisted UI preferences (`theme`, `font`, `language`) |
