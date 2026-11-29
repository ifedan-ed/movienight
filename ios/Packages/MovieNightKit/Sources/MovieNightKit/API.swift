import Foundation
#if canImport(FoundationNetworking)
import FoundationNetworking
#endif

/// A refusal or a failure, in the server's own words when it gave some.
/// status 0 means no answer at all (offline, a dead connection, a timeout):
/// the outbox keeps a change for later on 0, never on a real refusal.
public struct APIError: Error, LocalizedError, Equatable, Sendable {
    public var status: Int
    public var message: String
    public init(_ status: Int, _ message: String) { self.status = status; self.message = message }
    public var errorDescription: String? { message }
    public var isOffline: Bool { status == 0 }

    public static let noConnection = APIError(0, "No connection. Check your network.")
}

/// How the app talks to the network: URLSession in the app, a stand-in in
/// the tests (Tests/MovieNightKitTests/APITests.swift).
public protocol Transport: Sendable {
    func send(_ request: URLRequest) async throws -> (Data, HTTPURLResponse)
}

public struct URLSessionTransport: Transport {
    let session: URLSession
    public init(session: URLSession) { self.session = session }

    public func send(_ request: URLRequest) async throws -> (Data, HTTPURLResponse) {
        let (data, response) = try await session.data(for: request)
        guard let http = response as? HTTPURLResponse else { throw APIError.noConnection }
        return (data, http)
    }
}

/// The Movie Night API (/api/v1) with this device's token.
///
/// Every call carries `Authorization: Bearer mn_app_...` and
/// `X-Requested-With: movienight` (the server's CSRF guard asks it of every
/// write; sending it always costs nothing). A 401 means the token is gone:
/// signed out on the website, the device removed, or its sign-in ran out
/// after 90 days unused or a year. `onSignedOut` then gets the server's
/// reason, and the app goes back to sign-in.
public final class API: @unchecked Sendable {
    // server and token change at sign-in and sign-out, from the main actor,
    // while calls read them from any task: a lock keeps each read whole.
    private let lock = NSLock()
    private var _server: String
    private var _token: String?
    private let transport: Transport

    /// Called once per refused token, with the server's sentence, if any.
    public var onSignedOut: (@Sendable (String?) -> Void)?

    /// No answer in this long counts as no connection (a half-dead mobile
    /// connection), so the outbox and the refreshes behind it retry later.
    public static let timeout: TimeInterval = 20

    public static let decoder: JSONDecoder = {
        let d = JSONDecoder()
        d.keyDecodingStrategy = .convertFromSnakeCase
        return d
    }()

    public static let encoder: JSONEncoder = {
        let e = JSONEncoder()
        e.keyEncodingStrategy = .convertToSnakeCase
        return e
    }()

    public init(server: String, token: String?, transport: Transport) {
        _server = API.normalize(server)
        _token = token
        self.transport = transport
    }

    public var server: String { lock.withLock { _server } }
    public var token: String? { lock.withLock { _token } }

    public func configure(server: String, token: String?) {
        lock.withLock {
            _server = API.normalize(server)
            _token = token
        }
    }

    // ------------------------------------------------------------ helpers

    /// "movienight.example.com" → "https://movienight.example.com": https is
    /// assumed, a trailing slash dropped.
    public static func normalize(_ input: String) -> String {
        var s = input.trimmingCharacters(in: .whitespacesAndNewlines)
        if s.isEmpty { return "" }
        let lower = s.lowercased()
        if !lower.hasPrefix("http://") && !lower.hasPrefix("https://") { s = "https://" + s }
        while s.hasSuffix("/") { s.removeLast() }
        return s
    }

    /// A path the server gave ("/api/v1/stream/...") as a full address; a
    /// full address (the media service's own host) as it is.
    public func absolute(_ path: String) -> URL? {
        if path.hasPrefix("http://") || path.hasPrefix("https://") { return URL(string: path) }
        return URL(string: server + path)
    }

    /// TMDB's pictures from the server's own store (/img/{size}{path}),
    /// never image.tmdb.org: the phone never contacts TMDB. A full address
    /// (the made-up catalogue of the store screenshots) is used as it is.
    public func image(_ path: String?, size: String = "w342") -> URL? {
        guard let path, !path.isEmpty else { return nil }
        if path.hasPrefix("http://") || path.hasPrefix("https://") { return URL(string: path) }
        return URL(string: "\(server)/img/\(size)\(path)")
    }

    public var authHeaders: [String: String] {
        guard let token else { return [:] }
        return ["Authorization": "Bearer \(token)"]
    }

    /// Percent-encodes one path segment or query value.
    public static func enc(_ s: String) -> String {
        var allowed = CharacterSet.alphanumerics
        allowed.insert(charactersIn: "-._~")
        return s.addingPercentEncoding(withAllowedCharacters: allowed) ?? s
    }

    // ------------------------------------------------------------ calls

    public func get<T: Decodable>(_ path: String, timeout: TimeInterval = API.timeout) async throws -> T {
        try decode(try await call("GET", path, body: nil, timeout: timeout))
    }

    public func post<T: Decodable, B: Encodable>(_ path: String, _ body: B) async throws -> T {
        try decode(try await call("POST", path, body: try API.encoder.encode(body)))
    }

    @discardableResult
    public func post<T: Decodable>(_ path: String) async throws -> T {
        try decode(try await call("POST", path, body: Data("{}".utf8)))
    }

    public func put<T: Decodable, B: Encodable>(_ path: String, _ body: B) async throws -> T {
        try decode(try await call("PUT", path, body: try API.encoder.encode(body)))
    }

    public func patch<T: Decodable, B: Encodable>(_ path: String, _ body: B) async throws -> T {
        try decode(try await call("PATCH", path, body: try API.encoder.encode(body)))
    }

    public func delete(_ path: String) async throws {
        _ = try await call("DELETE", path, body: nil)
    }

    /// A raw call: the answer's bytes. `body` is JSON already.
    public func call(_ method: String, _ path: String, body: Data?, timeout: TimeInterval = API.timeout) async throws -> Data {
        guard let token else { throw APIError(401, "Signed out") } // nothing goes out once signed out
        guard let url = URL(string: server + path) else { throw APIError(400, "Bad address") }
        let (data, status) = try await send(method, url, body: body, token: token, timeout: timeout)
        if status == 401 {
            onSignedOut?(API.detail(data))
            throw APIError(401, "Signed out")
        }
        if !(200..<300).contains(status) {
            throw APIError(status, API.detail(data) ?? "Something went wrong (\(status))")
        }
        return data
    }

    /// Calls before there is a token (sign-in by password or code, the
    /// sign-in methods): the server's own sentence on failure.
    public func open<T: Decodable, B: Encodable>(_ method: String, server: String, _ path: String, _ body: B?) async throws -> T {
        guard let url = URL(string: API.normalize(server) + path) else { throw APIError(400, "Bad address") }
        let data = try body.map { try API.encoder.encode($0) }
        let (out, status) = try await send(method, url, body: data, token: nil, timeout: API.timeout)
        if !(200..<300).contains(status) {
            throw APIError(status, API.detail(out) ?? "Sign-in failed (\(status))")
        }
        return try decode(out)
    }

    /// Bytes of an address on the server (a subtitle file, a segment's
    /// head), with the token.
    public func fetch(_ url: URL, range: ClosedRange<Int>? = nil) async throws -> Data {
        var req = URLRequest(url: url, timeoutInterval: API.timeout)
        req.setValue("movienight", forHTTPHeaderField: "X-Requested-With")
        if let token { req.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization") }
        if let range { req.setValue("bytes=\(range.lowerBound)-\(range.upperBound)", forHTTPHeaderField: "Range") }
        let (data, http): (Data, HTTPURLResponse)
        do { (data, http) = try await transport.send(req) } catch let e as APIError { throw e } catch { throw APIError.noConnection }
        guard (200..<300).contains(http.statusCode) else { throw APIError(http.statusCode, "It didn't load (\(http.statusCode))") }
        return data
    }

    private func send(_ method: String, _ url: URL, body: Data?, token: String?, timeout: TimeInterval) async throws -> (Data, Int) {
        var req = URLRequest(url: url, timeoutInterval: timeout)
        req.httpMethod = method
        req.setValue("movienight", forHTTPHeaderField: "X-Requested-With")
        req.setValue("application/json", forHTTPHeaderField: "Accept")
        if let token { req.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization") }
        if let body {
            req.httpBody = body
            req.setValue("application/json", forHTTPHeaderField: "Content-Type")
        } else if method == "POST" {
            req.httpBody = Data("{}".utf8)
            req.setValue("application/json", forHTTPHeaderField: "Content-Type")
        }
        do {
            let (data, http) = try await transport.send(req)
            return (data, http.statusCode)
        } catch is CancellationError {
            throw CancellationError()
        } catch let e as APIError {
            throw e
        } catch let e as URLError where e.code == .cancelled {
            throw CancellationError()
        } catch {
            throw APIError.noConnection
        }
    }

    private func decode<T: Decodable>(_ data: Data) throws -> T {
        if T.self == Blank.self, let empty = Blank() as? T { return empty }
        do {
            return try API.decoder.decode(T.self, from: data.isEmpty ? Data("{}".utf8) : data)
        } catch {
            // A server answer this app can't read: a bug on one side, said
            // plainly (and reported, by the app's error reporter).
            throw APIError(-1, "Movie Night's answer couldn't be read")
        }
    }

    /// The server's sentence: Huma's `detail`.
    public static func detail(_ data: Data) -> String? {
        guard let obj = try? JSONSerialization.jsonObject(with: data) as? [String: Any] else { return nil }
        if let d = obj["detail"] as? String, !d.isEmpty { return d }
        return nil
    }

    /// The path of a title: /api/v1/title/{media}/{id}.
    public static func titlePath(_ media: String, _ id: Int) -> String {
        "/api/v1/title/\(enc(media))/\(id)"
    }
}

/// An answer whose body doesn't matter.
public struct Blank: Codable, Hashable, Sendable {
    public init() {}
}
