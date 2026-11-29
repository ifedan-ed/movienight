import Foundation

/// Changes made on this phone, kept until the server has them: watchlist,
/// favourites, ratings, lists, watched, episode ticks, hearts and ratings.
///
/// Each change is sent at once when online; offline (or on a dropped
/// connection) it waits in a file on the phone, and the queue is sent in
/// order as soon as the connection is back, before anything is refreshed,
/// so what the server says afterwards already includes it. Retries wait 2 s,
/// then twice as long each time, up to a minute. A change the server
/// refuses for good (a 4xx other than 401, 408 or 429: a list that was
/// deleted) is dropped and the person is told, never silently.
public actor Outbox {
    public struct Item: Codable, Hashable, Sendable {
        public var id: String
        public var method: String
        public var path: String
        public var body: Data?
        /// Replaces an older change with the same key that hasn't gone yet.
        public var key: String?
        public var at: Date
    }

    private let api: API
    private let file: URL
    private var items: [Item]
    private var flushing: Task<Void, Never>?
    private var retry: Task<Void, Never>?
    private var backoff: TimeInterval = 2
    private let isOnline: @Sendable () -> Bool

    /// Told with a plain sentence when the server refuses a change for good.
    public var onRefused: (@Sendable (String) -> Void)?
    /// Told whenever the queue empties after sending something (screens refresh).
    public var onSynced: (@Sendable () -> Void)?
    /// Told whenever the count of waiting changes moves.
    public var onCount: (@Sendable (Int) -> Void)?

    public init(api: API, file: URL, isOnline: @escaping @Sendable () -> Bool) {
        self.api = api
        self.file = file
        self.isOnline = isOnline
        items = (try? JSONDecoder().decode([Item].self, from: Data(contentsOf: file))) ?? []
    }

    public func setHandlers(refused: (@Sendable (String) -> Void)?, synced: (@Sendable () -> Void)?, count: (@Sendable (Int) -> Void)?) {
        onRefused = refused
        onSynced = synced
        onCount = count
        count?(items.count)
    }

    public var waiting: Int { items.count }

    /// Queues a change and tries to send it now. `body` is encoded as JSON.
    public func send<B: Encodable & Sendable>(_ method: String, _ path: String, _ body: B?, key: String? = nil) async {
        let data = try? body.map { try API.encoder.encode($0) }
        await enqueue(method, path, data ?? nil, key: key)
    }

    public func send(_ method: String, _ path: String, key: String? = nil) async {
        await enqueue(method, path, nil, key: key)
    }

    private func enqueue(_ method: String, _ path: String, _ body: Data?, key: String?) async {
        if let key { items.removeAll { $0.key == key } }
        items.append(Item(id: UUID().uuidString, method: method, path: path, body: body, key: key, at: Date()))
        persist()
        await flush()
    }

    /// Sends what's waiting, in order. Stops at the first change that can't
    /// go yet (no connection, server trouble) and leaves it and the rest.
    public func flush() async {
        if let flushing { await flushing.value; return }
        let task = Task { await self.run() }
        flushing = task
        await task.value
        flushing = nil
    }

    private func run() async {
        var sent = 0
        var stuck = false
        while let it = items.first, isOnline() {
            do {
                _ = try await api.call(it.method, it.path, body: it.body ?? (it.method == "POST" ? Data("{}".utf8) : nil))
            } catch let e as APIError {
                if e.status == 0 || e.status == 401 || e.status == 408 || e.status == 429 || e.status >= 500 {
                    stuck = true
                    break
                }
                onRefused?("A change couldn't be saved: \(e.message)")
            } catch {
                stuck = true
                break
            }
            items.removeFirst()
            sent += 1
            persist()
        }
        if sent > 0 && items.isEmpty { onSynced?() }
        retry?.cancel()
        retry = nil
        if stuck && isOnline() {
            let wait = backoff
            backoff = min(backoff * 2, 60)
            retry = Task { [weak self] in
                try? await Task.sleep(nanoseconds: UInt64(wait * 1_000_000_000))
                if Task.isCancelled { return }
                await self?.flush()
            }
        } else {
            backoff = 2
        }
    }

    /// Signing out: what's waiting was that person's, so it never goes.
    /// Returns how many changes were thrown away, so the person is told.
    @discardableResult
    public func clear() -> Int {
        let lost = items.count
        items = []
        retry?.cancel()
        retry = nil
        backoff = 2
        persist()
        return lost
    }

    private func persist() {
        try? FileManager.default.createDirectory(at: file.deletingLastPathComponent(), withIntermediateDirectories: true)
        if let data = try? JSONEncoder().encode(items) { try? data.write(to: file, options: .atomic) }
        onCount?(items.count)
    }
}

/// What the server said last, kept on the phone for a week, so the app
/// opens at once and works without a connection. Keyed by the request's
/// path; emptied at sign-out and at a profile switch (it was the other
/// profile's).
public final class ResponseCache: @unchecked Sendable {
    public static let maxAge: TimeInterval = 7 * 24 * 3600
    private let dir: URL
    private let lock = NSLock()

    public init(dir: URL) {
        self.dir = dir
        try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
    }

    private func file(_ key: String) -> URL {
        // A short stable file name for any path (FNV-1a, 64 bits).
        var h: UInt64 = 0xcbf2_9ce4_8422_2325
        for b in key.utf8 { h = (h ^ UInt64(b)) &* 0x100_0000_01b3 }
        return dir.appendingPathComponent(String(h, radix: 16) + ".json")
    }

    public func read(_ key: String) -> (data: Data, at: Date)? {
        lock.withLock {
            let f = file(key)
            guard let attrs = try? FileManager.default.attributesOfItem(atPath: f.path),
                  let at = attrs[.modificationDate] as? Date, Date().timeIntervalSince(at) < Self.maxAge,
                  let data = try? Data(contentsOf: f) else { return nil }
            return (data, at)
        }
    }

    public func write(_ key: String, _ data: Data) {
        lock.withLock { try? data.write(to: file(key), options: .atomic) }
    }

    public func clear() {
        lock.withLock {
            try? FileManager.default.removeItem(at: dir)
            try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        }
    }
}
