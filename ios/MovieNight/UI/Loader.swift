import Foundation
import Observation
import MovieNightKit

/// One answer from the server for a screen, cached on the phone.
///
/// The cached answer (if any, up to a week old) shows at once, then the
/// server is asked; a fresh answer replaces it and is kept for next time.
/// Without a connection the cached one stays and no error shows; with
/// nothing cached the error does, with a way to try again. A screen counts
/// as fresh for 60 seconds, so going back and forth doesn't ask again each
/// time, but the minute's refresh, coming back online or to the front, and a
/// pull do (AppModel.refreshTick).
@MainActor
@Observable
final class Loader<T: Decodable & Sendable> {
    private(set) var value: T?
    private(set) var error: String?
    private(set) var loading = false
    private var fetchedAt: Date?
    private var path: String?

    static var freshFor: TimeInterval { 60 }

    /// Loads `path`, from the cache first. `force` asks the server even
    /// while the answer is fresh (a pull, the minute's refresh).
    func load(_ model: AppModel, _ path: String, force: Bool = false) async {
        if path != self.path {
            self.path = path
            fetchedAt = nil
            error = nil
            value = nil
            if let hit = model.cache.read(path), let v = try? API.decoder.decode(T.self, from: hit.data) {
                value = v
            }
        }
        if !force, let fetchedAt, Date().timeIntervalSince(fetchedAt) < Self.freshFor { return }
        loading = true
        defer { loading = false }
        do {
            let data = try await model.api.call("GET", path, body: nil)
            guard path == self.path else { return }
            let v = try API.decoder.decode(T.self, from: data)
            value = v
            error = nil
            fetchedAt = Date()
            model.cache.write(path, data)
        } catch is CancellationError {
            return
        } catch let e as APIError {
            guard path == self.path else { return }
            if value == nil || !e.isOffline { error = e.message }
        } catch {
            guard path == self.path else { return }
            ErrorReporter.shared.capture(error, context: "decode \(T.self)")
            if value == nil { self.error = "Movie Night's answer couldn't be read" }
        }
    }

    /// Changes the shown value in place (a tap that the server will confirm).
    func update(_ change: (inout T) -> Void) {
        guard var v = value else { return }
        change(&v)
        value = v
    }
}

/// An endless grid's pages: Discover, Browse, a list, a collection.
@MainActor
@Observable
final class Pager {
    private(set) var items: [Card] = []
    private(set) var more = true
    private(set) var loading = false
    private(set) var error: String?
    private(set) var note: String?
    private(set) var count: Int?
    private var page = 0
    private var base: String?

    /// Starts again with a new address (the filters changed).
    func reset(_ model: AppModel, _ base: String) async {
        guard base != self.base else { return }
        self.base = base
        page = 0
        more = true
        items = []
        error = nil
        note = nil
        count = nil
        // The first page from the cache, so a grid opens at once offline.
        if let hit = model.cache.read(url(base, 1)), let p = try? API.decoder.decode(PageOut.self, from: hit.data) {
            items = p.items
            count = p.count
        }
        await next(model, replacing: true)
    }

    func refresh(_ model: AppModel) async {
        guard let base else { return }
        page = 0
        more = true
        await next(model, replacing: true)
        _ = base
    }

    func next(_ model: AppModel, replacing: Bool = false) async {
        guard let base, more, !loading else { return }
        loading = true
        defer { loading = false }
        let n = page + 1
        do {
            let path = url(base, n)
            let data = try await model.api.call("GET", path, body: nil)
            guard base == self.base else { return }
            let p = try API.decoder.decode(PageOut.self, from: data)
            if n == 1 { model.cache.write(path, data) }
            var seen = replacing ? Set<String>() : Set(items.map(\.key))
            let fresh = p.items.filter { seen.insert($0.key).inserted }
            items = replacing ? fresh : items + fresh
            page = n
            more = p.more && !p.items.isEmpty
            note = more ? nil : p.note
            if let c = p.count { count = c }
            error = nil
        } catch is CancellationError {
        } catch let e as APIError {
            if !(e.isOffline && !items.isEmpty) { error = e.message }
            more = false
        } catch {
            self.error = "Movie Night's answer couldn't be read"
            more = false
        }
    }

    private func url(_ base: String, _ page: Int) -> String {
        base + (base.contains("?") ? "&" : "?") + "page=\(page)"
    }
}
