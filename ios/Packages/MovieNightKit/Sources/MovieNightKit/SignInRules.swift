import Foundation

/// The server's address as a TV takes it: typed once with a remote, so
/// "movienight.example.com" is enough (https:// is added), and only an
/// https:// address is taken. A TV signs in with a code and then keeps a
/// token for a year: sent over plain http, anyone on the network could
/// copy it, so http:// is refused with the reason rather than quietly
/// upgraded to an address the person did not type.
public enum ServerAddress {
    /// Why `input` can't be used, or nil when it can.
    public static func problem(_ input: String) -> String? {
        let s = input.trimmingCharacters(in: .whitespacesAndNewlines)
        let lower = s.lowercased()
        if s.isEmpty { return "Type your Movie Night address" }
        if lower.hasPrefix("http://") { return "Use the https:// address. Plain http:// would send your sign-in unprotected." }
        if s.contains("://") && !lower.hasPrefix("https://") { return "Use the https:// address" }
        if s.contains(" ") { return "An address has no spaces" }
        guard let host = URL(string: API.normalize(s))?.host, !host.isEmpty else { return "That address doesn't look right" }
        return nil
    }

    /// The address as shown under the sign-in code: no https://.
    public static func display(_ server: String) -> String {
        server.replacingOccurrences(of: #"^https?://"#, with: "", options: [.regularExpression, .caseInsensitive])
    }
}

/// The four digits of a profile's PIN as they are typed on the TV's pad:
/// digits only, never more than four, Delete takes the last one away.
public struct PinPad: Equatable, Sendable {
    public static let length = 4
    public private(set) var digits = ""

    public init() {}

    /// Adds a digit; true when that made the PIN whole (the pad then sends it).
    @discardableResult
    public mutating func press(_ digit: Int) -> Bool {
        guard (0...9).contains(digit), digits.count < Self.length else { return false }
        digits.append(String(digit))
        return isComplete
    }

    public mutating func delete() {
        if !digits.isEmpty { digits.removeLast() }
    }

    /// After a wrong PIN: empty again for the next try.
    public mutating func clear() { digits = "" }

    public var isComplete: Bool { digits.count == Self.length }
}
