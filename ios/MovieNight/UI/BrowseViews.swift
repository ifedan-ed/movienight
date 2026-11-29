import SwiftUI
import MovieNightKit

/// Discover: TMDB's films or shows by sort and genre, as an endless grid.
struct DiscoverView: View {
    @Environment(AppModel.self) private var model
    @State private var media = "movie"
    @State private var sort = "popularity.desc"
    @State private var genre: Int?
    @State private var genres = Loader<GenresOut>()
    @State private var pager = Pager()

    static let sorts = [("popularity.desc", "Popular"), ("vote_average.desc", "Top rated"), ("primary_release_date.desc", "Newest")]

    private var base: String {
        "/api/v1/discover?media=\(media)&sort=\(sort)" + (genre.map { "&genre=\($0)" } ?? "")
    }

    var body: some View {
        CardGrid(pager: pager, empty: "Nothing matches these filters.") {
            VStack(spacing: 10) {
                Picker("Kind", selection: $media) {
                    Text("Movies").tag("movie")
                    Text("Shows").tag("tv")
                }
                .pickerStyle(.segmented)
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: 8) {
                        Menu {
                            Picker("Sort", selection: $sort) {
                                ForEach(Self.sorts, id: \.0) { Text($0.1).tag($0.0) }
                            }
                        } label: {
                            Chip(label: Self.sorts.first { $0.0 == sort }?.1 ?? "Sort", symbol: "arrow.up.arrow.down", on: true)
                        }
                        Chip(label: "All genres", on: genre == nil) { genre = nil }
                        ForEach(genres.value?.genres ?? []) { g in
                            Chip(label: g.name, on: genre == g.id) { genre = g.id }
                        }
                    }
                }
            }
            .padding(.horizontal)
            .padding(.bottom, 8)
        }
        .navigationTitle("Discover")
        .task(id: media) {
            genre = nil
            await genres.load(model, "/api/v1/genres?media=\(media)")
        }
        .task(id: base) { await pager.reset(model, base) }
    }
}

/// A small capsule toggle (filters, sorts).
struct Chip: View {
    let label: String
    var symbol: String? = nil
    var on: Bool = false
    var action: (() -> Void)? = nil

    var body: some View {
        if let action {
            Button(action: action) { content }.buttonStyle(.plain)
        } else {
            content
        }
    }

    private var content: some View {
        HStack(spacing: 5) {
            if let symbol { Image(systemName: symbol).font(.footnote.weight(.semibold)) }
            Text(label).font(.subheadline.weight(.semibold))
        }
        .padding(.horizontal, 14)
        .frame(minHeight: 36)
        .foregroundStyle(on ? Color.accentColor : .primary)
        .background(on ? Color.accentColor.opacity(0.16) : Color(.secondarySystemFill), in: Capsule())
        .contentShape(Capsule())
        .accessibilityAddTraits(on ? .isSelected : [])
    }
}

/// "See all" behind a Home row: the same row as an endless grid.
struct BrowseView: View {
    @Environment(AppModel.self) private var model
    let key: String
    let tab: String
    let title: String
    @State private var pager = Pager()

    var body: some View {
        CardGrid(pager: pager) { EmptyView() }
            .navigationTitle(title)
            .navigationBarTitleDisplayMode(.inline)
            .task { await pager.reset(model, "/api/v1/browse?key=\(API.enc(key))&tab=\(API.enc(tab))") }
    }
}

/// Watchlist, Favorites and Ratings, as grids, Movies / Shows.
struct CollectionView: View {
    @Environment(AppModel.self) private var model
    let kind: String
    @State private var media = ""
    @State private var pager = Pager()

    static let names = ["watchlist": "Watchlist", "favorites": "Favorites", "rated": "Your top rated", "ratings": "Your ratings"]

    var body: some View {
        CardGrid(pager: pager, empty: kind == "watchlist" ? "Your watchlist is empty" : "Nothing here yet") {
            Picker("Kind", selection: $media) {
                Text("All").tag("")
                Text("Movies").tag("movie")
                Text("Shows").tag("tv")
            }
            .pickerStyle(.segmented)
            .padding(.horizontal)
            .padding(.bottom, 8)
        }
        .navigationTitle(Self.names[kind] ?? "Collection")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            if let n = pager.count { ToolbarItem(placement: .status) { Text(Words.titles(n)).font(.footnote).foregroundStyle(.secondary) } }
        }
        .task(id: media) { await pager.reset(model, "/api/v1/collection/\(API.enc(kind))" + (media.isEmpty ? "" : "?media=\(media)")) }
    }
}

/// A person: photo, birth, the biography and what they're known for.
struct PersonView: View {
    @Environment(AppModel.self) private var model
    let id: Int
    @State private var person = Loader<PersonOut>()
    @State private var fullBio = false

    var body: some View {
        ScrollView {
            if let p = person.value {
                VStack(alignment: .leading, spacing: 14) {
                    HStack(spacing: 16) {
                        RemoteImage(path: p.photo, size: "h632", width: 104)
                            .frame(width: 104, height: 104).clipShape(Circle())
                        VStack(alignment: .leading, spacing: 4) {
                            if let k = p.knownFor { Text(k).font(.headline) }
                            Text([p.birthday.map { "Born \($0)" }, p.placeOfBirth].compactMap { $0 }.joined(separator: " · "))
                                .font(.subheadline).foregroundStyle(.secondary)
                        }
                    }
                    if let bio = p.biography, !bio.isEmpty {
                        Text(bio).font(.callout).foregroundStyle(.secondary).lineLimit(fullBio ? nil : 6)
                            .onTapGesture { withAnimation { fullBio.toggle() } }
                    }
                    Text("Known for").font(.title3.weight(.bold)).padding(.top, 6)
                    LazyVGrid(columns: [GridItem(.adaptive(minimum: 104, maximum: 160), spacing: 10, alignment: .top)], spacing: 16) {
                        ForEach(p.items) { c in
                            NavigationLink(value: c.route) {
                                GeometryReader { g in PosterCard(card: c, width: g.size.width) }.aspectRatio(0.5, contentMode: .fit)
                            }
                            .buttonStyle(.plain)
                        }
                    }
                }
                .padding()
            } else if let e = person.error {
                ErrorBox(message: e) { Task { await person.load(model, "/api/v1/person/\(id)", force: true) } }
            } else {
                ProgressView().padding(60)
            }
        }
        .navigationTitle(person.value?.name ?? "")
        .navigationBarTitleDisplayMode(.inline)
        .task { await person.load(model, "/api/v1/person/\(id)") }
    }
}
