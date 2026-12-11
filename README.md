<p align="center">
  <img src="build/appicon.svg" width="112" alt="Vane icon" />
</p>

<h1 align="center">Vane</h1>

<p align="center">
  <b>Calm, observable network routing console and CLI powered by <code>sing-box</code> — for macOS and Windows.</b><br/>
  Built with Go, Wails v3, React, Kubai Icons, and an isolated daemon architecture designed for zero-downtime changes and coding agents.
</p>

## Screenshots

<table>
  <tr>
    <td width="68%" align="center">
      <img src="docs/screenshots/topology-light.png" alt="Vane Topology (Light · System Font)" /><br/>
      <sub><b>Live Topology (Light · System)</b> — Frameless routing rails with inline latency sparklines</sub>
    </td>
    <td width="32%" align="center">
      <img src="docs/screenshots/popover-light.png" alt="Vane Menubar Popover (Light)" /><br/>
      <sub><b>Menubar Popover</b> — Live throughput horizon &amp; 0ms policy switchboard</sub>
    </td>
  </tr>
  <tr>
    <td width="68%" align="center">
      <img src="docs/screenshots/topology-dark-zh-geist.png" alt="Vane Topology (Dark · Geist · 中文)" /><br/>
      <sub><b>Dark Mode · Geist Typography · 中文 i18n</b></sub>
    </td>
    <td width="32%" align="center">
      <img src="docs/screenshots/popover-dark-zh-geist.png" alt="Vane Menubar Popover (Dark · Geist)" /><br/>
      <sub><b>Menubar Popover (Dark · Geist)</b></sub>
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
- **Single Source of Truth Compiler**: Compiles a declarative YAML file (`Base + Scene + Nodes + Rules`) into deterministic `sing-box` 1.11+ JSON — eliminating stacked JS overrides and out-of-sync config files.
- **Invariant Guards & Zero-Downtime Apply**: Every candidate change runs structural & safety invariant assertions (TUN CIDR isolation against corporate SDP/Tailscale pools, Reality uTLS fingerprint enforcement, label-aligned FakeIP filters, proxy server loop guards), previews a unified diff, applies seamlessly, runs post-apply probes, and **automatically rolls back** on failure.
- **Frameless Live Topology & Original Menubar Popover**: A borderless architectural topology canvas paired with a compact routing-horizon popover for 0ms node switching, scene toggling, and live throughput monitoring.
- **CLI-First for Humans & AI Agents (`vane`)**: Every operational command emits crisp human tables or strict `--json` output over local IPC (`unix://` on macOS, `tcp://127.0.0.1` on Windows).
- **Multi-Network & i18n Ready**: Built-in scene profiles (`Home`, `Office · Corp VPN`, `Public Wi-Fi`), Light/Dark themes, instant `System` vs `Geist` typography switching, and full English / 中文 UI localization.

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

### Build Everything

```bash
# Build frontend
cd frontend && npm install && npm run build && cd ..

# Build daemon, CLI, and Wails v3 desktop console
go build -o bin/vaned ./cmd/vaned
go build -o bin/vane ./cmd/vane
CGO_ENABLED=1 go build -tags production -o bin/vane-desktop ./cmd/desktop
```

Or with [Task](https://taskfile.dev):

```bash
task build:all
```

### Run Safely (Isolated Mode — Zero Host Network Impact)

```bash
# Start standalone daemon in safe isolated mode
./bin/vaned --socket unix:///tmp/vane.sock

# Or launch the desktop app (connects to vaned or boots an embedded isolated daemon)
./bin/vane-desktop --socket unix:///tmp/vane.sock
```

To bind a real `sing-box` core when ready:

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
vane switch PROXY tw-vless

# Activate a scene profile
vane scene office

# Trace rule matching + DNS/TCP/TLS/TTFB waterfall for any domain
vane trace api.github.com --json
vane trace api.github.com --live --json

# Run same-window concurrent benchmark across all exit nodes
vane bench --json

# Declarative configuration lifecycle (validate -> dry-run -> apply -> rollback)
vane config show --compiled
vane config validate ./config.yaml
vane config apply ./config.yaml --dry-run
vane config apply ./config.yaml --comment "Prefer TW TCP during peak QoS"
vane history
vane config rollback 1
vane events --kind rollback --json
```

## Testing

All tests run in strict isolation using ephemeral temp directories and loopback Unix sockets — host networking, routes, and active VPNs are never modified:

```bash
go test -v ./...
```

## License

MIT
