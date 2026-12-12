import Foundation
import NetworkExtension
import Darwin

#if canImport(Libbox)
import Libbox
#endif

final class PacketTunnelProvider: NEPacketTunnelProvider {
    private var currentMode: RoutingMode = .rule
    private var isRunning = false

    #if canImport(Libbox)
    private var boxService: LibboxBoxService?
    #endif

    override func startTunnel(options: [String: NSObject]?, completionHandler: @escaping (Error?) -> Void) {
        let config = AppGroupStore.loadConfig()
        let compileResult = VaneConfigCompiler.compile(config: config, mode: currentMode)
        guard compileResult.valid else {
            let msg = compileResult.errors.joined(separator: "; ")
            publishStatus(running: false, lastError: msg)
            completionHandler(NSError(domain: "com.abcdlsj.vane.tunnel", code: 1, userInfo: [NSLocalizedDescriptionKey: msg]))
            return
        }
        AppGroupStore.saveCompiledJSON(compileResult.compiledJSON)

        let settings = buildNetworkSettings(from: config)
        setTunnelNetworkSettings(settings) { [weak self] error in
            guard let self else { return }
            if let error {
                self.publishStatus(running: false, lastError: error.localizedDescription)
                completionHandler(error)
                return
            }

            do {
                try self.startSingBoxEngine(compiledJSON: compileResult.compiledJSON)
                self.isRunning = true
                self.publishStatus(running: true, lastError: nil)
                completionHandler(nil)
            } catch {
                self.publishStatus(running: false, lastError: error.localizedDescription)
                completionHandler(error)
            }
        }
    }

    override func stopTunnel(with reason: NEProviderStopReason, completionHandler: @escaping () -> Void) {
        stopSingBoxEngine()
        isRunning = false
        publishStatus(running: false, lastError: nil)
        completionHandler()
    }

    /// iOS power-management hook: pause background probes & flush idle buffers when the device sleeps
    /// so the cellular/Wi-Fi radio can return to deep idle immediately.
    override func sleep(completionHandler: @escaping () -> Void) {
        #if canImport(Libbox)
        boxService?.pause()
        #endif
        completionHandler()
    }

    override func wake() {
        #if canImport(Libbox)
        boxService?.wake()
        #endif
    }

    override func handleAppMessage(_ messageData: Data, completionHandler: ((Data?) -> Void)?) {
        guard let req = try? JSONDecoder().decode(TunnelIPCRequest.self, from: messageData) else {
            completionHandler?(nil)
            return
        }

        switch req.command {
        case .status:
            let snap = currentSnapshot(lastError: nil)
            completionHandler?(try? JSONEncoder().encode(snap))

        case .setMode:
            if let mode = req.mode {
                currentMode = mode
                let config = AppGroupStore.loadConfig()
                let compiled = VaneConfigCompiler.compile(config: config, mode: mode)
                if compiled.valid {
                    AppGroupStore.saveCompiledJSON(compiled.compiledJSON)
                    try? restartSingBoxEngine(compiledJSON: compiled.compiledJSON)
                }
            }
            let snap = currentSnapshot(lastError: nil)
            completionHandler?(try? JSONEncoder().encode(snap))

        case .reloadConfig:
            let config = AppGroupStore.loadConfig()
            let compiled = VaneConfigCompiler.compile(config: config, mode: currentMode)
            if compiled.valid {
                AppGroupStore.saveCompiledJSON(compiled.compiledJSON)
                try? restartSingBoxEngine(compiledJSON: compiled.compiledJSON)
            }
            let snap = currentSnapshot(lastError: compiled.valid ? nil : compiled.errors.first)
            completionHandler?(try? JSONEncoder().encode(snap))

        case .selectNode:
            let snap = currentSnapshot(lastError: nil)
            completionHandler?(try? JSONEncoder().encode(snap))
        }
    }

    // MARK: - Network Settings

    private func buildNetworkSettings(from config: VaneConfig) -> NEPacketTunnelNetworkSettings {
        let settings = NEPacketTunnelNetworkSettings(tunnelRemoteAddress: "127.0.0.1")
        settings.mtu = NSNumber(value: config.tun.mtu)

        let ipv4 = NEIPv4Settings(addresses: ["198.19.0.1"], subnetMasks: ["255.255.255.252"])
        ipv4.includedRoutes = [NEIPv4Route.default()]
        ipv4.excludedRoutes = config.tun.excludeAddress.compactMap { parseExcludedRoute($0) }
        settings.ipv4Settings = ipv4

        let dns = NEDNSSettings(servers: ["198.19.0.2"])
        dns.matchDomains = [""]
        settings.dnsSettings = dns

        return settings
    }

    private func parseExcludedRoute(_ cidr: String) -> NEIPv4Route? {
        let parts = cidr.split(separator: "/")
        guard parts.count == 2,
              let prefix = Int(parts[1]),
              prefix >= 0 && prefix <= 32 else { return nil }
        let maskBits: UInt32 = prefix == 0 ? 0 : (~UInt32(0) << (32 - prefix))
        let mask = "\( (maskBits >> 24) & 0xFF ).\( (maskBits >> 16) & 0xFF ).\( (maskBits >> 8) & 0xFF ).\( maskBits & 0xFF )"
        return NEIPv4Route(destinationAddress: String(parts[0]), subnetMask: mask)
    }

    // MARK: - Libbox Integration

    private func startSingBoxEngine(compiledJSON: String) throws {
        #if canImport(Libbox)
        // Enforce iOS 50 MiB Jetsam ceiling (~36 MiB soft Go heap limit)
        LibboxSetMemoryLimit(true)
        var err: NSError?
        let options = LibboxSetupOptions()
        options.basePath = AppGroupStore.containerURL.path
        options.workingPath = AppGroupStore.containerURL.path
        options.tempPath = NSTemporaryDirectory()
        LibboxSetup(options, &err)
        if let err { throw err }

        // Platform interface bridge is wired here when Libbox.xcframework is linked
        _ = compiledJSON
        #else
        _ = compiledJSON
        #endif
    }

    private func restartSingBoxEngine(compiledJSON: String) throws {
        stopSingBoxEngine()
        try startSingBoxEngine(compiledJSON: compiledJSON)
    }

    private func stopSingBoxEngine() {
        #if canImport(Libbox)
        try? boxService?.close()
        boxService = nil
        #endif
    }

    // MARK: - Telemetry

    private func currentSnapshot(lastError: String?) -> TunnelStatusSnapshot {
        #if canImport(Libbox)
        let linked = true
        #else
        let linked = false
        #endif
        return TunnelStatusSnapshot(
            running: isRunning,
            libboxLinked: linked,
            mode: currentMode,
            memoryBytes: currentMemoryFootprint(),
            updatedAt: Date(),
            lastError: lastError
        )
    }

    private func publishStatus(running: Bool, lastError: String?) {
        let snap = TunnelStatusSnapshot(
            running: running,
            libboxLinked: {
                #if canImport(Libbox)
                return true
                #else
                return false
                #endif
            }(),
            mode: currentMode,
            memoryBytes: currentMemoryFootprint(),
            updatedAt: Date(),
            lastError: lastError
        )
        AppGroupStore.saveTunnelStatus(snap)
    }

    private func currentMemoryFootprint() -> UInt64 {
        var info = task_vm_info_data_t()
        var count = mach_msg_type_number_t(MemoryLayout<task_vm_info>.size) / 4
        let result = withUnsafeMutablePointer(to: &info) {
            $0.withMemoryRebound(to: integer_t.self, capacity: Int(count)) {
                task_info(mach_task_self_, task_flavor_t(TASK_VM_INFO), $0, &count)
            }
        }
        return result == KERN_SUCCESS ? info.phys_footprint : 0
    }
}
