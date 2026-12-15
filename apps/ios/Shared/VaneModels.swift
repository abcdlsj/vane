import Foundation

public enum RoutingMode: String, Codable, CaseIterable, Identifiable, Sendable {
    case rule = "rule"
    case global = "global"
    case direct = "direct"

    public var id: String { rawValue }

    public var label: String {
        switch self {
        case .rule: return "Rule"
        case .global: return "Global"
        case .direct: return "Direct"
        }
    }

    public var subtitle: String {
        switch self {
        case .rule: return "Split CN / Global / AI"
        case .global: return "All traffic via PROXY"
        case .direct: return "Bypass all proxies"
        }
    }
}

public enum PowerProfile: String, Codable, CaseIterable, Identifiable, Sendable {
    case lowPower = "low_power"
    case balanced = "balanced"

    public var id: String { rawValue }

    public var label: String {
        switch self {
        case .lowPower: return "Low Power"
        case .balanced: return "Balanced"
        }
    }

    public var probeInterval: String {
        switch self {
        case .lowPower: return "15m"
        case .balanced: return "5m"
        }
    }

    public var idleTimeout: String {
        switch self {
        case .lowPower: return "15m"
        case .balanced: return "10m"
        }
    }

    public var tunStack: String {
        // System stack offloads TCP state machine to iOS kernel (~40-60% lower CPU/battery than gVisor).
        "system"
    }

    public var logLevel: String {
        switch self {
        case .lowPower: return "error"
        case .balanced: return "warn"
        }
    }

    public var summary: String {
        switch self {
        case .lowPower: return "system TUN · 15m idle probe · minimal wakeups"
        case .balanced: return "system TUN · 5m probe · warn logs"
        }
    }
}

public struct WidgetStateSnapshot: Codable, Sendable {
    public var isConnected: Bool
    public var routingMode: RoutingMode
    public var activeExitTag: String
    public var activeExitRegion: String
    public var activeExitRTT: Int?
    public var proxyNode: String
    public var aiNode: String
    public var powerProfile: PowerProfile
    public var updatedAt: Date

    public static let placeholder = WidgetStateSnapshot(
        isConnected: true,
        routingMode: .rule,
        activeExitTag: "tw-vless",
        activeExitRegion: "TW",
        activeExitRTT: 42,
        proxyNode: "tw-vless",
        aiNode: "tw-hy2",
        powerProfile: .lowPower,
        updatedAt: Date()
    )
}

public enum VaneThemePreference: String, Codable, CaseIterable, Identifiable, Sendable {
    case system
    case light
    case dark

    public var id: String { rawValue }

    public var label: String {
        switch self {
        case .system: return "System"
        case .light: return "Light"
        case .dark: return "Dark"
        }
    }
}

public enum NodeHealth: String, Codable, Sendable {
    case unknown
    case healthy
    case degraded
    case error
}

public struct VaneNode: Codable, Identifiable, Hashable, Sendable {
    public var id: String { tag }
    public var tag: String
    public var type: String // vless, hysteria2, shadowsocks, trojan, vmess
    public var region: String
    public var server: String
    public var serverPort: Int
    public var uuid: String?
    public var password: String?
    public var cipher: String?
    public var flow: String?
    public var sni: String?
    public var fingerprint: String?
    public var publicKey: String?
    public var shortID: String?
    public var upMbps: Int?
    public var downMbps: Int?
    public var note: String?

    public var protocolBadge: String {
        switch type.lowercased() {
        case "hysteria2", "hy2": return "HY2"
        case "shadowsocks", "ss": return "SS"
        case "vless": return "VLESS"
        case "trojan": return "TROJAN"
        case "vmess": return "VMESS"
        default: return type.uppercased()
        }
    }
}

public struct VaneGroup: Codable, Identifiable, Hashable, Sendable {
    public var id: String { tag }
    public var tag: String
    public var type: String // selector, fallback, urltest
    public var outbounds: [String]
    public var defaultOutbound: String
    public var testURL: String?
    public var interval: String?
}

public struct VaneRule: Codable, Identifiable, Hashable, Sendable {
    public var id: String { "\(type):\(values.joined(separator: ","))->\(outbound)" }
    public var type: String // ip_cidr, domain_suffix, domain_keyword, geosite, geoip, final
    public var values: [String]
    public var outbound: String
    public var comment: String?
}

public struct VaneScene: Codable, Identifiable, Hashable, Sendable {
    public var id: String
    public var name: String
    public var ssids: [String]
    public var extraExcludes: [String]
    public var preferredExit: [String: String]
}

public struct VaneTUNConfig: Codable, Hashable, Sendable {
    public var inet4Address: String
    public var mtu: Int
    public var stack: String
    public var fakeIPInet4Pool: String
    public var excludeAddress: [String]
}

public struct VaneDNSConfig: Codable, Hashable, Sendable {
    public var domesticDoH: [String]
    public var remoteDoH: [String]
    public var fakeIPFilter: [String]
}

public struct VaneTailscaleConfig: Codable, Hashable, Sendable {
    public var enabled: Bool
    public var authKey: String
    public var controlURL: String
    public var hostname: String
    public var acceptRoutes: Bool
    public var exitNode: String
    public var exitNodeAllowLANAccess: Bool
    public var ephemeral: Bool

    public init(
        enabled: Bool = false,
        authKey: String = "",
        controlURL: String = "",
        hostname: String = "",
        acceptRoutes: Bool = true,
        exitNode: String = "",
        exitNodeAllowLANAccess: Bool = true,
        ephemeral: Bool = false
    ) {
        self.enabled = enabled
        self.authKey = authKey
        self.controlURL = controlURL
        self.hostname = hostname
        self.acceptRoutes = acceptRoutes
        self.exitNode = exitNode
        self.exitNodeAllowLANAccess = exitNodeAllowLANAccess
        self.ephemeral = ephemeral
    }
}

public struct VaneConfig: Codable, Hashable, Sendable {
    public var version: Int
    public var profileName: String
    public var sourceURL: String?
    public var clashAPI: String
    public var mixedPort: Int
    public var logLevel: String
    public var blockQUIC: Bool
    public var tun: VaneTUNConfig
    public var dns: VaneDNSConfig
    public var tailscale: VaneTailscaleConfig?
    public var scenes: [VaneScene]
    public var nodes: [VaneNode]
    public var groups: [VaneGroup]
    public var rules: [VaneRule]
    public var requiredExcludes: [String]
    public var requiredGroups: [String]
    public var forbidTUNOverlap: [String]
    public var requireUTLS: Bool

    public static func starter() -> VaneConfig {
        VaneConfig(
            version: 1,
            profileName: "Vane Default",
            sourceURL: nil,
            clashAPI: "127.0.0.1:19090",
            mixedPort: 17890,
            logLevel: "warn",
            blockQUIC: true,
            tun: VaneTUNConfig(
                inet4Address: "198.19.0.1/30",
                mtu: 1500,
                stack: "mixed",
                fakeIPInet4Pool: "198.19.0.1/16",
                excludeAddress: [
                    "10.0.0.0/8",
                    "172.16.0.0/12",
                    "192.168.0.0/16",
                    "100.64.0.0/10",
                    "198.18.0.0/16"
                ]
            ),
            dns: VaneDNSConfig(
                domesticDoH: ["https://223.5.5.5/dns-query", "https://120.53.53.53/dns-query"],
                remoteDoH: ["https://1.1.1.1/dns-query", "https://8.8.8.8/dns-query"],
                fakeIPFilter: ["*.lan", "*.local", "*.ts.net", "time.*.com", "ntp.*.com"]
            ),
            tailscale: VaneTailscaleConfig(),
            scenes: [
                VaneScene(
                    id: "home",
                    name: "Home",
                    ssids: [],
                    extraExcludes: [],
                    preferredExit: ["PROXY": "tw-vless", "AI": "tw-hy2"]
                ),
                VaneScene(
                    id: "office",
                    name: "Office · Corp VPN",
                    ssids: ["Corp-5G"],
                    extraExcludes: ["198.18.0.0/16", "10.23.192.0/18"],
                    preferredExit: ["PROXY": "tw-vless", "AI": "tw-vless"]
                ),
                VaneScene(
                    id: "public",
                    name: "Public Wi-Fi",
                    ssids: ["Hotel", "Airport"],
                    extraExcludes: [],
                    preferredExit: ["PROXY": "hk-vless", "AI": "tw-vless"]
                )
            ],
            nodes: [
                VaneNode(
                    tag: "tw-vless",
                    type: "vless",
                    region: "TW",
                    server: "203.0.113.10",
                    serverPort: 8443,
                    uuid: "00000000-0000-4000-8000-000000000001",
                    flow: "xtls-rprx-vision",
                    sni: "www.bing.com",
                    fingerprint: "chrome",
                    publicKey: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
                    shortID: "1a2b3c4d",
                    note: "Peak-hour QoS resistant TCP"
                ),
                VaneNode(
                    tag: "tw-hy2",
                    type: "hysteria2",
                    region: "TW",
                    server: "203.0.113.10",
                    serverPort: 36906,
                    password: "example-hy2-password",
                    sni: "www.bing.com",
                    upMbps: 50,
                    downMbps: 100,
                    note: "Low-latency UDP AI primary"
                ),
                VaneNode(
                    tag: "hk-vless",
                    type: "vless",
                    region: "HK",
                    server: "203.0.113.20",
                    serverPort: 8443,
                    uuid: "00000000-0000-4000-8000-000000000002",
                    flow: "xtls-rprx-vision",
                    sni: "www.apple.com",
                    fingerprint: "chrome",
                    publicKey: "BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB",
                    shortID: "5e6f7a8b",
                    note: "Lowest off-peak RTT"
                ),
                VaneNode(
                    tag: "hk-hy2",
                    type: "hysteria2",
                    region: "HK",
                    server: "203.0.113.21",
                    serverPort: 28566,
                    password: "example-hy2-hk-password",
                    sni: "www.apple.com",
                    upMbps: 50,
                    downMbps: 100,
                    note: "UDP burst"
                ),
                VaneNode(
                    tag: "jp-vless",
                    type: "vless",
                    region: "JP",
                    server: "198.51.100.42",
                    serverPort: 443,
                    uuid: "00000000-0000-4000-8000-000000000003",
                    flow: "xtls-rprx-vision",
                    sni: "www.yahoo.co.jp",
                    fingerprint: "chrome",
                    publicKey: "CCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCC",
                    shortID: "9c0d1e2f",
                    note: "Tokyo low jitter"
                ),
                VaneNode(
                    tag: "sg-vless",
                    type: "vless",
                    region: "SG",
                    server: "198.51.100.69",
                    serverPort: 8443,
                    uuid: "00000000-0000-4000-8000-000000000004",
                    flow: "xtls-rprx-vision",
                    sni: "www.cloudflare.com",
                    fingerprint: "chrome",
                    publicKey: "DDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDD",
                    shortID: "4e5f6a7b",
                    note: "Singapore backup"
                )
            ],
            groups: [
                VaneGroup(
                    tag: "PROXY",
                    type: "selector",
                    outbounds: ["tw-vless", "tw-hy2", "hk-vless", "hk-hy2", "jp-vless", "sg-vless", "DIRECT"],
                    defaultOutbound: "tw-vless",
                    testURL: "https://www.gstatic.com/generate_204",
                    interval: "180s"
                ),
                VaneGroup(
                    tag: "AI",
                    type: "fallback",
                    outbounds: ["tw-hy2", "tw-vless", "jp-vless", "sg-vless"],
                    defaultOutbound: "tw-hy2",
                    testURL: "https://www.gstatic.com/generate_204",
                    interval: "120s"
                )
            ],
            rules: [
                VaneRule(type: "ip_cidr", values: ["198.18.0.0/16", "100.64.0.0/10"], outbound: "DIRECT", comment: "Isolate SDP & Tailscale"),
                VaneRule(type: "domain_suffix", values: ["lan", "local", "ts.net"], outbound: "DIRECT", comment: "Local & mesh domains"),
                VaneRule(type: "domain_suffix", values: ["openai.com", "chatgpt.com", "anthropic.com", "claude.ai", "google.com", "googleapis.com", "gstatic.com", "antigravity.google"], outbound: "AI", comment: "Fixed region AI egress"),
                VaneRule(type: "geosite", values: ["cn"], outbound: "DIRECT", comment: "Domestic direct"),
                VaneRule(type: "geosite", values: ["geolocation-!cn"], outbound: "PROXY", comment: "Global proxy"),
                VaneRule(type: "geoip", values: ["cn"], outbound: "DIRECT", comment: "Domestic IP fallback"),
                VaneRule(type: "final", values: [], outbound: "PROXY", comment: "Catch-all")
            ],
            requiredExcludes: ["198.18.0.0/16", "100.64.0.0/10"],
            requiredGroups: ["PROXY", "AI"],
            forbidTUNOverlap: ["198.18.0.0/16"],
            requireUTLS: true
        )
    }
}

public struct InvariantCheck: Codable, Identifiable, Hashable, Sendable {
    public var id: String { name }
    public var name: String
    public var passed: Bool
    public var message: String
}

public struct CompileResult: Codable, Hashable, Sendable {
    public var valid: Bool
    public var errors: [String]
    public var invariants: [InvariantCheck]
    public var compiledJSON: String
}

public struct RouteExplanation: Identifiable, Hashable, Sendable {
    public var id: String { "\(domain):\(matchedRule):\(exitNode)" }
    public var domain: String
    public var mode: RoutingMode
    public var matchedRule: String
    public var ruleComment: String
    public var groupTag: String
    public var exitNode: String
    public var dnsPath: String
    public var isDirect: Bool
}

public struct ConnectionEvent: Codable, Identifiable, Hashable, Sendable {
    public var id: UUID
    public var timestamp: Date
    public var host: String
    public var port: Int
    public var network: String // TCP / UDP
    public var ruleBadge: String // AI / PROXY / DIRECT
    public var matchedRule: String
    public var exitNode: String
    public var upBytes: Int64
    public var downBytes: Int64
    public var rttMs: Int?
}

public struct TrafficPoint: Identifiable, Hashable, Sendable {
    public var id: Int
    public var upBps: Double
    public var downBps: Double
}

public struct TunnelStatusSnapshot: Codable, Sendable {
    public var running: Bool
    public var libboxLinked: Bool
    public var mode: RoutingMode
    public var memoryBytes: UInt64
    public var updatedAt: Date
    public var lastError: String?
}

public enum TunnelIPCCommand: String, Codable, Sendable {
    case status
    case reloadConfig
    case selectNode
    case setMode
}

public struct TunnelIPCRequest: Codable, Sendable {
    public var command: TunnelIPCCommand
    public var group: String?
    public var node: String?
    public var mode: RoutingMode?
}
