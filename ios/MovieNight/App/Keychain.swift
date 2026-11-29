import Foundation
import Security

/// The few secrets the app keeps, in the iOS Keychain: the device token
/// (mn_app_...), this device's id on the server, the server's address, and
/// per server the "known device" card a password sign-in returns.
///
/// Items are readable after the phone's first unlock (so a play resumed in
/// the background, or a notification opened from the lock screen, can still
/// reach the server) and never leave this device: no iCloud Keychain sync,
/// no backups to another phone. The Expo app kept the same names (through
/// expo-secure-store's service), so the store app's update finds the
/// person still signed in.
enum Keychain {
    /// The service and account expo-secure-store gives an item made
    /// without biometric protection ("app:no-auth", the key's bytes as
    /// account and generic attribute): the same items the Expo app wrote,
    /// so updating from it keeps the person signed in.
    private static let service = "app:no-auth"

    static func get(_ key: String) -> String? {
        var query = base(key)
        query[kSecReturnData as String] = true
        query[kSecMatchLimit as String] = kSecMatchLimitOne
        var out: CFTypeRef?
        guard SecItemCopyMatching(query as CFDictionary, &out) == errSecSuccess, let data = out as? Data else { return nil }
        return String(data: data, encoding: .utf8)
    }

    static func set(_ key: String, _ value: String?) {
        guard let value else { remove(key); return }
        let data = Data(value.utf8)
        let attrs: [String: Any] = [
            kSecValueData as String: data,
            kSecAttrAccessible as String: kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly,
        ]
        let status = SecItemUpdate(base(key) as CFDictionary, attrs as CFDictionary)
        if status == errSecItemNotFound {
            var add = base(key)
            add.merge(attrs) { $1 }
            SecItemAdd(add as CFDictionary, nil)
        }
    }

    static func remove(_ key: String) {
        SecItemDelete(base(key) as CFDictionary)
    }

    private static func base(_ key: String) -> [String: Any] {
        [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: service,
            kSecAttrAccount as String: Data(key.utf8),
            kSecAttrGeneric as String: Data(key.utf8),
        ]
    }
}
