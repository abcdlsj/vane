# Vane for iOS — Architecture & UI Design Spec

**Vane iOS** brings the same calm, monochrome, observable `sing-box` routing console from Vane Desktop to iPhone and iPad (iOS 17+), built natively in **SwiftUI + NetworkExtension (`NEPacketTunnelProvider`) + `Libbox.xcframework`**.

---

## 1. Visual Language (100% Parity with Vane Desktop)

- **Restrained Monochrome Studio**:
  - Light canvas `#FFFFFF` / surface `#F6F7F9` / hairline `rgba(0,0,0,0.08)` / primary ink `#111214`.
  - Dark canvas `#141416` / surface `#1C1C1F` / hairline `rgba(255,255,255,0.09)` / primary ink `#F3F4F6`.
  - **Semantic accents only for live routing telemetry**:
    - Connected / healthy latency (`< 120ms`): muted emerald (`#22C55E`)
    - Elevated latency (`120–300ms`): muted amber (`#F59E0B`)
    - Unreachable / error: muted coral (`#EF4444`)
    - Zero neon gradients, zero gaming-VPN shields, zero clutter.
- **Typography**: SF Pro (system) for UI hierarchy + SF Mono (`monospacedDigit`) for all RTT latencies (`42ms`), throughput (`1.8 MB/s`), ports, and rule matches.
- **Native iOS Feel**: Full-bleed translucent NavigationStack, tactile haptics on connect/node switch, native `.sheet` inspectors, and Dynamic Type support.

---

## 2. Information Architecture (4 Tabs)

| Tab | Symbol | Purpose | Desktop Counterpart |
|---|---|---|---|
| **Console** | `dot.radiowaves.left.and.right` | Hero power pill (`Connected / Off` + live uptime + `↑/↓` sparkline), Routing Mode segmented control (`Rule / Global / Direct`), active Node selector card, quick **Benchmark** & **Explain Route** bar | Popover + Topology Hero |
| **Nodes** | `square.grid.2x2` | Policy groups (`Proxy`, `Auto`, `AI`, etc.) with 2-column latency cards, one-tap group benchmark, latency color dot + `ms` pill, and active-node check | Topology / Outbound Groups |
| **Activity** | `waveform.path.ecg` | Live connections & DNS/route log stream with instant domain search, rule-match badge (`RULE → Proxy` / `DIRECT`), and tap-to-inspect `Explain` sheet | Live Stream + Doctor |
| **Config** | `slider.horizontal.3` | Active profile switcher, **Import** (Clash YAML URL / QR scan / AirDrop / Files / Clipboard), compiled `sing-box.json` read-only viewer, **Doctor** self-check, Theme (`System / Light / Dark`) | Config + Settings |

### iOS System Integrations
- **Control Center Toggle & Lock Screen Widget** (`WidgetKit` + `AppIntents`): One-tap connect/disconnect and active node status without opening the app.
- **On-Demand VPN Rules**: Optional auto-connect on cellular / untrusted Wi-Fi, bypass on trusted home Wi-Fi SSIDs.

---

## 3. Core Architecture & 50 MB Memory Budget

iOS enforces a strict **50 MB RAM ceiling** on `NEPacketTunnelProvider` extensions. Vane iOS splits responsibilities cleanly across two targets sharing an **App Group** (`group.dev.abcdlsj.vane`):

```
┌────────────────────────────────────────┐
│  Vane.app (SwiftUI Main App)           │
│  - Declarative YAML / Clash Importer   │
│  - Shared Vane Compiler (Go gomobile   │
│    or Libbox + VaneConfig bridge)      │
│  - Writes compiled sing-box.json to    │
│    App Group container                 │
│  - Controls tunnel via NETunnelProvider│
│    Manager + sends IPC messages        │
└──────────────────┬─────────────────────┘
                   │ App Group + sendProviderMessage / Clash API (127.0.0.1)
┌──────────────────▼─────────────────────┐
│  VaneTunnel.appex (PacketTunnelProvider)│
│  - Embeds Libbox.xcframework (sing-box)│
│  - Configures UTUN (IPv4/IPv6 + DNS)   │
│  - Runs sing-box with strict memory    │
│    guard (debug.SetMemoryLimit ~35 MiB)│
│  - Exposes loopback Clash API for live │
│    node switch, RTT probe & traffic    │
└────────────────────────────────────────┘
```

### Key Engineering Decisions
1. **Same Declarative Config Format**: Vane iOS shares the exact same `VaneConfig` YAML + Clash subscription importer + deterministic `sing-box.json` compiler as Desktop (compiled into a lightweight Go `VaneCore.xcframework` via `gomobile` alongside `Libbox.xcframework`, or calling `internal/config` directly).
2. **Zero Config Drift**: Desktop can export a QR code / `.vane.yaml` AirDrop bundle; iOS scans or imports it directly with identical rule semantics.
3. **Memory Safety inside PacketTunnel**:
   - `debug.SetMemoryLimit(36 * 1024 * 1024)` + `GOGC=30` inside the extension.
   - Ring-buffer connection/log history capped to 200 entries inside the extension; main app pulls snapshots only while foregrounded.
   - `geosite` / `geoip` use `rule_set` SRS binary format (compact mmap-friendly) instead of legacy giant `geoip.db`.

---

## 4. Phased Delivery Plan

- **Phase 1 (Core Tunnel + Console & Nodes UI)**:
  - `apps/ios/project.yml` (XcodeGen: `Vane` app + `VaneTunnel` NetworkExtension + App Group).
  - Embed `Libbox.xcframework` + `VaneCore` config compiler bridge.
  - Console tab (Connect toggle, Rule/Global/Direct, live traffic) + Nodes tab (group switch + RTT benchmark) + Config tab (Clash YAML URL / clipboard import).
- **Phase 2 (Observability & System Polish)**:
  - Activity tab (live connection stream + route Explain sheet + Doctor).
  - Control Center toggle (`ControlWidget`), Lock Screen widget, and Desktop ↔ iOS QR profile handoff.
