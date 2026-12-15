import XCTest
@testable import Vane

final class VaneConfigCompilerTests: XCTestCase {
    func testStarterConfigCompilesCleanlyWithAllInvariantsPassing() throws {
        let cfg = VaneConfig.starter()
        let result = VaneConfigCompiler.compile(config: cfg, sceneID: "home", mode: .rule)

        XCTAssertTrue(result.valid, "Starter config should be valid, errors: \(result.errors)")
        XCTAssertTrue(result.errors.isEmpty)
        XCTAssertEqual(result.invariants.count, 7)
        XCTAssertTrue(result.invariants.allSatisfy(\.passed))

        let data = try XCTUnwrap(result.compiledJSON.data(using: .utf8))
        let json = try XCTUnwrap(try JSONSerialization.jsonObject(with: data) as? [String: Any])
        XCTAssertNotNil(json["inbounds"])
        XCTAssertNotNil(json["outbounds"])
        XCTAssertNotNil(json["route"])
        XCTAssertNotNil(json["experimental"])
    }

    func testRealityWithoutUTLSFailsInvariant() {
        var cfg = VaneConfig.starter()
        cfg.nodes[0].fingerprint = ""
        let result = VaneConfigCompiler.compile(config: cfg)

        XCTAssertFalse(result.valid)
        let check = result.invariants.first(where: { $0.name == "reality-utls-fingerprint" })
        XCTAssertEqual(check?.passed, false)
    }

    func testTUNOverlapWithForbiddenCIDRFailsInvariant() {
        var cfg = VaneConfig.starter()
        cfg.tun.inet4Address = "198.18.0.1/30"
        let result = VaneConfigCompiler.compile(config: cfg)

        XCTAssertFalse(result.valid)
        let check = result.invariants.first(where: { $0.name == "tun-cidr-isolation" })
        XCTAssertEqual(check?.passed, false)
    }

    func testClashYAMLImportInlineAndBlockSyntax() throws {
        let yaml = """
        mixed-port: 7890
        proxies:
          - { name: "HK 01", type: vless, server: 203.0.113.50, port: 443, uuid: "11111111-1111-4111-8111-111111111111", sni: "www.apple.com", client-fingerprint: chrome }
          - name: "TW AI 02"
            type: hysteria2
            server: 203.0.113.51
            port: 36906
            password: "secret"
            sni: "www.bing.com"
        proxy-groups:
          - name: PROXY
            type: select
            proxies:
              - "HK 01"
              - "TW AI 02"
        """

        let imported = try VaneConfigCompiler.importClashYAML(yaml, profileName: "Test Sub")
        XCTAssertEqual(imported.profileName, "Test Sub")
        XCTAssertEqual(imported.nodes.count, 2)
        XCTAssertEqual(imported.nodes[0].region, "HK")
        XCTAssertEqual(imported.nodes[1].region, "TW")

        let compiled = VaneConfigCompiler.compile(config: imported)
        XCTAssertTrue(compiled.valid, "Imported Clash config should compile cleanly: \(compiled.errors)")
    }

    func testExplainRouteMatchesExpectedTargets() {
        let cfg = VaneConfig.starter()
        let selected = ["PROXY": "tw-vless", "AI": "tw-hy2"]

        let aiExp = VaneConfigCompiler.explainRoute(domain: "api.anthropic.com", config: cfg, mode: .rule, selectedNodes: selected)
        XCTAssertEqual(aiExp.groupTag, "AI")
        XCTAssertEqual(aiExp.exitNode, "tw-hy2")
        XCTAssertFalse(aiExp.isDirect)

        let cnExp = VaneConfigCompiler.explainRoute(domain: "taobao.com", config: cfg, mode: .rule, selectedNodes: selected)
        XCTAssertEqual(cnExp.groupTag, "DIRECT")
        XCTAssertTrue(cnExp.isDirect)

        let directModeExp = VaneConfigCompiler.explainRoute(domain: "api.anthropic.com", config: cfg, mode: .direct, selectedNodes: selected)
        XCTAssertTrue(directModeExp.isDirect)

        let globalModeExp = VaneConfigCompiler.explainRoute(domain: "taobao.com", config: cfg, mode: .global, selectedNodes: selected)
        XCTAssertEqual(globalModeExp.groupTag, "PROXY")
        XCTAssertEqual(globalModeExp.exitNode, "tw-vless")
    }

    func testLowPowerProfileCompilesBatteryOptimizedSingBoxConfig() throws {
        let cfg = VaneConfig.starter()
        let result = VaneConfigCompiler.compile(config: cfg, sceneID: "home", mode: .rule, powerProfile: .lowPower)
        XCTAssertTrue(result.valid)

        let data = try XCTUnwrap(result.compiledJSON.data(using: .utf8))
        let json = try XCTUnwrap(try JSONSerialization.jsonObject(with: data) as? [String: Any])

        let log = try XCTUnwrap(json["log"] as? [String: Any])
        XCTAssertEqual(log["level"] as? String, "error")

        let inbounds = try XCTUnwrap(json["inbounds"] as? [[String: Any]])
        XCTAssertEqual(inbounds.first?["stack"] as? String, "system")

        let outbounds = try XCTUnwrap(json["outbounds"] as? [[String: Any]])
        let aiGroup = try XCTUnwrap(outbounds.first(where: { ($0["tag"] as? String) == "AI" }))
        XCTAssertEqual(aiGroup["interval"] as? String, "15m")
        XCTAssertEqual(aiGroup["idle_timeout"] as? String, "15m")
    }

    func testEmbeddedTailscaleCompilation() throws {
        var cfg = VaneConfig.starter()
        cfg.tailscale = VaneTailscaleConfig(
            enabled: true,
            authKey: "tskey-auth-ios-test",
            hostname: "vane-iphone",
            acceptRoutes: true,
            exitNode: "sg-exit"
        )
        let result = VaneConfigCompiler.compile(config: cfg, sceneID: "home", mode: .rule, powerProfile: .lowPower)
        XCTAssertTrue(result.valid, "Expected embedded Tailscale config to compile cleanly: \(result.errors)")

        let data = try XCTUnwrap(result.compiledJSON.data(using: .utf8))
        let json = try XCTUnwrap(try JSONSerialization.jsonObject(with: data) as? [String: Any])

        let endpoints = try XCTUnwrap(json["endpoints"] as? [[String: Any]])
        XCTAssertEqual(endpoints.count, 1)
        XCTAssertEqual(endpoints.first?["type"] as? String, "tailscale")
        XCTAssertEqual(endpoints.first?["tag"] as? String, "TAILSCALE")
        XCTAssertEqual(endpoints.first?["hostname"] as? String, "vane-iphone")

        let inbounds = try XCTUnwrap(json["inbounds"] as? [[String: Any]])
        let excludes = try XCTUnwrap(inbounds.first?["route_exclude_address"] as? [String])
        XCTAssertFalse(excludes.contains("100.64.0.0/10"))

        let dns = try XCTUnwrap(json["dns"] as? [String: Any])
        let dnsRules = try XCTUnwrap(dns["rules"] as? [[String: Any]])
        XCTAssertEqual(dnsRules.first?["server"] as? String, "dns-tailscale")
    }
}
