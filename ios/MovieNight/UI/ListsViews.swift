import SwiftUI
import MovieNightKit

/// Lists: Watchlist, Favorites and Ratings, the person's own lists, then
/// Movie Night's and MDBList's; filter by Starred, Yours and the others.
/// A star keeps a list here, the house puts it on Home.
struct ListsView: View {
    @Environment(AppModel.self) private var model
    @State private var lists = Loader<ListsOut>()
    @State private var filter = "all"

    static let groups = [("mine", "Your lists"), ("shared", "Movie Night lists"), ("mdblist", "MDBList lists")]

    var body: some View {
        List {
            Picker("Show", selection: $filter) {
                Text("All").tag("all")
                Text("Starred").tag("starred")
                Text("Yours").tag("mine")
            }
            .pickerStyle(.segmented)
            .listRowBackground(Color.clear)
            .listRowInsets(EdgeInsets(top: 4, leading: 0, bottom: 4, trailing: 0))

            if let d = lists.value {
                if filter != "starred" {
                    Section("Yours") {
                        special("Watchlist", d.watchlist, "bookmark", "watchlist")
                        special("Favorites", d.favorites, "heart", "favorites")
                        special("Ratings", d.ratings, "star", "ratings")
                    }
                }
                ForEach(Self.groups, id: \.0) { g, label in
                    let shown = d.lists.filter { $0.group == g && (filter == "all" || (filter == "starred" ? $0.starred : $0.group == filter)) }
                    if !shown.isEmpty {
                        Section(g == "mine" && filter != "starred" ? "Your lists" : label) {
                            ForEach(shown) { l in listRow(l) }
                        }
                    }
                }
                if filter == "starred", !d.lists.contains(where: \.starred) {
                    ContentUnavailableView("No starred lists", systemImage: "star")
                        .listRowBackground(Color.clear)
                }
            } else if let e = lists.error {
                ErrorBox(message: e) { Task { await lists.load(model, "/api/v1/lists", force: true) } }
            } else {
                ProgressView().frame(maxWidth: .infinity)
            }
        }
        .navigationTitle("Lists")
        .refreshable { await lists.load(model, "/api/v1/lists", force: true) }
        .task { await lists.load(model, "/api/v1/lists") }
        .onChange(of: model.refreshTick) { Task { await lists.load(model, "/api/v1/lists", force: true) } }
    }

    private func special(_ name: String, _ c: PersonalCollection, _ symbol: String, _ kind: String) -> some View {
        NavigationLink(value: Route.collection(kind)) {
            HStack(spacing: 12) {
                Collage(posters: c.posters)
                VStack(alignment: .leading, spacing: 2) {
                    Label(name, systemImage: symbol).font(.headline)
                    Text(Words.titles(c.count)).font(.subheadline).foregroundStyle(.secondary)
                }
            }
        }
    }

    private func listRow(_ l: ListSummary) -> some View {
        NavigationLink(value: Route.list(l.id)) {
            HStack(spacing: 12) {
                Collage(posters: l.posters)
                VStack(alignment: .leading, spacing: 2) {
                    Text(l.name).font(.headline).lineLimit(2)
                    Text([l.kind == "smart" ? "Smart list" : (l.group == "mine" ? nil : l.by), l.count.map(Words.titles)]
                        .compactMap { $0 }.joined(separator: " · "))
                        .font(.subheadline).foregroundStyle(.secondary)
                }
                Spacer()
                if l.pinned { Image(systemName: "house.fill").font(.caption).foregroundStyle(Color.accentColor) }
            }
        }
        .swipeActions(edge: .trailing) {
            Button { Task { await flag(l, "starred") } } label: { Label(l.starred ? "Unstar" : "Star", systemImage: l.starred ? "star.slash" : "star") }
                .tint(.orange)
            Button { Task { await flag(l, "pinned") } } label: { Label(l.pinned ? "Off Home" : "On Home", systemImage: "house") }
                .tint(.blue)
        }
    }

    private func flag(_ l: ListSummary, _ field: String) async {
        let on = field == "starred" ? !l.starred : !l.pinned
        lists.update { d in
            if let i = d.lists.firstIndex(where: { $0.id == l.id }) {
                if field == "starred" { d.lists[i].starred = on } else { d.lists[i].pinned = on }
            }
        }
        do {
            let _: ListFlags = try await model.api.patch("/api/v1/lists/\(l.id)", [field: on])
            model.say(field == "pinned" ? (on ? "On Home now" : "Removed from Home") : (on ? "Starred" : "Unstarred"))
        } catch {
            model.fail(error)
            await lists.load(model, "/api/v1/lists", force: true)
        }
    }
}

/// Up to four posters overlapping, a list's cover.
struct Collage: View {
    let posters: [String]

    var body: some View {
        ZStack(alignment: .leading) {
            ForEach(Array(posters.prefix(3).enumerated()), id: \.offset) { i, p in
                RemoteImage(path: p, size: "w185", width: 40).frame(width: 40, height: 60)
                    .clipShape(RoundedRectangle(cornerRadius: 5, style: .continuous))
                    .overlay(RoundedRectangle(cornerRadius: 5).stroke(Color(.systemBackground), lineWidth: 1))
                    .offset(x: CGFloat(i) * 16)
                    .zIndex(Double(3 - i))
            }
            if posters.isEmpty {
                RoundedRectangle(cornerRadius: 5).fill(Color(.secondarySystemFill)).frame(width: 40, height: 60)
            }
        }
        .frame(width: 72, height: 60, alignment: .leading)
    }
}

/// One list: Movies / Shows, sort, star, on Home, copy to the person's lists.
struct ListPageView: View {
    @Environment(AppModel.self) private var model
    let id: Int
    @State private var meta = Loader<ListOut>()
    @State private var pager = Pager()
    @State private var media = ""
    @State private var sort = "list"

    static let sorts = [("list", "List order"), ("added", "Recently added"), ("title", "Title"), ("year", "Newest"), ("rating", "Highest rated")]

    private var base: String { "/api/v1/lists/\(id)?sort=\(sort)" + (media.isEmpty ? "" : "&media=\(media)") }

    var body: some View {
        CardGrid(pager: pager, empty: "This list is empty") {
            if let m = meta.value {
                VStack(alignment: .leading, spacing: 10) {
                    Text([m.group == "mine" ? (m.kind == "smart" ? "Smart list" : "Your list") : m.by, m.count.map(Words.titles)]
                        .compactMap { $0 }.joined(separator: " · "))
                        .font(.subheadline).foregroundStyle(.secondary)
                    if m.notShown > 0 {
                        Text("\(m.notShown) without a TMDB id can't be shown").font(.footnote).foregroundStyle(.secondary)
                    }
                    if m.kind != "smart" && m.movies > 0 && m.shows > 0 {
                        Picker("Kind", selection: $media) {
                            Text("All").tag("")
                            Text("Movies \(m.movies)").tag("movie")
                            Text("Shows \(m.shows)").tag("tv")
                        }
                        .pickerStyle(.segmented)
                    }
                }
                .padding(.horizontal)
                .padding(.bottom, 8)
            }
        }
        .navigationTitle(meta.value?.name ?? "List")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            if let m = meta.value {
                ToolbarItem(placement: .primaryAction) {
                    Menu {
                        Button { Task { await flag("starred", !m.starred) } } label: { Label(m.starred ? "Unstar" : "Star", systemImage: m.starred ? "star.fill" : "star") }
                        Button { Task { await flag("pinned", !m.pinned) } } label: { Label(m.pinned ? "Remove from Home" : "Show on Home", systemImage: "house") }
                        if m.kind != "smart" {
                            Picker("Sort", selection: $sort) { ForEach(Self.sorts, id: \.0) { Text($0.1).tag($0.0) } }
                        }
                        if m.kind == "list" && !m.editable {
                            Button { Task { await copy() } } label: { Label("Copy to my lists", systemImage: "doc.on.doc") }
                        }
                    } label: { Image(systemName: "ellipsis.circle") }
                    .accessibilityLabel("List options")
                }
            }
        }
        .task { await meta.load(model, "/api/v1/lists/\(id)?page=1") }
        .task(id: base) { await pager.reset(model, base) }
    }

    private func flag(_ field: String, _ on: Bool) async {
        do {
            let r: ListFlags = try await model.api.patch("/api/v1/lists/\(id)", [field: on])
            meta.update { $0.starred = r.starred; $0.pinned = r.pinned }
            model.say(field == "pinned" ? (r.pinned ? "On Home now" : "Removed from Home") : (r.starred ? "Starred" : "Unstarred"))
        } catch { model.fail(error) }
    }

    private func copy() async {
        do {
            let r: NewID = try await model.api.post("/api/v1/lists/\(id)/copy")
            model.say("Copied to your lists")
            model.pendingLink = .list(r.id)
        } catch { model.fail(error) }
    }
}
