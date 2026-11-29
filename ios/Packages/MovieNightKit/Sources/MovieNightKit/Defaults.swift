import Foundation

// Fields the server may leave out (a newer field, or one it only sends when
// set) decode to a plain value instead of an optional: `@Default.False var
// inLibrary: Bool` reads a missing or null `in_library` as false. Without
// this every screen would be full of `?? false`, and with plain
// non-optional properties one missing field would fail the whole answer,
// which is how an older app breaks on a newer server.

public protocol DefaultValue {
    associatedtype Value: Codable & Hashable
    static var value: Value { get }
}

@propertyWrapper
public struct DefaultDecoded<D: DefaultValue>: Codable, Hashable {
    public var wrappedValue: D.Value
    public init(wrappedValue: D.Value = D.value) { self.wrappedValue = wrappedValue }

    public init(from decoder: Decoder) throws {
        let c = try decoder.singleValueContainer()
        wrappedValue = c.decodeNil() ? D.value : try c.decode(D.Value.self)
    }

    public func encode(to encoder: Encoder) throws {
        var c = encoder.singleValueContainer()
        try c.encode(wrappedValue)
    }
}

extension KeyedDecodingContainer {
    // The synthesized Codable asks for the wrapper by key; a missing key is
    // the default, not an error.
    public func decode<D>(_ type: DefaultDecoded<D>.Type, forKey key: Key) throws -> DefaultDecoded<D> {
        try decodeIfPresent(type, forKey: key) ?? DefaultDecoded<D>()
    }
}

public enum Default {
    public enum FalseValue: DefaultValue { public static var value: Bool { false } }
    public enum TrueValue: DefaultValue { public static var value: Bool { true } }
    public enum ZeroValue: DefaultValue { public static var value: Int { 0 } }
    public enum ZeroDoubleValue: DefaultValue { public static var value: Double { 0 } }
    public enum EmptyStringValue: DefaultValue { public static var value: String { "" } }
    public enum EmptyList<T: Codable & Hashable>: DefaultValue { public static var value: [T] { [] } }

    public typealias False = DefaultDecoded<FalseValue>
    public typealias True = DefaultDecoded<TrueValue>
    public typealias Zero = DefaultDecoded<ZeroValue>
    public typealias ZeroDouble = DefaultDecoded<ZeroDoubleValue>
    public typealias Blank = DefaultDecoded<EmptyStringValue>
    public typealias List<T: Codable & Hashable> = DefaultDecoded<EmptyList<T>>
}

extension DefaultDecoded: Sendable where D.Value: Sendable {}
