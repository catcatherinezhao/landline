import Foundation
import Security

struct Pairing: Equatable, Sendable {
    var serverURL: URL
    var token: String
    var agentId: String
    var deviceName: String

    var host: String {
        guard let host = serverURL.host() else { return serverURL.absoluteString }
        if let port = serverURL.port { return "\(host):\(port)" }
        return host
    }
}

/// Token and server URL in the Keychain. Items are readable after the first unlock,
/// so the Siri intent works when the phone is locked.
enum KeychainStore {
    private static let service = "app.landline.voice"
    private enum Account: String, CaseIterable {
        case token, serverURL = "server_url", agentId = "agent_id", deviceName = "device_name"
    }

    static func save(_ pairing: Pairing) {
        set(pairing.token, for: .token)
        set(pairing.serverURL.absoluteString, for: .serverURL)
        set(pairing.agentId, for: .agentId)
        set(pairing.deviceName, for: .deviceName)
    }

    static func load() -> Pairing? {
        guard let token = get(.token), !token.isEmpty,
              let raw = get(.serverURL), let url = URL(string: raw) else { return nil }
        return Pairing(serverURL: url, token: token, agentId: get(.agentId) ?? "", deviceName: get(.deviceName) ?? "")
    }

    static func clear() {
        for account in Account.allCases {
            SecItemDelete(query(account) as CFDictionary)
            #if targetEnvironment(simulator)
            UserDefaults.standard.removeObject(forKey: fallbackKey(account))
            #endif
        }
    }

    private static func query(_ account: Account) -> [String: Any] {
        [kSecClass as String: kSecClassGenericPassword,
         kSecAttrService as String: service,
         kSecAttrAccount as String: account.rawValue]
    }

    private static func set(_ value: String, for account: Account) {
        SecItemDelete(query(account) as CFDictionary)
        var item = query(account)
        item[kSecValueData as String] = Data(value.utf8)
        item[kSecAttrAccessible as String] = kSecAttrAccessibleAfterFirstUnlock
        let status = SecItemAdd(item as CFDictionary, nil)
        #if targetEnvironment(simulator)
        // An unsigned Simulator build has no Keychain entitlement. Device builds never use this path.
        if status != errSecSuccess { UserDefaults.standard.set(value, forKey: fallbackKey(account)) }
        #else
        _ = status
        #endif
    }

    private static func get(_ account: Account) -> String? {
        var q = query(account)
        q[kSecReturnData as String] = true
        q[kSecMatchLimit as String] = kSecMatchLimitOne
        var out: CFTypeRef?
        if SecItemCopyMatching(q as CFDictionary, &out) == errSecSuccess, let data = out as? Data {
            return String(data: data, encoding: .utf8)
        }
        #if targetEnvironment(simulator)
        return UserDefaults.standard.string(forKey: fallbackKey(account))
        #else
        return nil
        #endif
    }

    #if targetEnvironment(simulator)
    private static func fallbackKey(_ account: Account) -> String { "sim.keychain." + account.rawValue }
    #endif
}
