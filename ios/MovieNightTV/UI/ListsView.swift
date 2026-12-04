import SwiftUI
import MovieNightKit

/// My Lists: the Watchlist, Favorites, Your Ratings, the requests and the
/// person's own lists, each as a row; a row's name or See all opens the
/// whole of it as a grid.
struct ListsView: View {
    @Environment(TVModel.self) private var model
    @State private var lists = Loader<ListsOut>()
    @State private var rows: [String: [Card]] = [:]

    /// The three collections every person has, in the order shown.
    private let personal = [("watchlist", "Watchlist"), ("favorites", "Favorites"), ("ratings", "Your Ratings")]

    var body: some View {
        ScrollView {
            LazyVStack(alignment: .leading, spacing: 10) {
                ForEach(personal, id: \.0) { kind, name in
                    row(key: kind, title: name, source: .collection(kind), empty: "Nothing here yet.")
                }
                row(key: "requests", title: "Requests", source: .requests, empty: "No requests yet.", caption: RequestWords.caption)
                ForEach(lists.value?.lists ?? []) { l in
                    row(key: "list-\(l.id)", title: l.name, source: .list(l.id), empty: "Nothing here yet.")
                }
                if let e = lists.error, lists.value == nil {
                    ErrorState(message: e) { Task { await load() } }
                }
            }
            .padding(.vertical, 40)
        }
        .task { await load() }
        .onChange(of: model.refreshTick) { Task { await load() } }
    }

    @ViewBuilder
    private func row(key: String, title: String, source: GridSource, empty: String, caption: ((Card) -> String?)? = nil) -> some View {
        let items = rows[key]
        CardRow(title: title, more: (items?.count ?? 0) >= 20 ? Route.grid(source, title: title) : nil, id: key) {
            if let items, !items.isEmpty {
                ForEach(items) { PosterButton(card: $0, caption: caption?($0)) }
            } else if items != nil {
                // An empty row stays low, so the next row is in sight.
                Text(empty).foregroundStyle(.secondary).frame(height: 50)
            } else {
                ProgressView().frame(height: 120)
            }
        }
        .task(id: "\(key)|\(model.refreshTick)") {
            let page: PageOut? = try? await model.api.get(source.path + (source.path.contains("?") ? "&" : "?") + "page=1")
            rows[key] = page?.items ?? rows[key] ?? []
        }
    }

    private func load() async { await lists.load(model, "/api/v1/lists") }
}

/// A person's page: their photo, name, birth and a short biography, then
/// what they are known for.
struct PersonView: View {
    @Environment(TVModel.self) private var model
    let id: Int
    @State private var person = Loader<PersonOut>()

    var body: some View {
        ScrollView {
            if let p = person.value {
                VStack(alignment: .leading, spacing: 30) {
                    HStack(alignment: .top, spacing: 60) {
                        TVImage(path: p.photo, size: "w300", width: 300)
                            .frame(width: 300, height: 450)
                            .clipShape(RoundedRectangle(cornerRadius: 20, style: .continuous))
                        VStack(alignment: .leading, spacing: 16) {
                            Text(p.name ?? "").font(.system(size: 60, weight: .heavy)).accessibilityIdentifier("person-name")
                            let line = [p.knownFor, p.birthday.flatMap(Words.parseDate).map { "Born \($0.formatted(date: .long, time: .omitted))" }, p.placeOfBirth]
                                .compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " · ")
                            if !line.isEmpty { Text(line).font(.headline).foregroundStyle(.secondary) }
                            if let b = p.biography, !b.isEmpty {
                                Text(b).font(.callout).lineLimit(8).frame(maxWidth: 1200, alignment: .leading)
                            }
                        }
                        // The biography can be read: the focus may rest on it.
                        .focusable()
                    }
                    .padding(.horizontal, 80)
                    if !p.items.isEmpty {
                        CardRow(title: "Known For", id: "known-for") { ForEach(p.items) { PosterButton(card: $0) } }
                    }
                }
                .padding(.vertical, 40)
            } else if let e = person.error {
                ErrorState(message: e) { Task { await person.load(model, "/api/v1/person/\(id)") } }
            } else {
                ProgressView().frame(maxWidth: .infinity).padding(100)
            }
        }
        .task { await person.load(model, "/api/v1/person/\(id)") }
    }
}
