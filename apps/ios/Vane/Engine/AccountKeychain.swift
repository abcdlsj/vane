import Foundation
import Security

enum AccountKeychain {
    static let service = "com.abcdlsj.vane.account"

    enum Key: String {
        case accessToken
        case refreshToken
        case mvk
    }

    private static var isMemoryOnly: Bool {
        let env = ProcessInfo.processInfo.environment
        return env["XCTestConfigurationFilePath"] != nil || env["VANE_NO_KEYCHAIN"] == "1"
    }

    private static var memoryStore: [String: Data] = [:]
    private static let lock = NSLock()

    static func save(_ data: Data, for key: Key) {
        if isMemoryOnly {
            lock.lock()
            memoryStore[key.rawValue] = data
            lock.unlock()
            return
        }

        let query: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: service,
            kSecAttrAccount as String: key.rawValue,
        ]
        SecItemDelete(query as CFDictionary)

        var attrs = query
        attrs[kSecValueData as String] = data
        attrs[kSecAttrAccessible as String] = kSecAttrAccessibleAfterFirstUnlock
        SecItemAdd(attrs as CFDictionary, nil)
    }

    static func saveString(_ value: String, for key: Key) {
        guard let data = value.data(using: .utf8) else { return }
        save(data, for: key)
    }

    static func loadData(for key: Key) -> Data? {
        if isMemoryOnly {
            lock.lock()
            let val = memoryStore[key.rawValue]
            lock.unlock()
            return val
        }

        let query: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: service,
            kSecAttrAccount as String: key.rawValue,
            kSecReturnData as String: true,
            kSecMatchLimit as String: kSecMatchLimitOne,
        ]
        var result: AnyObject?
        let status = SecItemCopyMatching(query as CFDictionary, &result)
        guard status == errSecSuccess, let data = result as? Data else {
            return nil
        }
        return data
    }

    static func loadString(for key: Key) -> String? {
        guard let data = loadData(for: key) else { return nil }
        return String(data: data, encoding: .utf8)
    }

    static func delete(_ key: Key) {
        if isMemoryOnly {
            lock.lock()
            memoryStore.removeValue(forKey: key.rawValue)
            lock.unlock()
            return
        }

        let query: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: service,
            kSecAttrAccount as String: key.rawValue,
        ]
        SecItemDelete(query as CFDictionary)
    }

    static func clearAll() {
        delete(.accessToken)
        delete(.refreshToken)
        delete(.mvk)
    }
}
