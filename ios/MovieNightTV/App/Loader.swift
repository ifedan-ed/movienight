import Foundation
import Observation
import MovieNightKit

/// One answer from the server for a screen.
///
/// The last answer kept for this path (ResponseCache, up to a week old)
/// shows at once, then the server is asked; a fresh answer replaces it and
/// is kept for next time. With nothing to show the error does, with Try
/// again. A screen asks again when the model's refreshTick moves (the
/// player closed) or when it is told to.
@MainActor
@Observable
final class Loader<T: Decodable & Sendable> {
    private(set) var value: T?
    private(set) var error: String?
    private(set) var loading = false
    private var path: String?

    func load(_ model: TVModel, _ path: String) async {
        if path != self.path {
            self.path = path
            error = nil
            value = nil
            if let hit = model.cache.read(path), let v = try? API.decoder.decode(T.self, from: hit.data) { value = v }
        }
        loading = true
        defer { loading = false }
        do {
            let data = try await model.api.call("GET", path, body: nil)
            guard path == self.path else { return }
            value = try API.decoder.decode(T.self, from: data)
            error = nil
            model.cache.write(path, data)
        } catch is CancellationError {
        } catch let e as APIError {
            guard path == self.path else { return }
            if value == nil || !e.isOffline { error = e.message }
        } catch {
            guard path == self.path else { return }
            ErrorReporter.shared.capture(error, context: "decode \(T.self)")
            if value == nil { self.error = "Movie Night's answer couldn't be read" }
        }
    }

    /// Changes the shown value in place (a press the server has confirmed).
    func update(_ change: (inout T) -> Void) {
        guard var v = value else { return }
        change(&v)
        value = v
    }
}

/// An endless grid's pages (Movies, Shows, a list, a row's See all): the
/// next page is asked for as the focus nears the end of what is loaded.
@MainActor
@Observable
final class Pager {
    private(set) var items: [Card] = []
    private(set) var more = true
    private(set) var loading = false
    private(set) var error: String?
    private var page = 0
    private var base: String?

    /// Starts again with a new address (the sort or genre changed).
    func reset(_ model: TVModel, _ base: String) async {
        guard base != self.base else { return }
        self.base = base
        page = 0
        more = true
        items = []
        error = nil
        await next(model)
    }

    func next(_ model: TVModel) async {
        guard let base, more, !loading else { return }
        loading = true
        defer { loading = false }
        let n = page + 1
        do {
            let p: PageOut = try await model.api.get(base + (base.contains("?") ? "&" : "?") + "page=\(n)")
            guard base == self.base else { return }
            // A title on two pages (the order moved between them) shows once.
            var seen = Set(items.map(\.key))
            items += p.items.filter { seen.insert($0.key).inserted }
            page = n
            more = p.more && !p.items.isEmpty
            error = nil
        } catch is CancellationError {
        } catch {
            self.error = (error as? APIError)?.message ?? "Movie Night's answer couldn't be read"
            more = false
        }
    }

    /// Called as each card appears: the next page once the focus is
    /// within two rows of the end.
    func appeared(_ card: Card, _ model: TVModel) {
        guard let i = items.firstIndex(where: { $0.key == card.key }), i >= items.count - 12 else { return }
        Task { await next(model) }
    }
}
