<p align="center">
  <img src="build/appicon.png" width="128" alt="Vane icon" />
</p>

<h1 align="center">Vane</h1>

<p align="center">
  <b>Calm, observable network routing console and CLI powered by <code>sing-box</code> — for macOS and Windows.</b><br/>
  Built with Go, Wails v3, React, Geist typography, Kubai Icons, and an isolated daemon architecture designed for zero-downtime changes and coding agents.
</p>

## Screenshots

<table>
  <tr>
    <td width="68%" align="center">
      <img src="docs/screenshots/topology-light.png" alt="Vane Topology (Light)" /><br/>
      <sub><b>Live Topology (Light)</b> — Editorial telemetry, System Proxy &amp; TUN controls, and frameless routing rails</sub>
    </td>
    <td width="32%" align="center">
      <img src="docs/screenshots/popover-light.png" alt="Vane Menubar Popover (Light)" /><br/>
      <sub><b>Menubar Popover (Light)</b> — Focused latency display, System Proxy / TUN switches &amp; 0ms exit switching</sub>
    </td>
  </tr>
  <tr>
    <td width="68%" align="center">
      <img src="docs/screenshots/topology-dark.png" alt="Vane Topology (Dark)" /><br/>
      <sub><b>Live Topology (Dark)</b></sub>
    </td>
    <td width="32%" align="center">
      <img src="docs/screenshots/popover-dark.png" alt="Vane Menubar Popover (Dark)" /><br/>
      <sub><b>Menubar Popover (Dark)</b></sub>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <img src="docs/screenshots/config-light.png" alt="Declarative Config & Invariants" /><br/>
      <sub><b>Declarative Config</b> — Compiled sing-box JSON, invariant guards, diff &amp; rollback</sub>
    </td>
    <td width="50%" align="center">
      <img src="docs/screenshots/doctor-light.png" alt="Doctor & Domain Trace" /><br/>
      <sub><b>Doctor</b> — Domain waterfall trace, same-window benchmarks &amp; tunnel isolation audit</sub>
    </td>
  </tr>
</table>

---

## Why Vane

Most proxy GUIs are built around single-subscription import workflows and hide routing state inside layered overrides, Electron chrome, and opaque helper processes. Vane takes a different approach:

- **Decoupled Daemon (`vaned`)**: Manages the `sing-box` lifecycle independently of the GUI. Closing, upgrading, or restarting the desktop app never interrupts active traffic.
- **Single Source of Truth Compiler**: Compiles a declarative YAML file (`Base + Scene + Nodes + Rules`) into deterministic `sing-box` 1.11+ JSON — eliminating stacked JS overrides and out-of-sync config files. Includes a built-in Clash/Mihomo importer (`vane config import-clash`).
- **Invariant Guards & Zero-Downtime Apply**: Every candidate change runs structural & safety invariant assertions (TUN CIDR isolation against corporate SDP/Tailscale pools, Reality uTLS fingerprint enforcement, label-aligned FakeIP filters, proxy server loop guards), previews a unified diff, applies seamlessly, runs post-apply probes, and **automatically rolls back** on failure.
- **Focused Menubar Popover & Frameless Topology**: High-contrast Geist display metrics, direct System Proxy & TUN toggles, and borderless architectural routing rails with inline latency sparklines.
- **Native macOS Polish**: Hidden-titlebar dragging, aligned native traffic lights without `NSToolbar` corner inflation, 120Hz ProMotion WebView support, zero-flicker launch reveal, and local macOS code signing.
- **CLI-First for Humans & AI Agents (`vane`)**: Every operational command emits crisp human tables or strict `--json` output over local IPC (`unix://` on macOS, `tcp://127.0.0.1` on Windows).
- **Multi-Scene & i18n Ready**: Scene profiles (`Home`, `Office`, `Travel`), Light / Dark / System themes, and full English / 中文 localization.

## Architecture

```text
[ Wails v3 Desktop + Menubar ]      [ vane CLI (--json) ]
              │                               │
              └───── Local IPC (Unix / TCP) ──┘
                              │
                   [ vaned Core Daemon ]
                     ├── Declarative Compiler & Invariant Checker
                     ├── Transactional Apply + Watchdog Rollback
                     ├── SQLite Revision Ledger & Event Log
                     ├── Read-Only OS Interface / Tunnel Observer
                     └── sing-box Engine (or Safe Isolated Engine)
```

Shared core packages under `internal/` (`model`, `config`, `store`, `probe`, `engine`) have zero desktop or GUI dependencies, keeping the core cleanly reusable for future mobile (`gomobile` / iOS `NEPacketTunnelProvider`) targets. See [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) for full details.

## Quick Start

### Prerequisites

- Go 1.26+
- Node.js 20+ (for building the frontend)
- Optional: `sing-box` 1.11+ on `PATH` for live traffic routing (without `--sing-box`, Vane runs in **safe isolated mode** that never modifies host routes, DNS, or TUN interfaces).

### Build & Sign macOS App Bundle

```bash
# Builds frontend, vane, vaned, and signed bin/Vane.app
./scripts/build-macos-app.sh
```

The signing script resolves your local signing identity automatically in order: `VANE_SIGN_IDENTITY` -> `APPLE_SIGNING_IDENTITY` -> `MACOS_SIGN_IDENTITY` -> `~/.config/macos-codesign/identity` -> ad-hoc `-`.

Or with [Task](https://taskfile.dev):

```bash
task build:macos
```

### Demo Mode & Screenshots

Launch Vane in an ephemeral `--demo` sandbox with clean synthetic data (zero personal config or host network exposure):

```bash
# Interactive desktop preview with synthetic demo data
./bin/Vane.app/Contents/MacOS/Vane --demo

# Regenerate all Retina screenshots cleanly
./scripts/capture-screenshots.sh
```

### Import an Existing Clash / Mihomo Config

```bash
# Safe coexistence mode (shifts ports to 17890 / 19090 and keeps TUN & System Proxy off)
./bin/vane config import-clash /path/to/clash/config.yaml \
  --out "$HOME/Library/Application Support/Vane/config.yaml"
```

### Run with `sing-box`

```bash
./bin/vaned --sing-box $(which sing-box)
```

## CLI Reference (Agent-Friendly)

Every command accepts `--json` for deterministic structured output and `--socket` to target any daemon instance:

```bash
# Snapshot active scene, interfaces, policy groups, and exit RTT
vane status --json

# One-shot full diagnostic report (invariants + same-window benchmark + events)
vane doctor --json

# Switch a policy group exit with 0ms interruption
vane switch PROXY tokyo-vless

# Toggle System Proxy or TUN mode transactionally
vane proxy on
vane tun off

# Activate a scene profile
vane scene office

# Trace rule matching + DNS/TCP/TLS/TTFB waterfall for any domain
vane trace api.github.com --json
vane trace api.github.com --live --json

# Run same-window concurrent benchmark across all exit nodes
vane bench --json

# Declarative configuration lifecycle (import -> validate -> dry-run -> apply -> rollback)
vane config import-clash ./clash.yaml --out ./vane.yaml
vane config show --compiled
vane config validate ./vane.yaml
vane config apply ./vane.yaml --dry-run
vane config apply ./vane.yaml --comment "Prefer TCP exit during peak QoS"
vane history
vane config rollback 1
vane events --kind rollback --json
```

## Testing

All tests run in strict isolation using ephemeral temp directories and loopback Unix sockets — host networking, routes, and active VPNs are never modified:

```bash
CGO_ENABLED=1 go test -v -count=1 ./...
```

## License

MIT
