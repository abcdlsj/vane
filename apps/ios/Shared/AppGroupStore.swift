import Foundation

public enum AppGroupStore {
    public static let groupIdentifier = "group.com.abcdlsj.vane"
    public static let tunnelBundleIdentifier = "com.abcdlsj.vane.tunnel"

    private static let configFilename = "vane-config.json"
    private static let compiledFilename = "sing-box.json"
    private static let statusFilename = "tunnel-status.json"
    private static let widgetStateFilename = "widget-state.json"

    public static var containerURL: URL {
        if let groupURL = FileManager.default.containerURL(forSecurityApplicationGroupIdentifier: groupIdentifier) {
            return groupURL
        }
        let fallback = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask).first!
            .appendingPathComponent("Vane", isDirectory: true)
        try? FileManager.default.createDirectory(at: fallback, withIntermediateDirectories: true)
        return fallback
    }

    public static var defaults: UserDefaults {
        UserDefaults(suiteName: groupIdentifier) ?? .standard
    }

    public static var configFileURL: URL {
        containerURL.appendingPathComponent(configFilename)
    }

    public static var compiledConfigURL: URL {
        containerURL.appendingPathComponent(compiledFilename)
    }

    public static var statusFileURL: URL {
        containerURL.appendingPathComponent(statusFilename)
    }

    public static func loadConfig() -> VaneConfig {
        guard let data = try? Data(contentsOf: configFileURL),
              let decoded = try? JSONDecoder().decode(VaneConfig.self, from: data) else {
            let starter = VaneConfig.starter()
            saveConfig(starter)
            return starter
        }
        return decoded
    }

    public static func saveConfig(_ config: VaneConfig) {
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.prettyPrinted, .sortedKeys]
        guard let data = try? encoder.encode(config) else { return }
        try? data.write(to: configFileURL, options: .atomic)
    }

    public static func saveCompiledJSON(_ json: String) {
        guard let data = json.data(using: .utf8) else { return }
        try? data.write(to: compiledConfigURL, options: .atomic)
    }

    public static func loadCompiledJSON() -> String? {
        try? String(contentsOf: compiledConfigURL, encoding: .utf8)
    }

    public static func saveTunnelStatus(_ status: TunnelStatusSnapshot) {
        guard let data = try? JSONEncoder().encode(status) else { return }
        try? data.write(to: statusFileURL, options: .atomic)
    }

    public static func loadTunnelStatus() -> TunnelStatusSnapshot? {
        guard let data = try? Data(contentsOf: statusFileURL) else { return nil }
        return try? JSONDecoder().decode(TunnelStatusSnapshot.self, from: data)
    }

    public static var widgetStateFileURL: URL {
        containerURL.appendingPathComponent(widgetStateFilename)
    }

    public static func saveWidgetState(_ snapshot: WidgetStateSnapshot) {
        guard let data = try? JSONEncoder().encode(snapshot) else { return }
        try? data.write(to: widgetStateFileURL, options: .atomic)
    }

    public static func loadWidgetState() -> WidgetStateSnapshot {
        guard let data = try? Data(contentsOf: widgetStateFileURL),
              let snap = try? JSONDecoder().decode(WidgetStateSnapshot.self, from: data) else {
            return .placeholder
        }
        return snap
    }
}
