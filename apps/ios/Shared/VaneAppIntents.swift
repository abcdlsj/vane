import AppIntents
import Foundation
import NetworkExtension
import WidgetKit

public enum RoutingModeEntity: String, AppEnum {
    case rule
    case global
    case direct

    public static var typeDisplayRepresentation: TypeDisplayRepresentation = "Routing Mode"
    public static var caseDisplayRepresentations: [RoutingModeEntity: DisplayRepresentation] = [
        .rule: "Rule",
        .global: "Global",
        .direct: "Direct"
    ]

    public var routingMode: RoutingMode {
        switch self {
        case .rule: return .rule
        case .global: return .global
        case .direct: return .direct
        }
    }
}

public struct ToggleVaneIntent: AppIntent {
    public static var title: LocalizedStringResource = "Toggle Vane"
    public static var description = IntentDescription("Connect or disconnect Vane routing tunnel.")
    public static var openAppWhenRun: Bool = false

    public init() {}

    public func perform() async throws -> some IntentResult {
        var snap = AppGroupStore.loadWidgetState()
        let nextConnected = !snap.isConnected

        #if !targetEnvironment(simulator)
        if let manager = try? await NETunnelProviderManager.loadAllFromPreferences().first {
            if nextConnected {
                try? manager.connection.startVPNTunnel()
            } else {
                manager.connection.stopVPNTunnel()
            }
        }
        #endif

        snap.isConnected = nextConnected
        snap.updatedAt = Date()
        AppGroupStore.saveWidgetState(snap)
        WidgetCenter.shared.reloadAllTimelines()
        if #available(iOS 18.0, *) {
            ControlCenter.shared.reloadAllControls()
        }
        return .result()
    }
}

public struct SetRoutingModeIntent: AppIntent {
    public static var title: LocalizedStringResource = "Set Vane Routing Mode"
    public static var description = IntentDescription("Switch Vane between Rule, Global, and Direct routing modes.")
    public static var openAppWhenRun: Bool = false

    @Parameter(title: "Mode")
    public var mode: RoutingModeEntity

    public init() {
        self.mode = .rule
    }

    public init(mode: RoutingModeEntity) {
        self.mode = mode
    }

    public func perform() async throws -> some IntentResult {
        let targetMode = mode.routingMode
        var snap = AppGroupStore.loadWidgetState()
        snap.routingMode = targetMode
        snap.updatedAt = Date()
        AppGroupStore.saveWidgetState(snap)

        let cfg = AppGroupStore.loadConfig()
        let compiled = VaneConfigCompiler.compile(config: cfg, mode: targetMode, powerProfile: snap.powerProfile)
        if compiled.valid {
            AppGroupStore.saveCompiledJSON(compiled.compiledJSON)
        }

        #if !targetEnvironment(simulator)
        if let manager = try? await NETunnelProviderManager.loadAllFromPreferences().first,
           let session = manager.connection as? NETunnelProviderSession,
           session.status == .connected,
           let payload = try? JSONEncoder().encode(TunnelIPCRequest(command: .setMode, mode: targetMode)) {
            try? session.sendProviderMessage(payload) { _ in }
        }
        #endif

        WidgetCenter.shared.reloadAllTimelines()
        return .result()
    }
}

@available(iOS 18.0, *)
public struct SetVaneConnectionIntent: SetValueIntent {
    public static var title: LocalizedStringResource = "Set Vane Connection"
    public static var openAppWhenRun: Bool = false

    @Parameter(title: "Connected")
    public var value: Bool

    public init() {
        self.value = false
    }

    public init(value: Bool) {
        self.value = value
    }

    public func perform() async throws -> some IntentResult {
        var snap = AppGroupStore.loadWidgetState()

        #if !targetEnvironment(simulator)
        if let manager = try? await NETunnelProviderManager.loadAllFromPreferences().first {
            if value {
                try? manager.connection.startVPNTunnel()
            } else {
                manager.connection.stopVPNTunnel()
            }
        }
        #endif

        snap.isConnected = value
        snap.updatedAt = Date()
        AppGroupStore.saveWidgetState(snap)
        WidgetCenter.shared.reloadAllTimelines()
        ControlCenter.shared.reloadAllControls()
        return .result()
    }
}

public struct VaneShortcutsProvider: AppShortcutsProvider {
    public static var appShortcuts: [AppShortcut] {
        AppShortcut(
            intent: ToggleVaneIntent(),
            phrases: [
                "Toggle \(.applicationName)",
                "Switch \(.applicationName) VPN"
            ],
            shortTitle: "Toggle Vane",
            systemImageName: "dot.radiowaves.left.and.right"
        )
        AppShortcut(
            intent: SetRoutingModeIntent(),
            phrases: [
                "Set \(.applicationName) mode"
            ],
            shortTitle: "Routing Mode",
            systemImageName: "point.topleft.down.to.point.bottomright.curvepath"
        )
    }
}
