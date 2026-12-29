import AuthenticationServices
import CryptoKit
import Foundation
import Observation
import UIKit

struct AccountUser: Codable, Equatable, Sendable {
    var id: String
    var email: String
    var displayName: String?
}

struct AccountSession: Codable, Equatable, Sendable {
    var id: String
    var appId: String
    var deviceId: String
    var deviceName: String?
    var platform: String?
    var lastSeenAt: Int64?
}

struct AccountPendingDevice: Equatable, Sendable {
    var deviceCode: String
    var userCode: String
    var verificationUri: String
    var expiresAt: Int64
    var interval: Int
}

struct SyncSharedPayload: Codable, Equatable, Sendable {
    var theme: String?
    var themeUpdatedAt: Int64?
}

struct SyncIOSPayload: Codable, Equatable, Sendable {
    var config: VaneConfig?
    var configUpdatedAt: Int64?
    var activeSceneId: String?
    var selectedExits: [String: String]?
    var prefsUpdatedAt: Int64?
    var secretsRedacted: Bool?
}

struct SyncEnvelope: Codable, Equatable, Sendable {
    var version: Int
    var updatedAt: Int64?
    var desktop: JSONValue?
    var ios: SyncIOSPayload?
    var shared: SyncSharedPayload?
}

struct AccountSyncMeta: Codable, Equatable, Sendable {
    var configSha: String = ""
    var configUpdatedAt: Int64 = 0
    var lastTheme: String = ""
    var themeUpdatedAt: Int64 = 0
    var lastRemoteDesktop: JSONValue?
}

enum AccountMergeEngine {
    static func nowMs() -> Int64 {
        Int64(Date().timeIntervalSince1970 * 1000)
    }

    static func canonicalJSONData<T: Encodable>(_ value: T) throws -> Data {
        let enc = JSONEncoder()
        enc.outputFormatting = [.sortedKeys]
        return try enc.encode(value)
    }

    static func sanitizedConfig(_ config: VaneConfig, includeSecrets: Bool) -> (config: VaneConfig, redacted: Bool) {
        var copy = config
        if !includeSecrets, let ts = copy.tailscale, !ts.authKey.isEmpty {
            var nextTS = ts
            nextTS.authKey = ""
            copy.tailscale = nextTS
            return (copy, true)
        }
        return (copy, false)
    }

    static func restoreLocalSecrets(into incoming: VaneConfig, existing: VaneConfig, remoteRedacted: Bool?) -> VaneConfig {
        var merged = incoming
        let incomingEmpty = merged.tailscale?.authKey.isEmpty ?? true
        if (remoteRedacted == true || incomingEmpty),
           var ts = merged.tailscale,
           let localKey = existing.tailscale?.authKey,
           !localKey.isEmpty {
            ts.authKey = localKey
            merged.tailscale = ts
        }
        return merged
    }

    static func configSignature(config: VaneConfig, activeSceneID: String, selectedNodes: [String: String], includeSecrets: Bool) -> String {
        struct SigPayload: Encodable {
            var config: VaneConfig
            var activeSceneID: String
            var selectedNodes: [String: String]
        }
        let (clean, _) = sanitizedConfig(config, includeSecrets: includeSecrets)
        let data = (try? canonicalJSONData(SigPayload(config: clean, activeSceneID: activeSceneID, selectedNodes: selectedNodes))) ?? Data()
        return AccountCrypto.sha256Hex(data)
    }

    static func merge(
        localConfig: VaneConfig,
        localSceneID: String,
        localSelectedNodes: [String: String],
        localTheme: VaneThemePreference,
        includeSecrets: Bool,
        meta: AccountSyncMeta,
        remote: SyncEnvelope?,
        now: Int64 = nowMs()
    ) -> (
        nextConfig: VaneConfig?,
        nextSceneID: String?,
        nextSelectedNodes: [String: String]?,
        nextTheme: VaneThemePreference?,
        updatedMeta: AccountSyncMeta,
        uploadEnvelope: SyncEnvelope?
    ) {
        var nextMeta = meta
        let curSig = configSignature(
            config: localConfig,
            activeSceneID: localSceneID,
            selectedNodes: localSelectedNodes,
            includeSecrets: includeSecrets
        )
        if curSig != nextMeta.configSha {
            nextMeta.configSha = curSig
            nextMeta.configUpdatedAt = max(nextMeta.configUpdatedAt + 1, now)
        }
        if localTheme.rawValue != nextMeta.lastTheme {
            nextMeta.lastTheme = localTheme.rawValue
            nextMeta.themeUpdatedAt = max(nextMeta.themeUpdatedAt + 1, now)
        }

        if let desktop = remote?.desktop {
            nextMeta.lastRemoteDesktop = desktop
        }

        var applyConfig: VaneConfig?
        var applyScene: String?
        var applyNodes: [String: String]?
        var applyTheme: VaneThemePreference?

        var effectiveConfig = localConfig
        var effectiveScene = localSceneID
        var effectiveNodes = localSelectedNodes
        var effectiveTheme = localTheme

        if let remoteIOS = remote?.ios, let remoteCfg = remoteIOS.config {
            let remoteTS = remoteIOS.configUpdatedAt ?? remote?.updatedAt ?? 0
            if remoteTS > nextMeta.configUpdatedAt {
                let restored = restoreLocalSecrets(
                    into: remoteCfg,
                    existing: localConfig,
                    remoteRedacted: remoteIOS.secretsRedacted
                )
                effectiveConfig = restored
                effectiveScene = remoteIOS.activeSceneId ?? restored.scenes.first?.id ?? localSceneID
                if let exits = remoteIOS.selectedExits {
                    effectiveNodes = exits
                }
                applyConfig = restored
                applyScene = effectiveScene
                applyNodes = effectiveNodes
                nextMeta.configUpdatedAt = remoteTS
                nextMeta.configSha = configSignature(
                    config: effectiveConfig,
                    activeSceneID: effectiveScene,
                    selectedNodes: effectiveNodes,
                    includeSecrets: includeSecrets
                )
            }
        }

        if let shared = remote?.shared,
           let themeStr = shared.theme,
           let remotePref = VaneThemePreference(rawValue: themeStr) {
            let remoteThemeTS = shared.themeUpdatedAt ?? remote?.updatedAt ?? 0
            if remoteThemeTS > nextMeta.themeUpdatedAt {
                effectiveTheme = remotePref
                applyTheme = remotePref
                nextMeta.themeUpdatedAt = remoteThemeTS
                nextMeta.lastTheme = remotePref.rawValue
            }
        }

        let remoteConfigTS = remote?.ios?.configUpdatedAt ?? 0
        let remoteThemeTS = remote?.shared?.themeUpdatedAt ?? 0
        let needsUpload = remote == nil
            || remote?.ios == nil
            || nextMeta.configUpdatedAt > remoteConfigTS
            || nextMeta.themeUpdatedAt > remoteThemeTS

        guard needsUpload else {
            return (applyConfig, applyScene, applyNodes, applyTheme, nextMeta, nil)
        }

        let (uploadCfg, redacted) = sanitizedConfig(effectiveConfig, includeSecrets: includeSecrets)
        let iosPayload = SyncIOSPayload(
            config: uploadCfg,
            configUpdatedAt: nextMeta.configUpdatedAt,
            activeSceneId: effectiveScene,
            selectedExits: effectiveNodes,
            prefsUpdatedAt: nextMeta.themeUpdatedAt,
            secretsRedacted: redacted
        )
        let sharedPayload = SyncSharedPayload(
            theme: effectiveTheme.rawValue,
            themeUpdatedAt: nextMeta.themeUpdatedAt
        )
        let envelope = SyncEnvelope(
            version: 1,
            updatedAt: max(nextMeta.configUpdatedAt, nextMeta.themeUpdatedAt),
            desktop: remote?.desktop ?? nextMeta.lastRemoteDesktop,
            ios: iosPayload,
            shared: sharedPayload
        )
        return (applyConfig, applyScene, applyNodes, applyTheme, nextMeta, envelope)
    }
}

@MainActor
@Observable
final class AccountSyncClient: NSObject, ASWebAuthenticationPresentationContextProviding {
    static let appID = "vane"
    static let namespace = "default"
    static let redirectURI = "vane://auth/callback"

    private static let keyServerURL = "vane.account.serverUrl"
    private static let keyDeviceID = "vane.account.deviceId"
    private static let keyUser = "vane.account.user"
    private static let keySession = "vane.account.session"
    private static let keyLastRevision = "vane.account.lastRevision"
    private static let keyLastSyncedAt = "vane.account.lastSyncedAt"
    private static let keySyncPaused = "vane.account.syncPaused"
    private static let keyIncludeSecrets = "vane.account.includeSecrets"
    private static let keySyncMeta = "vane.account.syncMeta"

    var configured: Bool = false
    var serverURL: String = ""
    var signedIn: Bool = false
    var vaultUnlocked: Bool = false
    var syncing: Bool = false
    var syncPaused: Bool = false
    var includeSecrets: Bool = false
    var user: AccountUser?
    var session: AccountSession?
    var lastRevision: Int = 0
    var lastSyncedAt: Date?
    var lastError: String?
    var authError: String?
    var pendingDevice: AccountPendingDevice?

    private let defaults: UserDefaults
    private let urlSession: URLSession
    private weak var controller: TunnelController?
    private var devicePollTask: Task<Void, Never>?
    private var scheduledSyncTask: Task<Void, Never>?
    private var authSession: ASWebAuthenticationSession?

    init(defaults: UserDefaults = AppGroupStore.defaults, urlSession: URLSession = .shared) {
        self.defaults = defaults
        self.urlSession = urlSession
        super.init()
        loadInitialState()
    }

    var canAutoSync: Bool {
        configured && signedIn && vaultUnlocked && !syncPaused
    }

    func attach(controller: TunnelController) {
        self.controller = controller
        controller.onLocalStateChanged = { [weak self] in
            self?.scheduleSync()
        }
        if canAutoSync {
            scheduleSync(delaySeconds: 0.4)
        }
    }

    // MARK: - Scheme 2 URL Normalization & Initial Load

    static func resolveOptionalDefaultServerURL(
        bundle: Bundle = .main,
        environment: [String: String] = ProcessInfo.processInfo.environment
    ) -> String? {
        if let rawCI = environment["CI"]?.trimmingCharacters(in: .whitespacesAndNewlines).lowercased(),
           ["1", "true", "yes", "on"].contains(rawCI) {
            return nil
        }
        if let raw = bundle.infoDictionary?["VaneAccountURL"] as? String,
           let norm = try? normalizeServerURL(raw) {
            return norm
        }
        return nil
    }

    static func normalizeServerURL(_ raw: String) throws -> String {
        let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty, let comps = URLComponents(string: trimmed) else {
            throw AccountSyncError.message("Invalid server URL")
        }
        guard comps.user == nil, comps.password == nil else {
            throw AccountSyncError.message("Server URL must not contain credentials")
        }
        guard comps.query == nil, comps.fragment == nil else {
            throw AccountSyncError.message("Server URL must not contain query or fragment")
        }
        let scheme = (comps.scheme ?? "").lowercased()
        let host = (comps.host ?? "").lowercased()
        guard !host.isEmpty else {
            throw AccountSyncError.message("Server URL is missing host")
        }
        switch scheme {
        case "https":
            break
        case "http":
            guard host == "localhost" || host == "127.0.0.1" || host == "::1" || host == "[::1]" else {
                throw AccountSyncError.message("Insecure http:// is only allowed for loopback hosts")
            }
        default:
            throw AccountSyncError.message("Unsupported URL scheme (expected https)")
        }
        var out = "\(scheme)://\(host)"
        if let port = comps.port {
            out += ":\(port)"
        }
        let path = comps.path.replacingOccurrences(of: "/+$", with: "", options: .regularExpression)
        return out + path
    }

    private func loadInitialState() {
        let storedURL = defaults.string(forKey: Self.keyServerURL) ?? ""
        let resolved = storedURL.isEmpty ? (Self.resolveOptionalDefaultServerURL() ?? "") : storedURL
        guard !resolved.isEmpty, let norm = try? Self.normalizeServerURL(resolved) else {
            // Pure-local default: zero Keychain and zero network access at launch.
            self.configured = false
            self.serverURL = ""
            self.signedIn = false
            self.vaultUnlocked = false
            return
        }

        self.configured = true
        self.serverURL = norm
        self.syncPaused = defaults.bool(forKey: Self.keySyncPaused)
        self.includeSecrets = defaults.bool(forKey: Self.keyIncludeSecrets)
        self.lastRevision = defaults.integer(forKey: Self.keyLastRevision)
        if let ts = defaults.object(forKey: Self.keyLastSyncedAt) as? Double, ts > 0 {
            self.lastSyncedAt = Date(timeIntervalSince1970: ts)
        }
        if let data = defaults.data(forKey: Self.keyUser) {
            self.user = try? JSONDecoder().decode(AccountUser.self, from: data)
        }
        if let data = defaults.data(forKey: Self.keySession) {
            self.session = try? JSONDecoder().decode(AccountSession.self, from: data)
        }

        let hasToken = !(AccountKeychain.loadString(for: .accessToken) ?? "").isEmpty
        let hasMVK = (AccountKeychain.loadData(for: .mvk)?.count == 32)
        self.signedIn = hasToken
        self.vaultUnlocked = hasToken && hasMVK
    }

    private func deviceID() -> String {
        if let existing = defaults.string(forKey: Self.keyDeviceID), !existing.isEmpty {
            return existing
        }
        let created = UUID().uuidString.lowercased()
        defaults.set(created, forKey: Self.keyDeviceID)
        return created
    }

    private func deviceName() -> String {
        let name = UIDevice.current.name.trimmingCharacters(in: .whitespacesAndNewlines)
        return name.isEmpty ? "iPhone" : name
    }

    private func appVersion() -> String {
        (Bundle.main.infoDictionary?["CFBundleShortVersionString"] as? String) ?? "0.1.0"
    }

    // MARK: - Deep Link & Server Connection

    @discardableResult
    func handleOpenURL(_ url: URL) -> Bool {
        guard url.scheme?.lowercased() == "vane" else { return false }
        let host = (url.host ?? "").lowercased()
        let path = url.path.trimmingCharacters(in: CharacterSet(charactersIn: "/")).lowercased()
        if (host == "account" && path == "connect") || (host == "connect" && path.isEmpty) {
            guard let comps = URLComponents(url: url, resolvingAgainstBaseURL: false),
                  let rawServer = comps.queryItems?.first(where: { $0.name == "server" })?.value else {
                return false
            }
            Task {
                await connect(serverURL: rawServer)
            }
            return true
        }
        return false
    }

    func connect(serverURL rawURL: String) async {
        authError = nil
        lastError = nil
        do {
            let norm = try Self.normalizeServerURL(rawURL)
            try await checkHealth(serverURL: norm)
            defaults.set(norm, forKey: Self.keyServerURL)
            self.serverURL = norm
            self.configured = true
        } catch {
            authError = error.localizedDescription
        }
    }

    func disconnect() async {
        await signOut()
        defaults.removeObject(forKey: Self.keyServerURL)
        defaults.removeObject(forKey: Self.keySyncPaused)
        defaults.removeObject(forKey: Self.keyIncludeSecrets)
        configured = false
        serverURL = ""
        syncPaused = false
        includeSecrets = false
        lastError = nil
        authError = nil
    }

    // MARK: - Authentication

    func signInWithBrowser() async {
        guard configured, !serverURL.isEmpty else {
            authError = "Connect a server first"
            return
        }
        cancelAuth()
        authError = nil

        let (priv, pubB64u) = AccountCrypto.generateECDHKeyPair()
        let (verifier, challenge) = AccountCrypto.generatePKCE()
        let state = AccountCrypto.randomState()

        var comps = URLComponents(string: serverURL + "/authorize")!
        comps.queryItems = [
            URLQueryItem(name: "app_id", value: Self.appID),
            URLQueryItem(name: "device_id", value: deviceID()),
            URLQueryItem(name: "device_name", value: deviceName()),
            URLQueryItem(name: "platform", value: "ios"),
            URLQueryItem(name: "app_version", value: appVersion()),
            URLQueryItem(name: "redirect_uri", value: Self.redirectURI),
            URLQueryItem(name: "code_challenge", value: challenge),
            URLQueryItem(name: "state", value: state),
            URLQueryItem(name: "ecdh_pub", value: pubB64u),
        ]
        guard let authorizeURL = comps.url else {
            authError = "Invalid authorize URL"
            return
        }

        do {
            let callbackURL: URL = try await withCheckedThrowingContinuation { cont in
                let session = ASWebAuthenticationSession(
                    url: authorizeURL,
                    callbackURLScheme: "vane"
                ) { url, error in
                    if let error {
                        cont.resume(throwing: error)
                    } else if let url {
                        cont.resume(returning: url)
                    } else {
                        cont.resume(throwing: AccountSyncError.message("Browser sign-in cancelled"))
                    }
                }
                session.presentationContextProvider = self
                session.prefersEphemeralWebBrowserSession = false
                self.authSession = session
                if !session.start() {
                    self.authSession = nil
                    cont.resume(throwing: AccountSyncError.message("Failed to open browser sign-in"))
                }
            }
            self.authSession = nil

            let cbComps = URLComponents(url: callbackURL, resolvingAgainstBaseURL: false)
            let items = cbComps?.queryItems ?? []
            if let errMsg = items.first(where: { $0.name == "error_description" || $0.name == "error" })?.value {
                throw AccountSyncError.message(errMsg)
            }
            guard items.first(where: { $0.name == "state" })?.value == state else {
                throw AccountSyncError.message("State mismatch in OAuth callback")
            }
            guard let code = items.first(where: { $0.name == "code" })?.value, !code.isEmpty else {
                throw AccountSyncError.message("Missing authorization code")
            }

            let resp: OAuthTokenResponse = try await requestJSON(
                method: "POST",
                url: serverURL + "/v1/oauth/token",
                body: [
                    "code": code,
                    "codeVerifier": verifier,
                    "redirectUri": Self.redirectURI,
                ]
            )
            var mvk: Data?
            if let sealed = resp.sealedVaultKey {
                mvk = try AccountCrypto.unsealMVK(privateKey: priv, sealed: sealed, context: "oauth:" + state)
            }
            finishSignIn(
                accessToken: resp.accessToken,
                refreshToken: resp.refreshToken,
                user: resp.user,
                session: resp.session,
                mvk: mvk
            )
            await syncNow()
        } catch let err as ASWebAuthenticationSessionError where err.code == .canceledLogin {
            self.authSession = nil
        } catch {
            self.authSession = nil
            self.authError = error.localizedDescription
        }
    }

    func startDeviceFlow() async {
        guard configured, !serverURL.isEmpty else {
            authError = "Connect a server first"
            return
        }
        cancelAuth()
        authError = nil

        let (priv, pubB64u) = AccountCrypto.generateECDHKeyPair()
        do {
            let startResp: DeviceStartResponse = try await requestJSON(
                method: "POST",
                url: serverURL + "/v1/device/start",
                body: DeviceStartRequest(
                    appId: Self.appID,
                    deviceId: deviceID(),
                    deviceName: deviceName(),
                    platform: "ios",
                    appVersion: appVersion(),
                    ecdhPub: pubB64u
                )
            )
            let pending = AccountPendingDevice(
                deviceCode: startResp.deviceCode,
                userCode: startResp.userCode,
                verificationUri: startResp.verificationUri,
                expiresAt: startResp.expiresAt,
                interval: max(2, startResp.interval)
            )
            self.pendingDevice = pending
            let normalizedUserCode = Self.normalizeUserCode(startResp.userCode)

            devicePollTask = Task { [weak self] in
                guard let self else { return }
                while !Task.isCancelled {
                    try? await Task.sleep(for: .seconds(pending.interval))
                    if Task.isCancelled { break }
                    do {
                        let poll: DevicePollResponse = try await self.requestJSON(
                            method: "POST",
                            url: self.serverURL + "/v1/device/poll",
                            body: ["deviceCode": pending.deviceCode],
                            allowHTTPStatuses: [200, 202, 403, 410]
                        )
                        switch poll.status {
                        case "pending":
                            continue
                        case "approved":
                            var mvk: Data?
                            if let sealed = poll.sealedVaultKey {
                                mvk = try AccountCrypto.unsealMVK(
                                    privateKey: priv,
                                    sealed: sealed,
                                    context: "device:" + normalizedUserCode
                                )
                            }
                            self.pendingDevice = nil
                            if let at = poll.accessToken, let rt = poll.refreshToken,
                               let u = poll.user, let s = poll.session {
                                self.finishSignIn(accessToken: at, refreshToken: rt, user: u, session: s, mvk: mvk)
                                await self.syncNow()
                            }
                            return
                        case "denied":
                            self.pendingDevice = nil
                            self.authError = "Device authorization denied"
                            return
                        case "expired":
                            self.pendingDevice = nil
                            self.authError = "Device code expired"
                            return
                        default:
                            continue
                        }
                    } catch {
                        self.pendingDevice = nil
                        self.authError = error.localizedDescription
                        return
                    }
                }
            }
        } catch {
            authError = error.localizedDescription
        }
    }

    func signInWithRecoveryKey(email: String, recoveryKey: String) async {
        guard configured, !serverURL.isEmpty else {
            authError = "Connect a server first"
            return
        }
        cancelAuth()
        authError = nil
        do {
            let secret = try AccountCrypto.parseRecoveryKey(recoveryKey)
            let (authVerifier, wrapKey) = try AccountCrypto.deriveRecoveryKeys(secret: secret)
            let resp: RecoveryLoginResponse = try await requestJSON(
                method: "POST",
                url: serverURL + "/v1/auth/recovery/login",
                body: RecoveryLoginRequest(
                    email: email.trimmingCharacters(in: .whitespacesAndNewlines),
                    authVerifier: authVerifier,
                    appId: Self.appID,
                    deviceId: deviceID(),
                    deviceName: deviceName(),
                    platform: "ios",
                    appVersion: appVersion()
                )
            )
            let mvk = try Self.unwrapRecoveryMVK(wraps: resp.vaultWraps, wrapKey: wrapKey)
            finishSignIn(
                accessToken: resp.accessToken,
                refreshToken: resp.refreshToken,
                user: resp.user,
                session: resp.session,
                mvk: mvk
            )
            await syncNow()
        } catch {
            authError = error.localizedDescription
        }
    }

    func unlockVault(recoveryKey: String) async {
        guard signedIn, configured else { return }
        authError = nil
        do {
            let secret = try AccountCrypto.parseRecoveryKey(recoveryKey)
            let (_, wrapKey) = try AccountCrypto.deriveRecoveryKeys(secret: secret)
            let wrapsResp: VaultWrapsResponse = try await authenticatedRequestJSON(
                method: "GET",
                url: serverURL + "/v1/vault/wraps"
            )
            let mvk = try Self.unwrapRecoveryMVK(wraps: wrapsResp.wraps, wrapKey: wrapKey)
            AccountKeychain.save(mvk, for: .mvk)
            vaultUnlocked = true
            await syncNow()
        } catch {
            authError = error.localizedDescription
        }
    }

    func cancelAuth() {
        devicePollTask?.cancel()
        devicePollTask = nil
        pendingDevice = nil
        authSession?.cancel()
        authSession = nil
    }

    func signOut() async {
        cancelAuth()
        scheduledSyncTask?.cancel()
        scheduledSyncTask = nil
        if configured, let token = AccountKeychain.loadString(for: .accessToken), !token.isEmpty {
            let _: EmptyResponse? = try? await requestJSON(
                method: "POST",
                url: serverURL + "/v1/auth/logout",
                accessToken: token
            )
        }
        AccountKeychain.clearAll()
        defaults.removeObject(forKey: Self.keyUser)
        defaults.removeObject(forKey: Self.keySession)
        defaults.removeObject(forKey: Self.keyLastRevision)
        defaults.removeObject(forKey: Self.keyLastSyncedAt)
        defaults.removeObject(forKey: Self.keySyncMeta)
        signedIn = false
        vaultUnlocked = false
        user = nil
        session = nil
        lastRevision = 0
        lastSyncedAt = nil
        lastError = nil
        authError = nil
    }

    func setSyncPaused(_ paused: Bool) {
        syncPaused = paused
        defaults.set(paused, forKey: Self.keySyncPaused)
        if !paused && canAutoSync {
            scheduleSync(delaySeconds: 0.2)
        }
    }

    func setIncludeSecrets(_ include: Bool) {
        includeSecrets = include
        defaults.set(include, forKey: Self.keyIncludeSecrets)
        if canAutoSync {
            scheduleSync(delaySeconds: 0.2)
        }
    }

    // MARK: - Sync Scheduling & Execution

    func scheduleSync(delaySeconds: Double = 1.5) {
        guard canAutoSync else { return }
        scheduledSyncTask?.cancel()
        scheduledSyncTask = Task { [weak self] in
            try? await Task.sleep(for: .seconds(delaySeconds))
            guard let self, !Task.isCancelled, self.canAutoSync else { return }
            await self.syncNow()
        }
    }

    func syncNow() async {
        guard configured, signedIn, vaultUnlocked, !syncing else { return }
        guard let controller else { return }
        guard let mvk = AccountKeychain.loadData(for: .mvk), mvk.count == 32 else {
            vaultUnlocked = false
            return
        }

        syncing = true
        lastError = nil
        defer { syncing = false }

        do {
            let appKey = try AccountCrypto.deriveAppKey(mvk: mvk, appID: Self.appID)
            var meta = loadMeta()

            let remoteResp: RemoteConfigResponse = try await authenticatedRequestJSON(
                method: "GET",
                url: serverURL + "/v1/apps/\(Self.appID)/config/\(Self.namespace)"
            )

            var remoteEnvelope: SyncEnvelope?
            var baseRev = 0
            if remoteResp.exists, let snap = remoteResp.snapshot {
                let pt = try AccountCrypto.decryptConfig(
                    appKey: appKey,
                    appID: Self.appID,
                    namespace: Self.namespace,
                    revision: snap.revision,
                    ivB64u: snap.iv,
                    ctB64u: snap.ciphertext
                )
                remoteEnvelope = try JSONDecoder().decode(SyncEnvelope.self, from: pt)
                baseRev = snap.revision
            }

            let merged = AccountMergeEngine.merge(
                localConfig: controller.config,
                localSceneID: controller.activeSceneID,
                localSelectedNodes: controller.selectedNodes,
                localTheme: controller.themePreference,
                includeSecrets: includeSecrets,
                meta: meta,
                remote: remoteEnvelope
            )
            meta = merged.updatedMeta

            if let nextCfg = merged.nextConfig {
                controller.applySyncedState(
                    config: nextCfg,
                    activeSceneID: merged.nextSceneID,
                    selectedNodes: merged.nextSelectedNodes
                )
            }
            if let nextTheme = merged.nextTheme {
                controller.setTheme(nextTheme, notifyAccount: false)
            }

            var finalRevision = baseRev
            if let envelope = merged.uploadEnvelope {
                finalRevision = try await uploadWithConflictRetry(
                    appKey: appKey,
                    baseRevision: baseRev,
                    envelope: envelope,
                    localConfig: controller.config,
                    localSceneID: controller.activeSceneID,
                    localSelectedNodes: controller.selectedNodes,
                    localTheme: controller.themePreference,
                    meta: &meta
                )
            }

            saveMeta(meta)
            lastRevision = finalRevision
            lastSyncedAt = Date()
            defaults.set(finalRevision, forKey: Self.keyLastRevision)
            defaults.set(lastSyncedAt!.timeIntervalSince1970, forKey: Self.keyLastSyncedAt)
        } catch {
            lastError = error.localizedDescription
        }
    }

    private func uploadWithConflictRetry(
        appKey: SymmetricKey,
        baseRevision: Int,
        envelope: SyncEnvelope,
        localConfig: VaneConfig,
        localSceneID: String,
        localSelectedNodes: [String: String],
        localTheme: VaneThemePreference,
        meta: inout AccountSyncMeta
    ) async throws -> Int {
        do {
            return try await putEnvelope(appKey: appKey, baseRevision: baseRevision, envelope: envelope)
        } catch let AccountSyncError.conflict(latestSnap) {
            var retryRemote: SyncEnvelope?
            var retryRev = baseRevision
            if let latestSnap {
                let pt = try AccountCrypto.decryptConfig(
                    appKey: appKey,
                    appID: Self.appID,
                    namespace: Self.namespace,
                    revision: latestSnap.revision,
                    ivB64u: latestSnap.iv,
                    ctB64u: latestSnap.ciphertext
                )
                retryRemote = try JSONDecoder().decode(SyncEnvelope.self, from: pt)
                retryRev = latestSnap.revision
            }
            let merged = AccountMergeEngine.merge(
                localConfig: localConfig,
                localSceneID: localSceneID,
                localSelectedNodes: localSelectedNodes,
                localTheme: localTheme,
                includeSecrets: includeSecrets,
                meta: meta,
                remote: retryRemote
            )
            meta = merged.updatedMeta
            if let controller {
                if let nextCfg = merged.nextConfig {
                    controller.applySyncedState(
                        config: nextCfg,
                        activeSceneID: merged.nextSceneID,
                        selectedNodes: merged.nextSelectedNodes
                    )
                }
                if let nextTheme = merged.nextTheme {
                    controller.setTheme(nextTheme, notifyAccount: false)
                }
            }
            guard let retryEnv = merged.uploadEnvelope else {
                return retryRev
            }
            return try await putEnvelope(appKey: appKey, baseRevision: retryRev, envelope: retryEnv)
        }
    }

    private func putEnvelope(appKey: SymmetricKey, baseRevision: Int, envelope: SyncEnvelope) async throws -> Int {
        let nextRev = baseRevision + 1
        let plaintext = try AccountMergeEngine.canonicalJSONData(envelope)
        let enc = try AccountCrypto.encryptConfig(
            appKey: appKey,
            appID: Self.appID,
            namespace: Self.namespace,
            nextRevision: nextRev,
            plaintext: plaintext
        )
        let reqBody = PutConfigRequest(
            baseRevision: baseRevision,
            ciphertext: enc.ctB64u,
            iv: enc.ivB64u,
            contentHash: enc.contentHash,
            summary: ["platform": "ios", "profile": envelope.ios?.config?.profileName ?? "Vane"],
            deviceName: deviceName()
        )
        let resp: PutConfigResponse = try await authenticatedRequestJSON(
            method: "PUT",
            url: serverURL + "/v1/apps/\(Self.appID)/config/\(Self.namespace)",
            body: reqBody
        )
        return resp.revision
    }

    // MARK: - Helpers

    private func finishSignIn(
        accessToken: String,
        refreshToken: String,
        user: AccountUser,
        session: AccountSession,
        mvk: Data?
    ) {
        AccountKeychain.saveString(accessToken, for: .accessToken)
        AccountKeychain.saveString(refreshToken, for: .refreshToken)
        if let mvk, mvk.count == 32 {
            AccountKeychain.save(mvk, for: .mvk)
            self.vaultUnlocked = true
        } else {
            self.vaultUnlocked = (AccountKeychain.loadData(for: .mvk)?.count == 32)
        }
        self.user = user
        self.session = session
        self.signedIn = true
        if let data = try? JSONEncoder().encode(user) {
            defaults.set(data, forKey: Self.keyUser)
        }
        if let data = try? JSONEncoder().encode(session) {
            defaults.set(data, forKey: Self.keySession)
        }
    }

    private func loadMeta() -> AccountSyncMeta {
        guard let data = defaults.data(forKey: Self.keySyncMeta),
              let decoded = try? JSONDecoder().decode(AccountSyncMeta.self, from: data) else {
            return AccountSyncMeta()
        }
        return decoded
    }

    private func saveMeta(_ meta: AccountSyncMeta) {
        if let data = try? JSONEncoder().encode(meta) {
            defaults.set(data, forKey: Self.keySyncMeta)
        }
    }

    private static func unwrapRecoveryMVK(wraps: [VaultKeyWrap], wrapKey: SymmetricKey) throws -> Data {
        for w in wraps where w.kind == "recovery" {
            if let mvk = try? AccountCrypto.unwrapMVK(wrapKey: wrapKey, wrappedMVK: w.wrappedMvk, aad: "mvk-wrap:v1:recovery") {
                return mvk
            }
        }
        throw AccountSyncError.message("No matching recovery vault wrap")
    }

    private static func normalizeUserCode(_ code: String) -> String {
        String(code.uppercased().filter { ($0 >= "A" && $0 <= "Z") || ($0 >= "0" && $0 <= "9") })
    }

    private func checkHealth(serverURL: String) async throws {
        let out: HealthResponse = try await requestJSON(method: "GET", url: serverURL + "/health")
        guard out.ok else {
            throw AccountSyncError.message("Unexpected health response")
        }
    }

    private func authenticatedRequestJSON<Body: Encodable, Resp: Decodable>(
        method: String,
        url: String,
        body: Body
    ) async throws -> Resp {
        guard let token = AccountKeychain.loadString(for: .accessToken), !token.isEmpty else {
            throw AccountSyncError.message("Not signed in")
        }
        do {
            return try await requestJSON(method: method, url: url, body: body, accessToken: token)
        } catch AccountSyncError.unauthorized {
            let refreshed = try await refreshAccessToken()
            return try await requestJSON(method: method, url: url, body: body, accessToken: refreshed)
        }
    }

    private func authenticatedRequestJSON<Resp: Decodable>(method: String, url: String) async throws -> Resp {
        guard let token = AccountKeychain.loadString(for: .accessToken), !token.isEmpty else {
            throw AccountSyncError.message("Not signed in")
        }
        do {
            return try await requestJSON(method: method, url: url, accessToken: token)
        } catch AccountSyncError.unauthorized {
            let refreshed = try await refreshAccessToken()
            return try await requestJSON(method: method, url: url, accessToken: refreshed)
        }
    }

    private func refreshAccessToken() async throws -> String {
        guard let rt = AccountKeychain.loadString(for: .refreshToken), !rt.isEmpty else {
            throw AccountSyncError.message("Session expired — please sign in again")
        }
        do {
            let resp: RefreshResponse = try await requestJSON(
                method: "POST",
                url: serverURL + "/v1/auth/token/refresh",
                body: ["refreshToken": rt]
            )
            AccountKeychain.saveString(resp.accessToken, for: .accessToken)
            AccountKeychain.saveString(resp.refreshToken, for: .refreshToken)
            user = resp.user
            session = resp.session
            return resp.accessToken
        } catch {
            AccountKeychain.delete(.accessToken)
            AccountKeychain.delete(.refreshToken)
            signedIn = false
            vaultUnlocked = false
            throw AccountSyncError.message("Session expired — please sign in again")
        }
    }

    private func requestJSON<Resp: Decodable>(
        method: String,
        url: String,
        accessToken: String? = nil,
        allowHTTPStatuses: Set<Int> = []
    ) async throws -> Resp {
        try await sendRequest(method: method, url: url, bodyData: nil, accessToken: accessToken, allowHTTPStatuses: allowHTTPStatuses)
    }

    private func requestJSON<Body: Encodable, Resp: Decodable>(
        method: String,
        url: String,
        body: Body,
        accessToken: String? = nil,
        allowHTTPStatuses: Set<Int> = []
    ) async throws -> Resp {
        let data = try JSONEncoder().encode(body)
        return try await sendRequest(method: method, url: url, bodyData: data, accessToken: accessToken, allowHTTPStatuses: allowHTTPStatuses)
    }

    private func sendRequest<Resp: Decodable>(
        method: String,
        url urlString: String,
        bodyData: Data?,
        accessToken: String?,
        allowHTTPStatuses: Set<Int>
    ) async throws -> Resp {
        guard let url = URL(string: urlString) else {
            throw AccountSyncError.message("Invalid URL: \(urlString)")
        }
        var req = URLRequest(url: url)
        req.httpMethod = method
        req.timeoutInterval = 20
        req.setValue("vane-ios/\(appVersion())", forHTTPHeaderField: "User-Agent")
        if let bodyData {
            req.httpBody = bodyData
            req.setValue("application/json", forHTTPHeaderField: "Content-Type")
        }
        if let accessToken, !accessToken.isEmpty {
            req.setValue("Bearer \(accessToken)", forHTTPHeaderField: "Authorization")
        }

        let (data, resp) = try await urlSession.data(for: req)
        guard let http = resp as? HTTPURLResponse else {
            throw AccountSyncError.message("Invalid server response")
        }

        if http.statusCode == 409,
           let conflict = try? JSONDecoder().decode(ConflictPayload.self, from: data) {
            throw AccountSyncError.conflict(conflict.latest)
        }
        if http.statusCode == 401 {
            throw AccountSyncError.unauthorized
        }
        if !allowHTTPStatuses.contains(http.statusCode), !(200..<300).contains(http.statusCode) {
            if let apiErr = try? JSONDecoder().decode(APIErrorPayload.self, from: data) {
                throw AccountSyncError.message(apiErr.message ?? apiErr.error ?? "HTTP \(http.statusCode)")
            }
            throw AccountSyncError.message("HTTP \(http.statusCode)")
        }

        if Resp.self == EmptyResponse.self, data.isEmpty {
            return EmptyResponse() as! Resp
        }
        return try JSONDecoder().decode(Resp.self, from: data)
    }

    // MARK: - ASWebAuthenticationPresentationContextProviding

    func presentationAnchor(for session: ASWebAuthenticationSession) -> ASPresentationAnchor {
        let scenes = UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }
        if let keyWindow = scenes.flatMap(\.windows).first(where: \.isKeyWindow) {
            return keyWindow
        }
        if let window = scenes.first?.windows.first {
            return window
        }
        return UIWindow()
    }
}

private enum AccountSyncError: LocalizedError {
    case message(String)
    case unauthorized
    case conflict(RemoteSnapshot?)

    var errorDescription: String? {
        switch self {
        case .message(let msg): return msg
        case .unauthorized: return "Unauthorized"
        case .conflict: return "Revision conflict"
        }
    }
}

private struct EmptyResponse: Decodable {}
private struct HealthResponse: Decodable { var ok: Bool }
private struct APIErrorPayload: Decodable { var error: String?; var message: String? }
private struct VaultKeyWrap: Decodable { var id: String?; var kind: String; var wrappedMvk: String }
private struct VaultWrapsResponse: Decodable { var wraps: [VaultKeyWrap] }
private struct OAuthTokenResponse: Decodable {
    var accessToken: String
    var refreshToken: String
    var user: AccountUser
    var session: AccountSession
    var sealedVaultKey: SealedVaultKey?
}
private struct DeviceStartRequest: Encodable {
    var appId: String
    var deviceId: String
    var deviceName: String
    var platform: String
    var appVersion: String
    var ecdhPub: String
}
private struct DeviceStartResponse: Decodable {
    var deviceCode: String
    var userCode: String
    var verificationUri: String
    var expiresAt: Int64
    var interval: Int
}
private struct DevicePollResponse: Decodable {
    var status: String
    var accessToken: String?
    var refreshToken: String?
    var user: AccountUser?
    var session: AccountSession?
    var sealedVaultKey: SealedVaultKey?
}
private struct RecoveryLoginRequest: Encodable {
    var email: String
    var authVerifier: String
    var appId: String
    var deviceId: String
    var deviceName: String
    var platform: String
    var appVersion: String
}
private struct RecoveryLoginResponse: Decodable {
    var accessToken: String
    var refreshToken: String
    var user: AccountUser
    var session: AccountSession
    var vaultWraps: [VaultKeyWrap]
}
private struct RefreshResponse: Decodable {
    var accessToken: String
    var refreshToken: String
    var user: AccountUser
    var session: AccountSession
}
private struct RemoteSnapshot: Decodable {
    var revision: Int
    var ciphertext: String
    var iv: String
}
private struct RemoteConfigResponse: Decodable {
    var exists: Bool
    var snapshot: RemoteSnapshot?
}
private struct ConflictPayload: Decodable {
    var latest: RemoteSnapshot?
}
private struct PutConfigRequest: Encodable {
    var baseRevision: Int
    var ciphertext: String
    var iv: String
    var contentHash: String
    var summary: [String: String]?
    var deviceName: String?
}
private struct PutConfigResponse: Decodable {
    var revision: Int
}
