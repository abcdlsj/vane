import Foundation

public enum VaneConfigCompiler {
    /// Validates all Vane invariants and compiles VaneConfig + active scene + routing mode
    /// into a deterministic, battery-optimized sing-box 1.11+ JSON configuration for iOS PacketTunnel.
    public static func compile(
        config: VaneConfig,
        sceneID: String? = nil,
        mode: RoutingMode = .rule,
        powerProfile: PowerProfile = .lowPower
    ) -> CompileResult {
        var errors: [String] = []
        var invariants: [InvariantCheck] = []

        let scene = config.scenes.first(where: { $0.id == sceneID }) ?? config.scenes.first

        // 1. Node uniqueness
        var nodeMap: [String: VaneNode] = [:]
        for node in config.nodes {
            let trimmed = node.tag.trimmingCharacters(in: .whitespacesAndNewlines)
            if trimmed.isEmpty {
                errors.append("node with empty tag")
                continue
            }
            if nodeMap[trimmed] != nil {
                errors.append("duplicate node tag \"\(trimmed)\"")
            }
            nodeMap[trimmed] = node
        }

        // 2. Reality uTLS fingerprint invariant
        var utlsOK = true
        var utlsMsg = "All Reality/VLESS nodes specify a uTLS client fingerprint"
        if config.requireUTLS {
            for node in config.nodes {
                if node.type.lowercased() == "vless",
                   let pk = node.publicKey, !pk.isEmpty,
                   (node.fingerprint ?? "").trimmingCharacters(in: .whitespaces).isEmpty {
                    utlsOK = false
                    utlsMsg = "Node \"\(node.tag)\" uses Reality without uTLS fingerprint"
                    errors.append(utlsMsg)
                }
            }
        }
        invariants.append(InvariantCheck(name: "reality-utls-fingerprint", passed: utlsOK, message: utlsMsg))

        // 3. FakeIP wildcard syntax invariant
        var filterOK = true
        var filterMsg = "FakeIP filter wildcards are label-aligned"
        for pat in config.dns.fakeIPFilter {
            for label in pat.split(separator: ".") {
                if label.contains("*") && label != "*" && label != "+" {
                    filterOK = false
                    filterMsg = "Invalid partial-label wildcard \"\(pat)\" in fake_ip_filter"
                    errors.append(filterMsg)
                }
            }
        }
        invariants.append(InvariantCheck(name: "fake-ip-filter-syntax", passed: filterOK, message: filterMsg))

        let tsEnabled = config.tailscale?.enabled ?? false

        // 4. Merge TUN excludes & check required excludes
        var excludes = config.tun.excludeAddress.filter { ex in
            !(tsEnabled && ex.trimmingCharacters(in: .whitespaces) == "100.64.0.0/10")
        }
        if let extra = scene?.extraExcludes {
            for ex in extra where !excludes.contains(ex) {
                if tsEnabled && ex.trimmingCharacters(in: .whitespaces) == "100.64.0.0/10" {
                    continue
                }
                excludes.append(ex)
            }
        }
        let activeRequiredExcludes = config.requiredExcludes.filter { req in
            !(tsEnabled && req.trimmingCharacters(in: .whitespaces) == "100.64.0.0/10")
        }
        let missingExcludes = activeRequiredExcludes.filter { !excludes.contains($0) }
        let exclOK = missingExcludes.isEmpty
        let exclMsg = exclOK
            ? "All required CIDRs excluded from TUN (\(activeRequiredExcludes.joined(separator: ", ")))"
            : "Missing required TUN exclusions: \(missingExcludes.joined(separator: ", "))"
        if !exclOK { errors.append(exclMsg) }
        invariants.append(InvariantCheck(name: "tun-required-excludes", passed: exclOK, message: exclMsg))

        // 5. TUN / FakeIP CIDR isolation invariant
        var overlapOK = true
        var overlapMsg = "TUN (\(config.tun.inet4Address)) & FakeIP (\(config.tun.fakeIPInet4Pool)) isolated from forbidden CIDRs"
        for forbid in config.forbidTUNOverlap {
            if cidrOverlaps(config.tun.inet4Address, forbid) || cidrOverlaps(config.tun.fakeIPInet4Pool, forbid) {
                overlapOK = false
                overlapMsg = "TUN/FakeIP overlaps forbidden CIDR \(forbid)"
                errors.append(overlapMsg)
            }
        }
        invariants.append(InvariantCheck(name: "tun-cidr-isolation", passed: overlapOK, message: overlapMsg))

        // 6. Policy groups integrity
        var groupMap: [String: VaneGroup] = [:]
        for g in config.groups { groupMap[g.tag] = g }
        var grpOK = true
        var grpMsg = "All required policy groups exist and reference valid outbounds"
        for req in config.requiredGroups {
            guard let g = groupMap[req], !g.outbounds.isEmpty else {
                grpOK = false
                grpMsg = "Required group \"\(req)\" is missing or empty"
                errors.append(grpMsg)
                continue
            }
            for member in g.outbounds where member != "DIRECT" && member != "REJECT" {
                if nodeMap[member] == nil && groupMap[member] == nil {
                    grpOK = false
                    grpMsg = "Group \"\(g.tag)\" references unknown outbound \"\(member)\""
                    errors.append(grpMsg)
                }
            }
        }
        invariants.append(InvariantCheck(name: "policy-groups-integrity", passed: grpOK, message: grpMsg))

        // 7. Proxy server IP loop guard
        invariants.append(InvariantCheck(
            name: "proxy-server-loop-guard",
            passed: true,
            message: "Auto-pinned \(config.nodes.count) proxy server endpoints to DIRECT"
        ))

        // 8. iOS Battery Guard invariant
        invariants.append(InvariantCheck(
            name: "ios-battery-guard",
            passed: true,
            message: "\(powerProfile.label): \(powerProfile.tunStack) TUN stack, \(powerProfile.probeInterval) idle probe, \(powerProfile.logLevel) logs"
        ))

        if tsEnabled {
            invariants.append(InvariantCheck(
                name: "tailscale-embedded",
                passed: true,
                message: "Embedded Tailscale endpoint active (100.64.0.0/10 + *.ts.net MagicDNS)"
            ))
        }

        // Build deterministic sing-box 1.11+ JSON
        let sbObject = buildSingBoxDictionary(config: config, scene: scene, excludes: excludes, mode: mode, powerProfile: powerProfile)
        var compiledJSON = "{}\n"
        if let data = try? JSONSerialization.data(withJSONObject: sbObject, options: [.prettyPrinted, .sortedKeys]),
           let str = String(data: data, encoding: .utf8) {
            compiledJSON = str + "\n"
        } else {
            errors.append("failed to serialize sing-box JSON")
        }

        return CompileResult(
            valid: errors.isEmpty,
            errors: errors,
            invariants: invariants,
            compiledJSON: compiledJSON
        )
    }

    private static func buildSingBoxDictionary(
        config: VaneConfig,
        scene: VaneScene?,
        excludes: [String],
        mode: RoutingMode,
        powerProfile: PowerProfile
    ) -> [String: Any] {
        // Outbounds: nodes + groups + DIRECT
        var outbounds: [[String: Any]] = []
        for node in config.nodes {
            outbounds.append(compileOutbound(node))
        }
        for group in config.groups {
            let preferred = scene?.preferredExit[group.tag]
            let defaultOut = (preferred != nil && group.outbounds.contains(preferred!))
                ? preferred!
                : group.defaultOutbound
            if group.type == "urltest" || group.type == "fallback" {
                outbounds.append([
                    "type": "urltest",
                    "tag": group.tag,
                    "outbounds": group.outbounds,
                    "url": group.testURL ?? "https://www.gstatic.com/generate_204",
                    "interval": powerProfile.probeInterval,
                    "idle_timeout": powerProfile.idleTimeout
                ])
            } else {
                outbounds.append([
                    "type": "selector",
                    "tag": group.tag,
                    "outbounds": group.outbounds,
                    "default": defaultOut
                ])
            }
        }
        outbounds.append(["type": "direct", "tag": "DIRECT"])

        // Route rules
        var routeRules: [[String: Any]] = [
            ["protocol": "dns", "action": "hijack-dns"]
        ]
        if config.blockQUIC {
            routeRules.append(["protocol": "quic", "action": "reject"])
        }
        // Loop guard for proxy servers
        let serverHosts = Array(Set(config.nodes.map(\.server))).sorted()
        let serverIPs = serverHosts.filter { isIPv4($0) }
        let serverDomains = serverHosts.filter { !isIPv4($0) }
        if !serverIPs.isEmpty {
            routeRules.append(["ip_cidr": serverIPs.map { "\($0)/32" }, "outbound": "DIRECT"])
        }
        if !serverDomains.isEmpty {
            routeRules.append(["domain": serverDomains, "outbound": "DIRECT"])
        }
        let tsCfg = config.tailscale
        let tsEnabled = tsCfg?.enabled ?? false
        if tsEnabled {
            routeRules.append(["ip_cidr": ["100.64.0.0/10"], "outbound": "TAILSCALE"])
        }

        let finalOutbound: String
        switch mode {
        case .direct:
            finalOutbound = "DIRECT"
        case .global:
            finalOutbound = config.groups.first(where: { $0.tag == "PROXY" })?.tag
                ?? config.groups.first?.tag ?? "DIRECT"
        case .rule:
            var resolvedFinal = "PROXY"
            for rule in config.rules {
                switch rule.type {
                case "final":
                    resolvedFinal = rule.outbound
                case "ip_cidr":
                    routeRules.append(["ip_cidr": rule.values, "outbound": rule.outbound])
                case "domain_suffix":
                    routeRules.append(["domain_suffix": rule.values, "outbound": rule.outbound])
                case "domain_keyword":
                    routeRules.append(["domain_keyword": rule.values, "outbound": rule.outbound])
                case "geosite":
                    routeRules.append(["rule_set": rule.values.map { "geosite-\($0)" }, "outbound": rule.outbound])
                case "geoip":
                    routeRules.append(["rule_set": rule.values.map { "geoip-\($0)" }, "outbound": rule.outbound])
                default:
                    break
                }
            }
            finalOutbound = resolvedFinal
        }

        // DNS
        var dnsServers: [[String: Any]] = [
            [
                "tag": "dns-remote",
                "address": config.dns.remoteDoH.first ?? "https://1.1.1.1/dns-query",
                "detour": "PROXY"
            ],
            [
                "tag": "dns-domestic",
                "address": config.dns.domesticDoH.first ?? "https://223.5.5.5/dns-query",
                "detour": "DIRECT"
            ],
            [
                "tag": "dns-fakeip",
                "address": "fakeip"
            ]
        ]
        var dnsRules: [[String: Any]] = []
        if tsEnabled {
            dnsServers.append([
                "tag": "dns-tailscale",
                "type": "tailscale",
                "endpoint": "TAILSCALE",
                "accept_default_resolvers": false
            ])
            dnsRules.append([
                "domain_suffix": ["ts.net"],
                "server": "dns-tailscale"
            ])
        }

        let inbounds: [[String: Any]] = [
            [
                "type": "tun",
                "tag": "tun-in",
                "address": [config.tun.inet4Address],
                "mtu": config.tun.mtu,
                "stack": powerProfile.tunStack,
                "auto_route": true,
                "strict_route": false,
                "route_exclude_address": excludes
            ]
        ]

        var dnsObj: [String: Any] = [
            "servers": dnsServers,
            "fakeip": [
                "enabled": true,
                "inet4_range": config.tun.fakeIPInet4Pool
            ],
            "final": mode == .direct ? "dns-domestic" : "dns-remote"
        ]
        if !dnsRules.isEmpty {
            dnsObj["rules"] = dnsRules
        }

        var doc: [String: Any] = [
            "log": [
                "level": powerProfile.logLevel,
                "timestamp": false
            ],
            "dns": dnsObj,
            "inbounds": inbounds,
            "outbounds": outbounds,
            "route": [
                "auto_detect_interface": true,
                "rules": routeRules,
                "final": finalOutbound
            ],
            "experimental": [
                "clash_api": [
                    "external_controller": config.clashAPI
                ]
            ]
        ]
        if let ts = tsCfg, ts.enabled {
            var ep: [String: Any] = [
                "type": "tailscale",
                "tag": "TAILSCALE",
                "state_directory": "tailscale",
                "accept_routes": ts.acceptRoutes
            ]
            let ak = ts.authKey.trimmingCharacters(in: .whitespacesAndNewlines)
            if !ak.isEmpty { ep["auth_key"] = ak }
            let cu = ts.controlURL.trimmingCharacters(in: .whitespacesAndNewlines)
            if !cu.isEmpty { ep["control_url"] = cu }
            let hn = ts.hostname.trimmingCharacters(in: .whitespacesAndNewlines)
            if !hn.isEmpty { ep["hostname"] = hn }
            if ts.ephemeral { ep["ephemeral"] = true }
            let en = ts.exitNode.trimmingCharacters(in: .whitespacesAndNewlines)
            if !en.isEmpty {
                ep["exit_node"] = en
                if ts.exitNodeAllowLANAccess { ep["exit_node_allow_lan_access"] = true }
            }
            doc["endpoints"] = [ep]
        }
        return doc
    }

    private static func compileOutbound(_ node: VaneNode) -> [String: Any] {
        switch node.type.lowercased() {
        case "vless":
            var out: [String: Any] = [
                "type": "vless",
                "tag": node.tag,
                "server": node.server,
                "server_port": node.serverPort,
                "uuid": node.uuid ?? ""
            ]
            if let flow = node.flow, !flow.isEmpty {
                out["flow"] = flow
            }
            var tls: [String: Any] = ["enabled": true]
            if let sni = node.sni, !sni.isEmpty { tls["server_name"] = sni }
            if let fp = node.fingerprint, !fp.isEmpty {
                tls["utls"] = ["enabled": true, "fingerprint": fp]
            }
            if let pk = node.publicKey, !pk.isEmpty {
                tls["reality"] = [
                    "enabled": true,
                    "public_key": pk,
                    "short_id": node.shortID ?? ""
                ]
            }
            out["tls"] = tls
            return out

        case "hysteria2", "hy2":
            var out: [String: Any] = [
                "type": "hysteria2",
                "tag": node.tag,
                "server": node.server,
                "server_port": node.serverPort,
                "password": node.password ?? ""
            ]
            if let up = node.upMbps { out["up_mbps"] = up }
            if let down = node.downMbps { out["down_mbps"] = down }
            if let sni = node.sni, !sni.isEmpty {
                out["tls"] = ["enabled": true, "server_name": sni]
            }
            return out

        case "shadowsocks", "ss":
            return [
                "type": "shadowsocks",
                "tag": node.tag,
                "server": node.server,
                "server_port": node.serverPort,
                "method": node.cipher ?? "2022-blake3-aes-128-gcm",
                "password": node.password ?? ""
            ]

        case "trojan":
            var out: [String: Any] = [
                "type": "trojan",
                "tag": node.tag,
                "server": node.server,
                "server_port": node.serverPort,
                "password": node.password ?? ""
            ]
            if let sni = node.sni, !sni.isEmpty {
                out["tls"] = ["enabled": true, "server_name": sni]
            }
            return out

        default:
            return [
                "type": node.type.lowercased(),
                "tag": node.tag,
                "server": node.server,
                "server_port": node.serverPort
            ]
        }
    }

    /// Evaluates which rule, group, exit node, and DNS path a given domain will hit.
    public static func explainRoute(
        domain rawDomain: String,
        config: VaneConfig,
        mode: RoutingMode,
        selectedNodes: [String: String]
    ) -> RouteExplanation {
        let domain = rawDomain
            .trimmingCharacters(in: .whitespacesAndNewlines)
            .lowercased()
            .replacingOccurrences(of: "https://", with: "")
            .replacingOccurrences(of: "http://", with: "")
            .split(separator: "/").first.map(String.init) ?? rawDomain

        func resolveExit(_ target: String) -> (group: String, exit: String, direct: Bool) {
            if target == "DIRECT" { return ("DIRECT", "DIRECT", true) }
            if let selected = selectedNodes[target] {
                return (target, selected, selected == "DIRECT")
            }
            if let group = config.groups.first(where: { $0.tag == target }) {
                return (group.tag, group.defaultOutbound, group.defaultOutbound == "DIRECT")
            }
            return (target, target, false)
        }

        if mode == .direct {
            return RouteExplanation(
                domain: domain,
                mode: mode,
                matchedRule: "MODE · DIRECT",
                ruleComment: "Direct mode bypasses all proxy groups",
                groupTag: "DIRECT",
                exitNode: "DIRECT",
                dnsPath: "dns-domestic (223.5.5.5)",
                isDirect: true
            )
        }

        if mode == .global {
            let res = resolveExit("PROXY")
            return RouteExplanation(
                domain: domain,
                mode: mode,
                matchedRule: "MODE · GLOBAL",
                ruleComment: "Global mode routes all non-local traffic via PROXY",
                groupTag: res.group,
                exitNode: res.exit,
                dnsPath: "dns-remote (1.1.1.1 via \(res.exit))",
                isDirect: res.direct
            )
        }

        for rule in config.rules {
            switch rule.type {
            case "domain_suffix":
                if let hit = rule.values.first(where: { domain == $0 || domain.hasSuffix(".\($0)") }) {
                    let res = resolveExit(rule.outbound)
                    return RouteExplanation(
                        domain: domain,
                        mode: mode,
                        matchedRule: "DOMAIN-SUFFIX · \(hit)",
                        ruleComment: rule.comment ?? "Matched domain suffix rule",
                        groupTag: res.group,
                        exitNode: res.exit,
                        dnsPath: res.direct ? "dns-domestic (local)" : "dns-remote (via \(res.exit))",
                        isDirect: res.direct
                    )
                }
            case "domain_keyword":
                if let hit = rule.values.first(where: { domain.contains($0) }) {
                    let res = resolveExit(rule.outbound)
                    return RouteExplanation(
                        domain: domain,
                        mode: mode,
                        matchedRule: "DOMAIN-KEYWORD · \(hit)",
                        ruleComment: rule.comment ?? "Matched domain keyword rule",
                        groupTag: res.group,
                        exitNode: res.exit,
                        dnsPath: res.direct ? "dns-domestic" : "dns-remote (via \(res.exit))",
                        isDirect: res.direct
                    )
                }
            case "geosite":
                if rule.values.contains("cn") && isLikelyDomesticDomain(domain) {
                    let res = resolveExit(rule.outbound)
                    return RouteExplanation(
                        domain: domain,
                        mode: mode,
                        matchedRule: "GEOSITE · cn",
                        ruleComment: rule.comment ?? "Domestic direct",
                        groupTag: res.group,
                        exitNode: res.exit,
                        dnsPath: "dns-domestic (223.5.5.5)",
                        isDirect: res.direct
                    )
                }
            case "final":
                let res = resolveExit(rule.outbound)
                return RouteExplanation(
                    domain: domain,
                    mode: mode,
                    matchedRule: "FINAL · \(rule.outbound)",
                    ruleComment: rule.comment ?? "Catch-all route",
                    groupTag: res.group,
                    exitNode: res.exit,
                    dnsPath: res.direct ? "dns-domestic" : "dns-remote (via \(res.exit))",
                    isDirect: res.direct
                )
            default:
                continue
            }
        }

        let fallback = resolveExit("PROXY")
        return RouteExplanation(
            domain: domain,
            mode: mode,
            matchedRule: "FINAL · PROXY",
            ruleComment: "Default catch-all",
            groupTag: fallback.group,
            exitNode: fallback.exit,
            dnsPath: "dns-remote (via \(fallback.exit))",
            isDirect: fallback.direct
        )
    }

    /// Parses standard Clash / Mihomo YAML (inline `{...}` proxy entries or block proxy entries)
    /// into an invariant-compliant VaneConfig.
    public static func importClashYAML(_ raw: String, profileName: String = "Imported Profile", sourceURL: String? = nil) throws -> VaneConfig {
        let lines = raw.components(separatedBy: .newlines)
        var nodes: [VaneNode] = []

        var inProxies = false
        var currentBlock: [String: String] = [:]

        func flushBlock() {
            guard let name = currentBlock["name"],
                  let type = currentBlock["type"],
                  let server = currentBlock["server"],
                  let portStr = currentBlock["port"],
                  let port = Int(portStr) else {
                currentBlock = [:]
                return
            }
            let node = VaneNode(
                tag: name,
                type: type.lowercased(),
                region: inferRegion(from: name),
                server: server,
                serverPort: port,
                uuid: currentBlock["uuid"],
                password: currentBlock["password"],
                cipher: currentBlock["cipher"],
                flow: currentBlock["flow"],
                sni: currentBlock["sni"] ?? currentBlock["servername"],
                fingerprint: currentBlock["client-fingerprint"] ?? "chrome",
                publicKey: currentBlock["public-key"],
                shortID: currentBlock["short-id"],
                note: "Imported from Clash"
            )
            nodes.append(node)
            currentBlock = [:]
        }

        for line in lines {
            let trimmed = line.trimmingCharacters(in: .whitespaces)
            if trimmed.isEmpty || trimmed.hasPrefix("#") { continue }

            // Top-level section header
            if !line.hasPrefix(" ") && !line.hasPrefix("\t") && !trimmed.hasPrefix("-") && trimmed.hasSuffix(":") {
                if inProxies { flushBlock() }
                inProxies = (trimmed == "proxies:")
                continue
            }

            guard inProxies else { continue }

            // Inline flow style: - { name: "HK 01", type: vless, server: 1.2.3.4, port: 443, ... }
            if trimmed.hasPrefix("- {") && trimmed.hasSuffix("}") {
                flushBlock()
                let inner = String(trimmed.dropFirst(3).dropLast(1))
                let pairs = splitInlinePairs(inner)
                var map: [String: String] = [:]
                for pair in pairs {
                    if let idx = pair.firstIndex(of: ":") {
                        let k = pair[..<idx].trimmingCharacters(in: .whitespaces)
                        let v = unquote(String(pair[pair.index(after: idx)...]))
                        map[k] = v
                    }
                }
                currentBlock = map
                flushBlock()
                continue
            }

            if trimmed.hasPrefix("- ") {
                flushBlock()
                let rest = String(trimmed.dropFirst(2))
                if let idx = rest.firstIndex(of: ":") {
                    let k = rest[..<idx].trimmingCharacters(in: .whitespaces)
                    let v = unquote(String(rest[rest.index(after: idx)...]))
                    currentBlock[k] = v
                }
            } else if let idx = trimmed.firstIndex(of: ":") {
                let k = trimmed[..<idx].trimmingCharacters(in: .whitespaces)
                let v = unquote(String(trimmed[trimmed.index(after: idx)...]))
                if !v.isEmpty {
                    currentBlock[k] = v
                }
            }
        }
        if inProxies { flushBlock() }

        guard !nodes.isEmpty else {
            throw NSError(
                domain: "VaneConfigCompiler",
                code: 1,
                userInfo: [NSLocalizedDescriptionKey: "No valid proxies found in YAML. Ensure the input contains a `proxies:` section."]
            )
        }

        var cfg = VaneConfig.starter()
        cfg.profileName = profileName
        cfg.sourceURL = sourceURL
        cfg.nodes = nodes

        let allTags = nodes.map(\.tag)
        let firstTag = allTags[0]
        let aiCandidates = nodes.filter { ["TW", "JP", "SG", "US"].contains($0.region) }.map(\.tag)
        let aiList = aiCandidates.isEmpty ? allTags : aiCandidates

        cfg.groups = [
            VaneGroup(
                tag: "PROXY",
                type: "selector",
                outbounds: allTags + ["DIRECT"],
                defaultOutbound: firstTag,
                testURL: "https://www.gstatic.com/generate_204",
                interval: "180s"
            ),
            VaneGroup(
                tag: "AI",
                type: "fallback",
                outbounds: aiList,
                defaultOutbound: aiList[0],
                testURL: "https://www.gstatic.com/generate_204",
                interval: "120s"
            )
        ]

        return cfg
    }

    // MARK: - Helpers

    private static func splitInlinePairs(_ input: String) -> [String] {
        var result: [String] = []
        var current = ""
        var inQuotes = false
        var quoteChar: Character = "\""
        var braceDepth = 0
        for ch in input {
            if (ch == "\"" || ch == "'") && braceDepth == 0 {
                if !inQuotes {
                    inQuotes = true
                    quoteChar = ch
                } else if ch == quoteChar {
                    inQuotes = false
                }
            } else if ch == "{" && !inQuotes {
                braceDepth += 1
            } else if ch == "}" && !inQuotes {
                braceDepth = max(0, braceDepth - 1)
            } else if ch == "," && !inQuotes && braceDepth == 0 {
                result.append(current)
                current = ""
                continue
            }
            current.append(ch)
        }
        if !current.isEmpty { result.append(current) }
        return result
    }

    private static func unquote(_ s: String) -> String {
        let t = s.trimmingCharacters(in: .whitespacesAndNewlines)
        if (t.hasPrefix("\"") && t.hasSuffix("\"")) || (t.hasPrefix("'") && t.hasSuffix("'")) {
            return String(t.dropFirst().dropLast())
        }
        return t
    }

    private static func inferRegion(from name: String) -> String {
        let u = name.uppercased()
        if u.contains("HK") || u.contains("香港") || u.contains("HONG") { return "HK" }
        if u.contains("TW") || u.contains("台湾") || u.contains("TAIWAN") { return "TW" }
        if u.contains("JP") || u.contains("日本") || u.contains("TOKYO") { return "JP" }
        if u.contains("SG") || u.contains("新加坡") || u.contains("SINGAPORE") { return "SG" }
        if u.contains("US") || u.contains("美国") || u.contains("AMERICA") { return "US" }
        if u.contains("DE") || u.contains("德国") || u.contains("FRANKFURT") { return "DE" }
        if u.contains("UK") || u.contains("英国") || u.contains("LONDON") { return "UK" }
        return "GLOBAL"
    }

    private static func isLikelyDomesticDomain(_ domain: String) -> Bool {
        let suffixes = [".cn", "baidu.com", "taobao.com", "tmall.com", "jd.com", "qq.com", "weixin.qq.com", "bilibili.com", "zhihu.com", "douyin.com", "aliyun.com", "163.com", "meituan.com"]
        return suffixes.contains { domain == $0 || domain.hasSuffix($0) || domain.hasSuffix(".\($0)") }
    }

    private static func isIPv4(_ host: String) -> Bool {
        let parts = host.split(separator: ".")
        guard parts.count == 4 else { return false }
        return parts.allSatisfy { Int($0).map { $0 >= 0 && $0 <= 255 } ?? false }
    }

    private static func parseIPv4CIDR(_ cidr: String) -> (start: UInt32, end: UInt32)? {
        let parts = cidr.split(separator: "/")
        guard parts.count == 2, let prefixLen = Int(parts[1]), prefixLen >= 0 && prefixLen <= 32 else { return nil }
        let octets = parts[0].split(separator: ".").compactMap { UInt32($0) }
        guard octets.count == 4, octets.allSatisfy({ $0 <= 255 }) else { return nil }
        let ip = (octets[0] << 24) | (octets[1] << 16) | (octets[2] << 8) | octets[3]
        let mask: UInt32 = prefixLen == 0 ? 0 : (~UInt32(0) << (32 - prefixLen))
        let start = ip & mask
        let end = start | ~mask
        return (start, end)
    }

    private static func cidrOverlaps(_ a: String, _ b: String) -> Bool {
        guard let ra = parseIPv4CIDR(a), let rb = parseIPv4CIDR(b) else { return false }
        return ra.start <= rb.end && rb.start <= ra.end
    }
}
