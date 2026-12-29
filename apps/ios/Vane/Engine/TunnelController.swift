import Foundation
import NetworkExtension
import Observation
import SwiftUI
import UIKit
import WidgetKit

enum VaneTab: String, CaseIterable, Identifiable {
    case console
    case nodes
    case activity
    case config

    var id: String { rawValue }

    var title: String {
        switch self {
        case .console: return "Console"
        case .nodes: return "Nodes"
        case .activity: return "Activity"
        case .config: return "Config"
        }
    }

    var symbol: String {
        switch self {
        case .console: return "dot.radiowaves.left.and.right"
        case .nodes: return "square.grid.2x2"
        case .activity: return "waveform.path.ecg"
        case .config: return "slider.horizontal.3"
        }
    }
}

@MainActor
@Observable
final class TunnelController {
    var selectedTab: VaneTab = .console
    var config: VaneConfig
    var compileResult: CompileResult
    var activeSceneID: String
    var routingMode: RoutingMode = .rule
    var powerProfile: PowerProfile = .lowPower
    var isSystemLowPowerMode: Bool = ProcessInfo.processInfo.isLowPowerModeEnabled
    var themePreference: VaneThemePreference = .system
    var onDemandEnabled: Bool = false
    var trustedSSIDs: [String] = ["Home-5G"]
    var isAppForeground: Bool = true

    var isConnected: Bool = false
    var isTransitioning: Bool = false
    var connectedSeconds: Int = 0
    var isProbing: Bool = false
    var statusMessage: String?
    var onLocalStateChanged: (() -> Void)?

    var selectedNodes: [String: String] = [:]
    var nodeRTTs: [String: Int] = [:]
    var nodeHealth: [String: NodeHealth] = [:]

    var trafficSeries: [TrafficPoint] = []
    var currentUpBps: Double = 0
    var currentDownBps: Double = 0
    var connections: [ConnectionEvent] = []
    var tunnelMemoryMB: Double = 14.2

    var libboxLinked: Bool {
        #if canImport(Libbox)
        return true
        #else
        return false
        #endif
    }

    var isSimulator: Bool {
        #if targetEnvironment(simulator)
        return true
        #else
        return false
        #endif
    }

    private var tunnelManager: NETunnelProviderManager?
    private var telemetryTask: Task<Void, Never>?
    private var pointCounter: Int = 0
    private var clashClient: ClashAPIClient

    init() {
        let loaded = AppGroupStore.loadConfig()
        self.config = loaded
        self.activeSceneID = loaded.scenes.first?.id ?? "home"
        let savedPower = AppGroupStore.defaults.string(forKey: "vane.powerProfile")
            .flatMap(PowerProfile.init(rawValue:)) ?? .lowPower
        self.powerProfile = savedPower
        self.compileResult = VaneConfigCompiler.compile(
            config: loaded,
            sceneID: loaded.scenes.first?.id,
            mode: .rule,
            powerProfile: savedPower
        )
        self.clashClient = ClashAPIClient(address: loaded.clashAPI)

        for group in loaded.groups {
            self.selectedNodes[group.tag] = group.defaultOutbound
        }
        AppGroupStore.saveCompiledJSON(self.compileResult.compiledJSON)

        if let savedTheme = AppGroupStore.defaults.string(forKey: "vane.theme"),
           let pref = VaneThemePreference(rawValue: savedTheme) {
            self.themePreference = pref
        }

        seedBaselineMetrics()
        if !isSimulator {
            // Start from the last state the widget showed; loadTunnelManager() then
            // confirms it against the real tunnel status, so the widget does not
            // flash "disconnected" on every launch.
            isConnected = AppGroupStore.loadWidgetState().isConnected
        }
        applyLaunchArguments()
        syncWidgetSnapshot()

        NotificationCenter.default.addObserver(
            forName: .NEVPNStatusDidChange,
            object: nil,
            queue: .main
        ) { [weak self] note in
            guard let connection = note.object as? NEVPNConnection else { return }
            let status = connection.status
            Task { @MainActor [weak self] in
                self?.applyTunnelStatus(status)
            }
        }

        NotificationCenter.default.addObserver(
            forName: .NSProcessInfoPowerStateDidChange,
            object: nil,
            queue: .main
        ) { [weak self] _ in
            Task { @MainActor [weak self] in
                guard let self else { return }
                self.isSystemLowPowerMode = ProcessInfo.processInfo.isLowPowerModeEnabled
                if self.isSystemLowPowerMode && self.powerProfile != .lowPower {
                    self.setPowerProfile(.lowPower)
                }
            }
        }

        Task {
            await loadTunnelManager()
        }
    }

    // MARK: - Computed Properties

    var primaryGroup: VaneGroup? {
        config.groups.first(where: { $0.tag == "PROXY" }) ?? config.groups.first
    }

    var activeExitTag: String {
        guard let grp = primaryGroup else { return "DIRECT" }
        return selectedNodes[grp.tag] ?? grp.defaultOutbound
    }

    var activeExitNode: VaneNode? {
        config.nodes.first(where: { $0.tag == activeExitTag })
    }

    var activeExitRTT: Int? {
        nodeRTTs[activeExitTag]
    }

    var activeSceneName: String {
        config.scenes.first(where: { $0.id == activeSceneID })?.name ?? "Home"
    }

    var preferredColorScheme: ColorScheme? {
        switch themePreference {
        case .system: return nil
        case .light: return .light
        case .dark: return .dark
        }
    }

    // MARK: - Tunnel Lifecycle

    func toggleConnection() {
        guard !isTransitioning else { return }
        let haptic = UIImpactFeedbackGenerator(style: .medium)
        haptic.impactOccurred()

        if isConnected {
            disconnect()
        } else {
            connect()
        }
    }

    func connect() {
        recompile()
        guard compileResult.valid else {
            statusMessage = compileResult.errors.first ?? "Configuration invariant failed"
            return
        }
        isTransitioning = true
        statusMessage = nil

        if isSimulator {
            Task {
                try? await Task.sleep(for: .milliseconds(220))
                self.isTransitioning = false
                self.isConnected = true
                self.connectedSeconds = max(1, self.connectedSeconds)
                self.syncWidgetSnapshot()
                self.startTelemetryLoop()
            }
            return
        }

        Task {
            do {
                let mgr = try await ensureTunnelManager()
                try mgr.connection.startVPNTunnel()
                // NEVPNStatusDidChange moves us to connected (or back to standby
                // if the extension fails); until then the button keeps spinning.
                self.applyTunnelStatus(mgr.connection.status)
            } catch {
                self.isTransitioning = false
                self.statusMessage = error.localizedDescription
            }
        }
    }

    func disconnect() {
        isTransitioning = true
        telemetryTask?.cancel()
        telemetryTask = nil

        if !isSimulator {
            tunnelManager?.connection.stopVPNTunnel()
        }

        isConnected = false
        isTransitioning = false
        connectedSeconds = 0
        currentUpBps = 0
        currentDownBps = 0
        syncWidgetSnapshot()
    }

    func setPowerProfile(_ profile: PowerProfile) {
        guard powerProfile != profile else { return }
        powerProfile = profile
        AppGroupStore.defaults.set(profile.rawValue, forKey: "vane.powerProfile")
        recompile()
        syncWidgetSnapshot()
        sendIPC(TunnelIPCRequest(command: .reloadConfig))
    }

    func updateTailscale(_ next: VaneTailscaleConfig) {
        var updated = config
        updated.tailscale = next
        config = updated
        AppGroupStore.saveConfig(updated)
        recompile()
        syncWidgetSnapshot()
        if isConnected {
            sendIPC(TunnelIPCRequest(command: .reloadConfig))
        }
        onLocalStateChanged?()
    }

    /// Stops all UI/telemetry polling immediately when the app leaves the foreground
    /// so Vane causes zero background CPU or radio wakeups.
    func handleScenePhase(_ phase: ScenePhase) {
        switch phase {
        case .active:
            isAppForeground = true
            let snap = AppGroupStore.loadWidgetState()
            if snap.routingMode != routingMode {
                routingMode = snap.routingMode
            }
            if !isSimulator, let status = tunnelManager?.connection.status {
                applyTunnelStatus(status)
            }
            if isConnected {
                startTelemetryLoop()
            }
        case .inactive, .background:
            isAppForeground = false
            telemetryTask?.cancel()
            telemetryTask = nil
            syncWidgetSnapshot()
        @unknown default:
            break
        }
    }

    func addTrustedSSID(_ ssid: String) {
        let trimmed = ssid.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty, !trustedSSIDs.contains(trimmed) else { return }
        trustedSSIDs.append(trimmed)
    }

    func removeTrustedSSID(_ ssid: String) {
        trustedSSIDs.removeAll { $0 == ssid }
    }

    func syncWidgetSnapshot() {
        let snap = WidgetStateSnapshot(
            isConnected: isConnected,
            routingMode: routingMode,
            activeExitTag: activeExitTag,
            activeExitRegion: activeExitNode?.region ?? "LOCAL",
            activeExitRTT: activeExitRTT,
            proxyNode: selectedNodes["PROXY"] ?? activeExitTag,
            aiNode: selectedNodes["AI"] ?? "tw-hy2",
            powerProfile: powerProfile,
            updatedAt: Date()
        )
        AppGroupStore.saveWidgetState(snap)
        WidgetCenter.shared.reloadAllTimelines()
        if #available(iOS 18.0, *) {
            ControlCenter.shared.reloadAllControls()
        }
    }

    func setRoutingMode(_ mode: RoutingMode) {
        guard routingMode != mode else { return }
        let haptic = UISelectionFeedbackGenerator()
        haptic.selectionChanged()
        routingMode = mode
        recompile()
        syncWidgetSnapshot()
        sendIPC(TunnelIPCRequest(command: .setMode, mode: mode))
    }

    func setScene(_ sceneID: String) {
        activeSceneID = sceneID
        if let scene = config.scenes.first(where: { $0.id == sceneID }) {
            for (grp, exit) in scene.preferredExit {
                selectedNodes[grp] = exit
            }
        }
        recompile()
        sendIPC(TunnelIPCRequest(command: .reloadConfig))
        onLocalStateChanged?()
    }

    func selectNode(_ nodeTag: String, inGroup groupTag: String) {
        let haptic = UISelectionFeedbackGenerator()
        haptic.selectionChanged()
        selectedNodes[groupTag] = nodeTag
        syncWidgetSnapshot()

        Task {
            _ = await clashClient.selectProxy(group: groupTag, node: nodeTag)
        }
        sendIPC(TunnelIPCRequest(command: .selectNode, group: groupTag, node: nodeTag))
        onLocalStateChanged?()
    }

    func setTheme(_ pref: VaneThemePreference, notifyAccount: Bool = true) {
        guard themePreference != pref else { return }
        themePreference = pref
        AppGroupStore.defaults.set(pref.rawValue, forKey: "vane.theme")
        if notifyAccount {
            onLocalStateChanged?()
        }
    }

    func runBenchmark(forGroup groupTag: String? = nil) {
        guard !isProbing else { return }
        let haptic = UIImpactFeedbackGenerator(style: .light)
        haptic.impactOccurred()
        isProbing = true

        let targetTags: [String]
        if let groupTag, let grp = config.groups.first(where: { $0.tag == groupTag }) {
            targetTags = grp.outbounds.filter { $0 != "DIRECT" && $0 != "REJECT" }
        } else {
            targetTags = config.nodes.map(\.tag)
        }

        Task {
            for tag in targetTags {
                if let liveDelay = await clashClient.probeDelay(tag: tag) {
                    nodeRTTs[tag] = liveDelay
                    nodeHealth[tag] = liveDelay <= 120 ? .healthy : (liveDelay <= 260 ? .degraded : .error)
                } else {
                    try? await Task.sleep(for: .milliseconds(70))
                    let node = config.nodes.first(where: { $0.tag == tag })
                    let simulated = simulatedRTT(for: node)
                    nodeRTTs[tag] = simulated
                    nodeHealth[tag] = simulated <= 120 ? .healthy : (simulated <= 260 ? .degraded : .error)
                }
            }
            isProbing = false
        }
    }

    func explain(domain: String) -> RouteExplanation {
        VaneConfigCompiler.explainRoute(
            domain: domain,
            config: config,
            mode: routingMode,
            selectedNodes: selectedNodes
        )
    }

    // MARK: - Config Import & Compile

    func importClashYAML(_ raw: String, name: String, sourceURL: String? = nil) throws {
        let imported = try VaneConfigCompiler.importClashYAML(raw, profileName: name, sourceURL: sourceURL)
        applyConfig(imported)
    }

    func importFromURL(_ urlString: String, name: String) async throws {
        guard let url = URL(string: urlString.trimmingCharacters(in: .whitespacesAndNewlines)) else {
            throw NSError(domain: "Vane", code: 2, userInfo: [NSLocalizedDescriptionKey: "Invalid subscription URL"])
        }
        let (data, resp) = try await URLSession.shared.data(from: url)
        guard let http = resp as? HTTPURLResponse, (200..<300).contains(http.statusCode),
              let raw = String(data: data, encoding: .utf8) else {
            throw NSError(domain: "Vane", code: 3, userInfo: [NSLocalizedDescriptionKey: "Failed to fetch subscription YAML"])
        }
        try importClashYAML(raw, name: name.isEmpty ? (url.host ?? "Subscription") : name, sourceURL: url.absoluteString)
    }

    func resetToStarterConfig() {
        applyConfig(VaneConfig.starter())
    }

    private func applyConfig(_ newConfig: VaneConfig) {
        applySyncedState(config: newConfig, activeSceneID: nil, selectedNodes: nil)
        onLocalStateChanged?()
    }

    func applySyncedState(
        config newConfig: VaneConfig,
        activeSceneID sceneOverride: String?,
        selectedNodes nodesOverride: [String: String]?
    ) {
        self.config = newConfig
        let resolvedScene = sceneOverride.flatMap { id in
            newConfig.scenes.contains(where: { $0.id == id }) ? id : nil
        } ?? newConfig.scenes.first?.id ?? "home"
        self.activeSceneID = resolvedScene

        var nextNodes: [String: String] = [:]
        for g in newConfig.groups {
            nextNodes[g.tag] = nodesOverride?[g.tag] ?? g.defaultOutbound
        }
        self.selectedNodes = nextNodes
        self.clashClient = ClashAPIClient(address: newConfig.clashAPI)
        AppGroupStore.saveConfig(newConfig)
        recompile()
        seedBaselineMetrics()
        sendIPC(TunnelIPCRequest(command: .reloadConfig))
    }

    func recompile() {
        let result = VaneConfigCompiler.compile(
            config: config,
            sceneID: activeSceneID,
            mode: routingMode,
            powerProfile: powerProfile
        )
        self.compileResult = result
        if result.valid {
            AppGroupStore.saveCompiledJSON(result.compiledJSON)
        }
    }

    // MARK: - NetworkExtension Plumbing

    /// Single place that maps the system tunnel status onto the UI. Every writer
    /// (status notifications, launch load, returning to the foreground) goes
    /// through here, so the power button, Control Center and widget never show a
    /// value the tunnel is not actually in.
    func applyTunnelStatus(_ status: NEVPNStatus) {
        switch status {
        case .connected:
            isTransitioning = false
            guard !isConnected else { return }
            isConnected = true
            statusMessage = nil
            syncWidgetSnapshot()
            startTelemetryLoop()
        case .disconnected, .invalid:
            isTransitioning = false
            guard isConnected else { return }
            isConnected = false
            telemetryTask?.cancel()
            telemetryTask = nil
            connectedSeconds = 0
            currentUpBps = 0
            currentDownBps = 0
            syncWidgetSnapshot()
        case .connecting, .reasserting:
            isTransitioning = true
        case .disconnecting:
            // disconnect() already shows standby; a system-initiated stop is
            // settled by the .disconnected that follows.
            break
        @unknown default:
            break
        }
    }

    private func loadTunnelManager() async {
        guard !isSimulator else { return }
        do {
            let managers = try await NETunnelProviderManager.loadAllFromPreferences()
            if let existing = managers.first {
                self.tunnelManager = existing
                applyTunnelStatus(existing.connection.status)
            }
        } catch {
            // Ignored until user connects
        }
    }

    private func ensureTunnelManager() async throws -> NETunnelProviderManager {
        if let existing = tunnelManager {
            try await configureOnDemand(on: existing)
            return existing
        }
        let managers = try await NETunnelProviderManager.loadAllFromPreferences()
        let manager = managers.first ?? NETunnelProviderManager()
        let proto = NETunnelProviderProtocol()
        proto.providerBundleIdentifier = AppGroupStore.tunnelBundleIdentifier
        proto.serverAddress = "Vane Routing Console"
        manager.protocolConfiguration = proto
        manager.localizedDescription = "Vane"
        manager.isEnabled = true
        try await configureOnDemand(on: manager)
        self.tunnelManager = manager
        return manager
    }

    private func configureOnDemand(on manager: NETunnelProviderManager) async throws {
        manager.isOnDemandEnabled = onDemandEnabled
        if onDemandEnabled {
            var rules: [NEOnDemandRule] = []
            if !trustedSSIDs.isEmpty {
                let disconnectRule = NEOnDemandRuleDisconnect()
                disconnectRule.ssidMatch = trustedSSIDs
                rules.append(disconnectRule)
            }
            rules.append(NEOnDemandRuleConnect())
            manager.onDemandRules = rules
        } else {
            manager.onDemandRules = nil
        }
        try await manager.saveToPreferences()
        try await manager.loadFromPreferences()
    }

    private func sendIPC(_ req: TunnelIPCRequest) {
        guard !isSimulator,
              let session = tunnelManager?.connection as? NETunnelProviderSession,
              session.status == .connected,
              let data = try? JSONEncoder().encode(req) else { return }
        try? session.sendProviderMessage(data) { _ in }
    }

    // MARK: - Telemetry & Launch Args

    private func seedBaselineMetrics() {
        for node in config.nodes {
            let rtt = simulatedRTT(for: node)
            nodeRTTs[node.tag] = rtt
            nodeHealth[node.tag] = rtt <= 120 ? .healthy : (rtt <= 260 ? .degraded : .error)
        }
        trafficSeries = (0..<28).map { i in
            let wave = sin(Double(i) * 0.42) * 320_000 + 480_000
            return TrafficPoint(id: i, upBps: wave * 0.22, downBps: max(60_000, wave))
        }
        pointCounter = trafficSeries.count

        let now = Date()
        connections = [
            ConnectionEvent(id: UUID(), timestamp: now.addingTimeInterval(-3), host: "api.anthropic.com", port: 443, network: "TCP", ruleBadge: "AI", matchedRule: "DOMAIN-SUFFIX · anthropic.com", exitNode: selectedNodes["AI"] ?? "tw-hy2", upBytes: 18_420, downBytes: 142_900, rttMs: 36),
            ConnectionEvent(id: UUID(), timestamp: now.addingTimeInterval(-9), host: "api.github.com", port: 443, network: "TCP", ruleBadge: "PROXY", matchedRule: "GEOSITE · geolocation-!cn", exitNode: selectedNodes["PROXY"] ?? "tw-vless", upBytes: 6_210, downBytes: 84_300, rttMs: 42),
            ConnectionEvent(id: UUID(), timestamp: now.addingTimeInterval(-16), host: "chatgpt.com", port: 443, network: "TCP", ruleBadge: "AI", matchedRule: "DOMAIN-SUFFIX · chatgpt.com", exitNode: selectedNodes["AI"] ?? "tw-hy2", upBytes: 12_800, downBytes: 215_400, rttMs: 38),
            ConnectionEvent(id: UUID(), timestamp: now.addingTimeInterval(-24), host: "wx.qq.com", port: 443, network: "TCP", ruleBadge: "DIRECT", matchedRule: "GEOSITE · cn", exitNode: "DIRECT", upBytes: 3_120, downBytes: 19_800, rttMs: 14),
            ConnectionEvent(id: UUID(), timestamp: now.addingTimeInterval(-35), host: "objects.githubusercontent.com", port: 443, network: "TCP", ruleBadge: "PROXY", matchedRule: "FINAL · PROXY", exitNode: selectedNodes["PROXY"] ?? "tw-vless", upBytes: 4_500, downBytes: 1_840_000, rttMs: 45),
            ConnectionEvent(id: UUID(), timestamp: now.addingTimeInterval(-49), host: "api.bilibili.com", port: 443, network: "TCP", ruleBadge: "DIRECT", matchedRule: "GEOSITE · cn", exitNode: "DIRECT", upBytes: 2_890, downBytes: 64_100, rttMs: 18),
            ConnectionEvent(id: UUID(), timestamp: now.addingTimeInterval(-64), host: "generativelanguage.googleapis.com", port: 443, network: "TCP", ruleBadge: "AI", matchedRule: "DOMAIN-SUFFIX · googleapis.com", exitNode: selectedNodes["AI"] ?? "tw-hy2", upBytes: 9_640, downBytes: 98_200, rttMs: 37)
        ]
    }

    private func startTelemetryLoop() {
        telemetryTask?.cancel()
        guard isAppForeground, isConnected else { return }
        let intervalSec: UInt64 = powerProfile == .lowPower ? 2 : 1
        telemetryTask = Task { [weak self] in
            while !Task.isCancelled {
                try? await Task.sleep(for: .seconds(intervalSec))
                guard let self, self.isConnected, self.isAppForeground else { break }
                self.connectedSeconds += Int(intervalSec)
                self.pointCounter += 1
                let phase = Double(self.pointCounter) * 0.45
                let down = max(45_000, 920_000 + sin(phase) * 580_000 + cos(phase * 1.7) * 260_000)
                let up = max(12_000, down * 0.19)
                self.currentDownBps = down
                self.currentUpBps = up
                self.trafficSeries.append(TrafficPoint(id: self.pointCounter, upBps: up, downBps: down))
                if self.trafficSeries.count > 28 {
                    self.trafficSeries.removeFirst(self.trafficSeries.count - 28)
                }
            }
        }
    }

    private func simulatedRTT(for node: VaneNode?) -> Int {
        guard let node else { return 48 }
        switch node.region.uppercased() {
        case "HK": return node.type == "hysteria2" ? 26 : 31
        case "TW": return node.type == "hysteria2" ? 36 : 42
        case "JP": return 58
        case "SG": return 74
        case "US": return 158
        case "DE": return 194
        default: return 86
        }
    }

    private func applyLaunchArguments() {
        let args = ProcessInfo.processInfo.arguments
        if let idx = args.firstIndex(of: "-vane-tab"), idx + 1 < args.count,
           let tab = VaneTab(rawValue: args[idx + 1].lowercased()) {
            selectedTab = tab
        }
        if let idx = args.firstIndex(of: "-vane-theme"), idx + 1 < args.count,
           let pref = VaneThemePreference(rawValue: args[idx + 1].lowercased()) {
            themePreference = pref
        }
        if args.contains("-vane-connected") {
            isConnected = true
            connectedSeconds = 2742
            currentDownBps = 1_480_000
            currentUpBps = 286_000
            startTelemetryLoop()
        }
    }
}
