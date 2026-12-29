import CryptoKit
import Foundation

enum AccountCryptoError: LocalizedError {
    case invalidBase64URL
    case invalidMVKLength(Int)
    case invalidAppID
    case invalidRecoveryKey
    case invalidWrappedMVK
    case invalidCiphertext
    case unsupportedSealedVaultKey

    var errorDescription: String? {
        switch self {
        case .invalidBase64URL: return "Invalid base64url payload"
        case .invalidMVKLength(let len): return "Invalid MVK length \(len) (expected 32)"
        case .invalidAppID: return "Empty appID"
        case .invalidRecoveryKey: return "Invalid recovery key (expected SJ-... 32-char Base32)"
        case .invalidWrappedMVK: return "Unsupported wrapped MVK format"
        case .invalidCiphertext: return "Encrypted payload authentication failed"
        case .unsupportedSealedVaultKey: return "Missing or unsupported sealed vault key"
        }
    }
}

struct SealedVaultKey: Codable, Sendable, Equatable {
    var v: Int
    var epk: String
    var iv: String
    var ct: String
}

enum AccountCrypto {
    static let hkdfAppSalt = Data("songjian.id.v1".utf8)
    static let hkdfRecoverySalt = Data("songjian.id.recovery.v1".utf8)
    static let hkdfECDHSalt = Data("songjian.id.ecdh.v1".utf8)
    static let hkdfPRFInfo = Data("songjian.id.mvk-wrap.v1".utf8)

    private static let base32Alphabet = Array("ABCDEFGHIJKLMNOPQRSTUVWXYZ234567")

    static func b64uEncode(_ data: Data) -> String {
        data.base64EncodedString()
            .replacingOccurrences(of: "+", with: "-")
            .replacingOccurrences(of: "/", with: "_")
            .replacingOccurrences(of: "=", with: "")
    }

    static func b64uDecode(_ string: String) throws -> Data {
        let trimmed = string.trimmingCharacters(in: .whitespacesAndNewlines)
            .replacingOccurrences(of: "=", with: "")
        var b64 = trimmed
            .replacingOccurrences(of: "-", with: "+")
            .replacingOccurrences(of: "_", with: "/")
        let rem = b64.count % 4
        if rem > 0 {
            b64.append(String(repeating: "=", count: 4 - rem))
        }
        guard let data = Data(base64Encoded: b64) else {
            throw AccountCryptoError.invalidBase64URL
        }
        return data
    }

    static func sha256Hex(_ data: Data) -> String {
        let digest = SHA256.hash(data: data)
        return digest.map { String(format: "%02x", $0) }.joined()
    }

    static func deriveAppKey(mvk: Data, appID: String) throws -> SymmetricKey {
        guard mvk.count == 32 else {
            throw AccountCryptoError.invalidMVKLength(mvk.count)
        }
        let norm = appID.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        guard !norm.isEmpty else {
            throw AccountCryptoError.invalidAppID
        }
        let info = Data(("songjian.app:" + norm).utf8)
        return HKDF<SHA256>.deriveKey(
            inputKeyMaterial: SymmetricKey(data: mvk),
            salt: hkdfAppSalt,
            info: info,
            outputByteCount: 32
        )
    }

    static func configAAD(appID: String, namespace: String, revision: Int) -> Data {
        let app = appID.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        let ns = namespace.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        return Data("config:v1:\(app):\(ns):\(revision)".utf8)
    }

    static func encryptConfig(
        appKey: SymmetricKey,
        appID: String,
        namespace: String,
        nextRevision: Int,
        plaintext: Data,
        ivData: Data? = nil
    ) throws -> (ivB64u: String, ctB64u: String, contentHash: String) {
        let nonce: AES.GCM.Nonce
        if let ivData {
            nonce = try AES.GCM.Nonce(data: ivData)
        } else {
            nonce = AES.GCM.Nonce()
        }
        let aad = configAAD(appID: appID, namespace: namespace, revision: nextRevision)
        let sealed = try AES.GCM.seal(plaintext, using: appKey, nonce: nonce, authenticating: aad)
        let ctAndTag = sealed.ciphertext + sealed.tag
        return (b64uEncode(Data(nonce)), b64uEncode(ctAndTag), sha256Hex(plaintext))
    }

    static func decryptConfig(
        appKey: SymmetricKey,
        appID: String,
        namespace: String,
        revision: Int,
        ivB64u: String,
        ctB64u: String
    ) throws -> Data {
        let iv = try b64uDecode(ivB64u)
        let ctAndTag = try b64uDecode(ctB64u)
        let aad = configAAD(appID: appID, namespace: namespace, revision: revision)
        return try aesGCMDecrypt(key: appKey, iv: iv, ctAndTag: ctAndTag, aad: aad)
    }

    static func parseRecoveryKey(_ raw: String) throws -> Data {
        var norm = raw.uppercased()
        norm = norm.replacingOccurrences(of: "-", with: "")
        norm = norm.replacingOccurrences(of: " ", with: "")
        norm = norm.replacingOccurrences(of: "\t", with: "")
        norm = norm.replacingOccurrences(of: "\n", with: "")
        norm = norm.replacingOccurrences(of: "\r", with: "")

        for prefix in ["SJ", "RK", "ID"] {
            if norm.hasPrefix(prefix) && norm.count == prefix.count + 32 {
                norm = String(norm.dropFirst(prefix.count))
                break
            }
        }
        guard norm.count == 32 else {
            throw AccountCryptoError.invalidRecoveryKey
        }

        var lookup = [Character: UInt8]()
        for (idx, ch) in base32Alphabet.enumerated() {
            lookup[ch] = UInt8(idx)
        }

        var out = Data()
        out.reserveCapacity(20)
        var buffer: UInt32 = 0
        var bitsLeft = 0
        for ch in norm {
            guard let val = lookup[ch] else {
                throw AccountCryptoError.invalidRecoveryKey
            }
            buffer = (buffer << 5) | UInt32(val)
            bitsLeft += 5
            if bitsLeft >= 8 {
                bitsLeft -= 8
                out.append(UInt8((buffer >> bitsLeft) & 0xFF))
            }
        }
        guard out.count == 20 else {
            throw AccountCryptoError.invalidRecoveryKey
        }
        return out
    }

    static func deriveRecoveryKeys(secret: Data) throws -> (authVerifier: String, wrapKey: SymmetricKey) {
        guard secret.count == 20 else {
            throw AccountCryptoError.invalidRecoveryKey
        }
        let ikm = SymmetricKey(data: secret)
        let authKey = HKDF<SHA256>.deriveKey(
            inputKeyMaterial: ikm,
            salt: hkdfRecoverySalt,
            info: Data("songjian.id.recovery.auth.v1".utf8),
            outputByteCount: 32
        )
        let wrapKey = HKDF<SHA256>.deriveKey(
            inputKeyMaterial: ikm,
            salt: hkdfRecoverySalt,
            info: Data("songjian.id.recovery.wrap.v1".utf8),
            outputByteCount: 32
        )
        let authBytes = authKey.withUnsafeBytes { Data($0) }
        return (b64uEncode(authBytes), wrapKey)
    }

    static func derivePRFWrapKey(prfOutput: Data, prfSalt: Data) -> SymmetricKey {
        HKDF<SHA256>.deriveKey(
            inputKeyMaterial: SymmetricKey(data: prfOutput),
            salt: prfSalt,
            info: hkdfPRFInfo,
            outputByteCount: 32
        )
    }

    static func unwrapMVK(wrapKey: SymmetricKey, wrappedMVK: String, aad: String) throws -> Data {
        let parts = wrappedMVK.trimmingCharacters(in: .whitespacesAndNewlines).split(separator: ":", omittingEmptySubsequences: false)
        guard parts.count == 3, parts[0] == "v1" else {
            throw AccountCryptoError.invalidWrappedMVK
        }
        let iv = try b64uDecode(String(parts[1]))
        let ctAndTag = try b64uDecode(String(parts[2]))
        let mvk = try aesGCMDecrypt(key: wrapKey, iv: iv, ctAndTag: ctAndTag, aad: Data(aad.utf8))
        guard mvk.count == 32 else {
            throw AccountCryptoError.invalidMVKLength(mvk.count)
        }
        return mvk
    }

    static func wrapMVK(wrapKey: SymmetricKey, mvk: Data, aad: String, ivData: Data? = nil) throws -> String {
        guard mvk.count == 32 else {
            throw AccountCryptoError.invalidMVKLength(mvk.count)
        }
        let nonce = try ivData.map { try AES.GCM.Nonce(data: $0) } ?? AES.GCM.Nonce()
        let sealed = try AES.GCM.seal(mvk, using: wrapKey, nonce: nonce, authenticating: Data(aad.utf8))
        let ctAndTag = sealed.ciphertext + sealed.tag
        return "v1:\(b64uEncode(Data(nonce))):\(b64uEncode(ctAndTag))"
    }

    static func generateECDHKeyPair() -> (privateKey: P256.KeyAgreement.PrivateKey, publicKeyB64u: String) {
        let priv = P256.KeyAgreement.PrivateKey()
        return (priv, b64uEncode(priv.publicKey.x963Representation))
    }

    static func deriveECDHWrapKey(sharedSecret: Data, context: String) -> SymmetricKey {
        HKDF<SHA256>.deriveKey(
            inputKeyMaterial: SymmetricKey(data: sharedSecret),
            salt: hkdfECDHSalt,
            info: Data(("songjian.id.handoff.v1:" + context).utf8),
            outputByteCount: 32
        )
    }

    static func unsealMVK(
        privateKey: P256.KeyAgreement.PrivateKey,
        sealed: SealedVaultKey,
        context: String
    ) throws -> Data {
        guard sealed.v == 1 else {
            throw AccountCryptoError.unsupportedSealedVaultKey
        }
        let peerBytes = try b64uDecode(sealed.epk)
        let peerPub = try P256.KeyAgreement.PublicKey(x963Representation: peerBytes)
        let shared = try privateKey.sharedSecretFromKeyAgreement(with: peerPub)
        let sharedData = shared.withUnsafeBytes { Data($0) }
        let wrapKey = deriveECDHWrapKey(sharedSecret: sharedData, context: context)
        let iv = try b64uDecode(sealed.iv)
        let ctAndTag = try b64uDecode(sealed.ct)
        let mvk = try aesGCMDecrypt(
            key: wrapKey,
            iv: iv,
            ctAndTag: ctAndTag,
            aad: Data(("handoff:v1:" + context).utf8)
        )
        guard mvk.count == 32 else {
            throw AccountCryptoError.invalidMVKLength(mvk.count)
        }
        return mvk
    }

    static func sealMVKForPeer(
        mvk: Data,
        peerPubB64u: String,
        context: String,
        ivData: Data? = nil
    ) throws -> SealedVaultKey {
        guard mvk.count == 32 else {
            throw AccountCryptoError.invalidMVKLength(mvk.count)
        }
        let peerBytes = try b64uDecode(peerPubB64u)
        let peerPub = try P256.KeyAgreement.PublicKey(x963Representation: peerBytes)
        let ephem = P256.KeyAgreement.PrivateKey()
        let shared = try ephem.sharedSecretFromKeyAgreement(with: peerPub)
        let sharedData = shared.withUnsafeBytes { Data($0) }
        let wrapKey = deriveECDHWrapKey(sharedSecret: sharedData, context: context)
        let nonce = try ivData.map { try AES.GCM.Nonce(data: $0) } ?? AES.GCM.Nonce()
        let sealed = try AES.GCM.seal(
            mvk,
            using: wrapKey,
            nonce: nonce,
            authenticating: Data(("handoff:v1:" + context).utf8)
        )
        let ctAndTag = sealed.ciphertext + sealed.tag
        return SealedVaultKey(
            v: 1,
            epk: b64uEncode(ephem.publicKey.x963Representation),
            iv: b64uEncode(Data(nonce)),
            ct: b64uEncode(ctAndTag)
        )
    }

    static func generatePKCE() -> (verifier: String, challenge: String) {
        var bytes = [UInt8](repeating: 0, count: 32)
        _ = SecRandomCopyBytes(kSecRandomDefault, bytes.count, &bytes)
        let verifier = b64uEncode(Data(bytes))
        return (verifier, pkceChallenge(verifier))
    }

    static func pkceChallenge(_ verifier: String) -> String {
        let sum = SHA256.hash(data: Data(verifier.utf8))
        return b64uEncode(Data(sum))
    }

    static func randomState() -> String {
        var bytes = [UInt8](repeating: 0, count: 24)
        _ = SecRandomCopyBytes(kSecRandomDefault, bytes.count, &bytes)
        return b64uEncode(Data(bytes))
    }

    static func aesGCMDecrypt(key: SymmetricKey, iv: Data, ctAndTag: Data, aad: Data) throws -> Data {
        guard ctAndTag.count >= 16 else {
            throw AccountCryptoError.invalidCiphertext
        }
        let nonce = try AES.GCM.Nonce(data: iv)
        let ct = ctAndTag.dropLast(16)
        let tag = ctAndTag.suffix(16)
        let box = try AES.GCM.SealedBox(nonce: nonce, ciphertext: ct, tag: tag)
        return try AES.GCM.open(box, using: key, authenticating: aad)
    }
}

/// Lossless JSON value wrapper used to preserve unknown / cross-platform subtrees (`desktop`)
/// during iOS E2EE merges without losing fields or precision.
enum JSONValue: Codable, Equatable, Sendable {
    case null
    case bool(Bool)
    case int(Int64)
    case double(Double)
    case string(String)
    case array([JSONValue])
    case object([String: JSONValue])

    init(from decoder: Decoder) throws {
        let c = try decoder.singleValueContainer()
        if c.decodeNil() {
            self = .null
        } else if let b = try? c.decode(Bool.self) {
            self = .bool(b)
        } else if let i = try? c.decode(Int64.self) {
            self = .int(i)
        } else if let d = try? c.decode(Double.self) {
            self = .double(d)
        } else if let s = try? c.decode(String.self) {
            self = .string(s)
        } else if let arr = try? c.decode([JSONValue].self) {
            self = .array(arr)
        } else if let obj = try? c.decode([String: JSONValue].self) {
            self = .object(obj)
        } else {
            throw DecodingError.dataCorruptedError(in: c, debugDescription: "Unsupported JSONValue")
        }
    }

    func encode(to encoder: Encoder) throws {
        var c = encoder.singleValueContainer()
        switch self {
        case .null: try c.encodeNil()
        case .bool(let b): try c.encode(b)
        case .int(let i): try c.encode(i)
        case .double(let d): try c.encode(d)
        case .string(let s): try c.encode(s)
        case .array(let arr): try c.encode(arr)
        case .object(let obj): try c.encode(obj)
        }
    }
}
