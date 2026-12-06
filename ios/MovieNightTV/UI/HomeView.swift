import SwiftUI
import MovieNightKit

/// One of Home's three tabs, as on the website and the Android TV app:
/// For You (films and shows together), Movies or Shows. Each is built from
/// the person's own Home rows for it (the website's Home rows screen: which
/// rows, their order, the lists and AI rows chosen), so the tab bar's Home,
/// Movies and Shows are those three tabs.
enum HomeTab: String, CaseIterable {
    case forYou = "for_you"
    case movies
    case shows

    /// What the tab browses by sort and genre (Discover's media), nil for
    /// For You, which mixes both.
    var media: String? {
        switch self {
        case .forYou: return nil
        case .movies: return "movie"
        case .shows: return "tv"
        }
    }
}

/// A Home tab: the focused title's picture fills the screen behind its
/// name and plot (the spotlight), and the rows sit below it. Movies and
/// Shows first offer Browse (every title of theirs by sort and genre, the
/// website's Discover), then all tabs show the tab's Featured titles,
/// Continue watching and Up next as wide cards (Play at once), and the
/// rows chosen on the website's Home rows screen, each with See all when
/// the server has more of it.
struct HomeView: View {
    @Environment(TVModel.self) private var model
    var tab: HomeTab = .forYou
    @State private var spec = Loader<HomeOut>()
    @State private var hero = Loader<CardsOut>()
    @State private var genres = Loader<GenresOut>()
    @State private var spot: Spotlight?

    var body: some View {
        ZStack(alignment: .topLeading) {
            Backdrop(spot: spot)
            ScrollView(.vertical) {
                LazyVStack(alignment: .leading, spacing: 10) {
                    SpotlightText(spot: spot)
                        .frame(height: 420, alignment: .bottomLeading)
                        .padding(.horizontal, 80)
                    if let media = tab.media {
                        BrowseChoices(media: media, genres: genres.value?.genres ?? [])
                    }
                    if let items = hero.value?.items, !items.isEmpty {
                        CardRow(title: "Featured", id: "featured") {
                            ForEach(items) { PosterButton(card: $0, caption: $0.heroLabel) }
                        }
                    }
                    if let e = spec.error, spec.value == nil {
                        ErrorState(message: e) { Task { await load() } }
                    } else if let rows = spec.value?.rows {
                        if rows.isEmpty {
                            // Every row of this tab turned off (the website's Home rows screen).
                            Text("No rows on this tab").font(.headline).foregroundStyle(.secondary)
                                .frame(maxWidth: .infinity).padding(60)
                                .accessibilityIdentifier("home-empty")
                        }
                        ForEach(rows) { r in
                            HomeRowGroup(tab: tab.rawValue, spec: r)
                        }
                    } else {
                        ProgressView().frame(maxWidth: .infinity).padding(60)
                    }
                }
                .padding(.bottom, 80)
            }
        }
        .environment(\.spotlight, { s in withAnimation(.easeInOut(duration: 0.35)) { spot = s } })
        .task { await load() }
        .onChange(of: model.refreshTick) { Task { await load() } }
    }

    /// The tab's rows, its Featured titles and (Movies and Shows) the
    /// genres for Browse, side by side; each shows the last answer kept
    /// at once (Loader) while the fresh one comes.
    private func load() async {
        async let a: () = spec.load(model, "/api/v1/home?tab=\(tab.rawValue)")
        async let b: () = hero.load(model, "/api/v1/hero?tab=\(tab.rawValue)")
        async let c: () = loadGenres()
        _ = await (a, b, c)
        // Before anything has the focus, the first featured title is the spotlight.
        if spot == nil, let first = hero.value?.items.first { spot = first.spot }
    }

    private func loadGenres() async {
        guard let media = tab.media else { return }
        await genres.load(model, "/api/v1/genres?media=\(media)")
    }
}

/// Movies' and Shows' way into every title of theirs (the website's
/// Discover): Browse, then each genre, as a row of choices. Each opens the
/// browse page (sort and genre above an endless grid), that genre already
/// chosen. Its own focus section, so down from it lands in Featured.
struct BrowseChoices: View {
    let media: String
    let genres: [Genre]

    var body: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 24) {
                NavigationLink(value: Route.browse(media: media, genre: nil)) {
                    Label(BrowseView.title(media), systemImage: "square.grid.3x3").font(.callout.weight(.semibold))
                }
                .buttonStyle(ChoiceStyle(on: false))
                .accessibilityIdentifier("browse-all")
                ForEach(genres) { g in
                    NavigationLink(value: Route.browse(media: media, genre: g.id)) {
                        Text(g.name).font(.callout.weight(.semibold))
                    }
                    .buttonStyle(ChoiceStyle(on: false))
                    .accessibilityIdentifier("browse-genre-\(g.id)")
                }
            }
            .padding(.horizontal, 80)
            .padding(.vertical, 24)
        }
        .scrollClipDisabled()
        .focusSection()
    }
}

/// One of the website's Home rows: the server answers it as one or more
/// rows (a "Because you watched" group is several).
struct HomeRowGroup: View {
    @Environment(TVModel.self) private var model
    let tab: String
    let spec: HomeRowSpec
    @State private var rows = Loader<RowsOut>()

    private var path: String { "/api/v1/rows/\(API.enc(spec.key))?tab=\(tab)" }

    var body: some View {
        // A VStack, not a bare ForEach: with no rows yet the ForEach is no
        // view at all, so its .task never started and no Home row ever
        // loaded (the iPhone's HomeRowGroup had the same fix). The 1-point
        // placeholder gives the lazy stack something to show until then.
        VStack(alignment: .leading, spacing: 10) {
            if rows.value == nil { Color.clear.frame(height: 1) }
            ForEach(rows.value?.rows ?? []) { row in
                if !row.isEmpty {
                    switch row {
                    case let .posters(id, title, _, _, more, items):
                        CardRow(title: title, more: more.map { Route.grid(.browse(key: $0.key, tab: tab), title: $0.title) }, id: id) {
                            ForEach(items) { PosterButton(card: $0) }
                        }
                    case let .wide(id, title, _, items):
                        CardRow(title: title, id: id) {
                            ForEach(Array(items.enumerated()), id: \.offset) { _, item in WideButton(item: item) }
                        }
                    }
                }
            }
        }
        .task { await rows.load(model, path) }
        .onChange(of: model.refreshTick) { Task { await rows.load(model, path) } }
    }
}

/// The spotlight's picture: the focused title's backdrop over the whole
/// screen, fading to black at the bottom and the left where the words and
/// rows are.
struct Backdrop: View {
    let spot: Spotlight?

    var body: some View {
        ZStack {
            Color.black
            if let spot, spot.backdrop != nil || spot.url != nil {
                TVImage(path: spot.backdrop, size: "w1280", width: 1920, url: spot.url)
                    .id(spot.backdrop ?? spot.url?.absoluteString)
                    .transition(.opacity)
            }
            LinearGradient(colors: [.black.opacity(0.1), .black.opacity(0.75), .black], startPoint: .top, endPoint: .bottom)
            LinearGradient(colors: [.black.opacity(0.85), .clear], startPoint: .leading, endPoint: .center)
        }
        .ignoresSafeArea()
    }
}

/// The focused title's name, line and plot, above the rows.
struct SpotlightText: View {
    let spot: Spotlight?

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            if let spot {
                Text(spot.title).font(.system(size: 60, weight: .heavy)).lineLimit(2)
                if let line = spot.line, !line.isEmpty {
                    Text(line).font(.headline).foregroundStyle(.secondary)
                }
                if let o = spot.overview, !o.isEmpty {
                    Text(o).font(.callout).lineLimit(3).frame(maxWidth: 1100, alignment: .leading)
                }
            }
        }
        .animation(.easeInOut(duration: 0.3), value: spot)
        .accessibilityIdentifier("spotlight")
    }
}
