import CryptoKit
import Foundation
import XCTest
@testable import Vane

final class AccountCryptoTests: XCTestCase {
    // Canonical vectors matching internal/idclient/testdata/crypto-v1.json
    private let mvkB64u = "AQIDBAUGBwgJCgsMDQ4PEBESExQVFhcYGRobHB0eHyA"
    private let recoverySecretB64u = "oKGio6SlpqeoqaqrrK2ur7CxsrM"
    private let prfOutputB64u = "UFFSU1RVVldYWVpbXF1eX2BhYmNkZWZnaGlqa2xtbm8"
    private let prfSaltB64u = "cHFyc3R1dnd4eXp7fH1-f4CBgoOEhYaHiImKi4yNjo8"
    private let ecdhSharedSecretB64u = "wMHCw8TFxsfIycrLzM3Oz9DR0tPU1dbX2Nna29zd3t8"

    func testDeriveAppKeysMatchesCanonicalVectors() throws {
        let mvk = try AccountCrypto.b64uDecode(mvkB64u)
        let expected: [(String, String)] = [
            ("kip", "E6lHHV98rIaaO4qBm7JT-JZJ3A0oF6lcoqjQz-Y0cF8"),
            ("quiet", "OtfsK3sEj1w1jOi_X6LPo4D5HV4sZVW2GOnQ3_KqDdE"),
            ("storage", "gdQ5mDSgdQuaPgGYG5ul0k5mFrJIKGkxPCj6ER9kOSU"),
        ]
        for (appID, expB64u) in expected {
            let key = try AccountCrypto.deriveAppKey(mvk: mvk, appID: appID)
            let keyData = key.withUnsafeBytes { Data($0) }
            XCTAssertEqual(AccountCrypto.b64uEncode(keyData), expB64u, "mismatch for \(appID)")
        }
    }

    func testRecoveryVectorsAndFormattedKeyParsing() throws {
        let mvk = try AccountCrypto.b64uDecode(mvkB64u)
        let secret = try AccountCrypto.b64uDecode(recoverySecretB64u)
        let derived = try AccountCrypto.deriveRecoveryKeys(secret: secret)
        XCTAssertEqual(derived.authVerifier, "jrYGD2FkCVUMySri5nI9ks_vLILCc36cr_LgGV5l-yU")

        let wrapKeyData = derived.wrapKey.withUnsafeBytes { Data($0) }
        XCTAssertEqual(AccountCrypto.b64uEncode(wrapKeyData), "EbYwmuLfT5W8lma_xKqL2dcCLveM1wHZwJC5n3HUDk4")

        let wrapped = "v1:EBESExQVFhcYGRob:UiY4ICR4t48wyqEReivYsuyj4RXSr-QHn4nIj5jufZWACuz40gKYgyQpBdhTr9GE"
        let unwrapped = try AccountCrypto.unwrapMVK(wrapKey: derived.wrapKey, wrappedMVK: wrapped, aad: "mvk-wrap:v1:recovery")
        XCTAssertEqual(unwrapped, mvk)

        // Encode secret as RFC4648 base32 with SJ- prefix and hyphens, verify parseRecoveryKey round-trips.
        let base32 = Self.base32Encode(secret)
        let formatted = "SJ-\(base32.prefix(8))-\(base32.dropFirst(8).prefix(8))-\(base32.dropFirst(16).prefix(8))-\(base32.dropFirst(24))"
        let parsed = try AccountCrypto.parseRecoveryKey(formatted.lowercased())
        XCTAssertEqual(parsed, secret)

        // Invalid length should fail cleanly
        XCTAssertThrowsError(try AccountCrypto.parseRecoveryKey("SJ-SHORT"))
    }

    func testPasskeyPRFVector() throws {
        let mvk = try AccountCrypto.b64uDecode(mvkB64u)
        let prfOutput = try AccountCrypto.b64uDecode(prfOutputB64u)
        let prfSalt = try AccountCrypto.b64uDecode(prfSaltB64u)
        let wrapKey = AccountCrypto.derivePRFWrapKey(prfOutput: prfOutput, prfSalt: prfSalt)
        XCTAssertEqual(
            AccountCrypto.b64uEncode(wrapKey.withUnsafeBytes { Data($0) }),
            "S6l_0f4Wb-hRFD3eUqGRh0qh7nAHCEl2TgtwMg8FpZA"
        )

        let wrapped = "v1:ICEiIyQlJicoKSor:K4Bp1yM531E0lOYAPaYUD19rYe3nB-TauOmoWtGb2qifB-EuQ8APBXYMPtZASv93"
        let unwrapped = try AccountCrypto.unwrapMVK(wrapKey: wrapKey, wrappedMVK: wrapped, aad: "mvk-wrap:v1:passkey_prf:cred_demo_1")
        XCTAssertEqual(unwrapped, mvk)
    }

    func testConfigEncryptionMatchesCanonicalVector() throws {
        let mvk = try AccountCrypto.b64uDecode(mvkB64u)
        let appKey = try AccountCrypto.deriveAppKey(mvk: mvk, appID: "kip")
        let iv = try AccountCrypto.b64uDecode("MDEyMzQ1Njc4OTo7")
        let plaintext = Data("{\"theme\":\"system\",\"locale\":\"zh-CN\"}".utf8)

        let sealed = try AccountCrypto.encryptConfig(
            appKey: appKey,
            appID: "kip",
            namespace: "default",
            nextRevision: 1,
            plaintext: plaintext,
            ivData: iv
        )
        XCTAssertEqual(sealed.ivB64u, "MDEyMzQ1Njc4OTo7")
        XCTAssertEqual(sealed.ctB64u, "oYfv6TSd8Ik02jq6j7cn7ZeD11LKB8EBAcLzTL8_IWNhZE-Bm0DLjrTnSg1Vu6eDPkEK")

        let decrypted = try AccountCrypto.decryptConfig(
            appKey: appKey,
            appID: "kip",
            namespace: "default",
            revision: 1,
            ivB64u: sealed.ivB64u,
            ctB64u: sealed.ctB64u
        )
        XCTAssertEqual(decrypted, plaintext)
    }

    func testECDHVectorAndSealUnsealRoundtrip() throws {
        let mvk = try AccountCrypto.b64uDecode(mvkB64u)
        let shared = try AccountCrypto.b64uDecode(ecdhSharedSecretB64u)
        let wrapKey = AccountCrypto.deriveECDHWrapKey(sharedSecret: shared, context: "device:ABCD2345")
        XCTAssertEqual(
            AccountCrypto.b64uEncode(wrapKey.withUnsafeBytes { Data($0) }),
            "7IPoYM0ZtOyho2H2KB4ekA7xkxtFqHJAEHlRNIpyJN4"
        )

        let iv = try AccountCrypto.b64uDecode("EBESExQVFhcYGRob")
        let ct = try AccountCrypto.b64uDecode("RDhkq203T_zy8E1fekPFeE0rGouggjFd3-vXudHbSTFe9i9E2iPAI0dthIVcNNPl")
        let opened = try AccountCrypto.aesGCMDecrypt(
            key: wrapKey,
            iv: iv,
            ctAndTag: ct,
            aad: Data("handoff:v1:device:ABCD2345".utf8)
        )
        XCTAssertEqual(opened, mvk)

        // End-to-end ephemeral P-256 handoff seal & unseal
        let recipient = AccountCrypto.generateECDHKeyPair()
        let sealed = try AccountCrypto.sealMVKForPeer(
            mvk: mvk,
            peerPubB64u: recipient.publicKeyB64u,
            context: "device:WXYZ6789"
        )
        let unsealed = try AccountCrypto.unsealMVK(
            privateKey: recipient.privateKey,
            sealed: sealed,
            context: "device:WXYZ6789"
        )
        XCTAssertEqual(unsealed, mvk)
    }

    func testMergeEnginePreservesDesktopSubtreeAndRedactsTailscaleSecret() {
        var localConfig = VaneConfig.starter()
        localConfig.tailscale = VaneTailscaleConfig(
            enabled: true,
            authKey: "tskey-auth-secret-local",
            controlURL: "https://headscale.example",
            hostname: "iphone-scout"
        )

        let desktopSubtree: JSONValue = .object([
            "profiles": .array([
                .object(["id": .string("home"), "port": .int(7890)]),
            ]),
            "updatedAt": .int(1700000000123),
        ])
        let remote = SyncEnvelope(
            version: 1,
            updatedAt: 500,
            desktop: desktopSubtree,
            ios: nil,
            shared: SyncSharedPayload(theme: "dark", themeUpdatedAt: 9999)
        )

        let merged = AccountMergeEngine.merge(
            localConfig: localConfig,
            localSceneID: "home",
            localSelectedNodes: ["home": "node-1"],
            localTheme: .system,
            includeSecrets: false,
            meta: AccountSyncMeta(),
            remote: remote,
            now: 1000
        )

        // Shared theme LWW takes remote dark (9999 > 1000)
        XCTAssertEqual(merged.nextTheme, .dark)
        XCTAssertNotNil(merged.uploadEnvelope)

        // Desktop subtree is preserved byte-for-byte in envelope and meta
        XCTAssertEqual(merged.uploadEnvelope?.desktop, desktopSubtree)
        XCTAssertEqual(merged.updatedMeta.lastRemoteDesktop, desktopSubtree)

        // Tailscale authKey is redacted on upload when includeSecrets == false
        XCTAssertEqual(merged.uploadEnvelope?.ios?.secretsRedacted, true)
        XCTAssertEqual(merged.uploadEnvelope?.ios?.config?.tailscale?.authKey, "")

        // Downloading newer redacted remote config keeps local Tailscale authKey intact
        var remoteNewerCfg = localConfig
        remoteNewerCfg.profileName = "Updated From Server"
        remoteNewerCfg.tailscale?.authKey = ""
        let remoteNewer = SyncEnvelope(
            version: 1,
            updatedAt: 5000,
            desktop: desktopSubtree,
            ios: SyncIOSPayload(
                config: remoteNewerCfg,
                configUpdatedAt: 5000,
                activeSceneId: "home",
                selectedExits: ["home": "node-2"],
                prefsUpdatedAt: 5000,
                secretsRedacted: true
            ),
            shared: SyncSharedPayload(theme: "dark", themeUpdatedAt: 9999)
        )

        let mergedDown = AccountMergeEngine.merge(
            localConfig: localConfig,
            localSceneID: "home",
            localSelectedNodes: ["home": "node-1"],
            localTheme: .dark,
            includeSecrets: false,
            meta: merged.updatedMeta,
            remote: remoteNewer,
            now: 2000
        )
        XCTAssertEqual(mergedDown.nextConfig?.profileName, "Updated From Server")
        XCTAssertEqual(mergedDown.nextConfig?.tailscale?.authKey, "tskey-auth-secret-local")
        XCTAssertEqual(mergedDown.nextSelectedNodes, ["home": "node-2"])
    }

    @MainActor
    func testScheme2PureLocalDefaultsAndURLValidation() throws {
        let suiteName = "com.abcdlsj.vane.test.\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suiteName))
        defaults.removePersistentDomain(forName: suiteName)
        defer { defaults.removePersistentDomain(forName: suiteName) }

        let client = AccountSyncClient(defaults: defaults)
        XCTAssertFalse(client.configured)
        XCTAssertFalse(client.signedIn)
        XCTAssertFalse(client.vaultUnlocked)
        XCTAssertFalse(client.canAutoSync)

        XCTAssertThrowsError(try AccountSyncClient.normalizeServerURL("http://example.com"))
        XCTAssertThrowsError(try AccountSyncClient.normalizeServerURL("ftp://example.com"))
        XCTAssertEqual(try AccountSyncClient.normalizeServerURL("https://id.example.com/"), "https://id.example.com")
        XCTAssertEqual(try AccountSyncClient.normalizeServerURL("http://127.0.0.1:8080/"), "http://127.0.0.1:8080")
    }

    private static func base32Encode(_ data: Data) -> String {
        let alphabet = Array("ABCDEFGHIJKLMNOPQRSTUVWXYZ234567")
        var out = ""
        var buffer: UInt32 = 0
        var bitsLeft = 0
        for byte in data {
            buffer = (buffer << 8) | UInt32(byte)
            bitsLeft += 8
            while bitsLeft >= 5 {
                bitsLeft -= 5
                let idx = Int((buffer >> bitsLeft) & 0x1F)
                out.append(alphabet[idx])
            }
        }
        if bitsLeft > 0 {
            let idx = Int((buffer << (5 - bitsLeft)) & 0x1F)
            out.append(alphabet[idx])
        }
        return out
    }
}
