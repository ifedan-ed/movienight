import SwiftUI
import UIKit
import MovieNightKit

// The pieces every page is made of: pictures, posters, wide cards, rows,
// grids, the error and empty states. Posters use tvOS's own card button
// style (the lift, the light and the tilt under the remote's touch), so the
// focus looks and moves as in the TV's own apps.

/// A picture from the server's picture store (/img/...), filling its frame;
/// a quiet placeholder until it comes. Decoded at the size drawn and kept
/// in memory and on disk (ImageStore), so rows don't load again on Back.
struct TVImage: View {
    @Environment(TVModel.self) private var model
    let path: String?
    var size = "w342"
    /// The width it is drawn at, for decoding (not layout).
    var width: CGFloat = 240
    /// A full address that needs the token (Jellyfin's pictures through the server).
    var url: URL? = nil

    @State private var image: UIImage?

    private var resolved: URL? { url ?? model.api.image(path, size: size) }

    var body: some View {
        Rectangle().fill(Color.white.opacity(0.08))
            .overlay {
                if let image {
                    Image(uiImage: image).resizable().scaledToFill().transition(.opacity)
                }
            }
            .clipped()
            .task(id: resolved) {
                guard let u = resolved else { image = nil; return }
                if let hit = model.images.cached(u, width: width) { image = hit; return }
                let got = await model.images.load(u, width: width, headers: url != nil ? model.api.authHeaders : [:])
                withAnimation(.easeOut(duration: 0.2)) { image = got }
            }
            .accessibilityHidden(true)
    }
}

/// What the focused card shows in a page's spotlight (Home's backdrop and
/// words above the rows), passed up by the card that has the focus.
struct Spotlight: Equatable {
    var title: String
    var line: String?
    var overview: String?
    var backdrop: String?
    /// A Jellyfin picture through the server, when the card has no TMDB one.
    var url: URL?
}

private struct SpotlightKey: EnvironmentKey {
    static let defaultValue: ((Spotlight) -> Void)? = nil
}

extension EnvironmentValues {
    /// Set by a page with a spotlight; each card calls it when it takes the focus.
    var spotlight: ((Spotlight) -> Void)? {
        get { self[SpotlightKey.self] }
        set { self[SpotlightKey.self] = newValue }
    }
}

extension Card {
    var spot: Spotlight {
        Spotlight(title: title, line: [year.map(String.init), genres?.prefix(2).joined(separator: ", ")].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " · "),
                  overview: overview, backdrop: backdrop ?? poster)
    }
}

/// A poster that opens its title. Under it, its name; on it, a tick when a
/// library has it, or the request's state.
struct PosterButton: View {
    @Environment(\.spotlight) private var spotlight
    let card: Card
    var width: CGFloat = 220
    var caption: String? = nil
    /// Where OK goes, when not the title's page (a watched episode: its season).
    var route: Route? = nil
    @FocusState private var focused: Bool

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            NavigationLink(value: route ?? card.route) {
                TVImage(path: card.poster, width: width)
                    .overlay {
                        if card.poster == nil {
                            Text(card.title).font(.callout.weight(.semibold)).multilineTextAlignment(.center).padding(12)
                        }
                    }
                    .frame(width: width, height: width * 1.5)
                    .overlay(alignment: .topTrailing) { CardBadge(card: card).padding(10) }
            }
            .buttonStyle(.card)
            .focused($focused)
            .accessibilityLabel(card.title)
            .accessibilityIdentifier("poster-\(card.key)")
            VStack(alignment: .leading, spacing: 2) {
                Text(card.title).font(.caption.weight(.semibold)).lineLimit(1)
                if let caption { Text(caption).font(.caption2).foregroundStyle(.secondary).lineLimit(1) }
            }
            .frame(width: width, alignment: .leading)
            // The focused card's name lifts with it; the others stay quiet.
            .opacity(focused ? 1 : 0.7)
        }
        .onChange(of: focused) { _, on in if on { spotlight?(card.spot) } }
    }
}

/// The corner badge of a poster: in a library, downloading, requested.
struct CardBadge: View {
    let card: Card

    var body: some View {
        if card.inLibrary {
            badge("checkmark", .green)
        } else if card.request == "processing" || card.request == "partial" {
            badge("arrow.down", .accentColor)
        } else if card.request == "pending" || card.request == "approval" {
            badge("clock", .blue)
        }
    }

    private func badge(_ symbol: String, _ bg: Color) -> some View {
        Image(systemName: symbol).font(.caption2.weight(.bold)).foregroundStyle(.white)
            .frame(width: 40, height: 40).background(bg, in: Circle())
    }
}

/// A Continue watching or Up next card (wide, a still or backdrop): Play
/// at once, or the season's page for an episode nobody has yet.
struct WideButton: View {
    @Environment(TVModel.self) private var model
    @Environment(\.spotlight) private var spotlight
    let item: UpNextItem
    var width: CGFloat = 420
    @FocusState private var focused: Bool

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            Group {
                if let route = waitingRoute {
                    NavigationLink(value: route) { picture }
                } else {
                    Button { open() } label: { picture }
                }
            }
            .buttonStyle(.card)
            .focused($focused)
            .accessibilityLabel(item.subtitle.map { "\(item.title), \($0)" } ?? item.title)
            .accessibilityIdentifier("wide-\(item.key ?? item.title)")
            VStack(alignment: .leading, spacing: 2) {
                Text(item.title).font(.caption.weight(.semibold)).lineLimit(1)
                if let sub = statusLine ?? item.subtitle {
                    Text(sub).font(.caption2).foregroundStyle(.secondary).lineLimit(1)
                }
            }
            .frame(width: width, alignment: .leading)
            .opacity(focused ? 1 : 0.7)
        }
        .onChange(of: focused) { _, on in
            if on { spotlight?(Spotlight(title: item.title, line: item.subtitle, overview: nil, backdrop: item.backdrop ?? item.still, url: jellyfinImage)) }
        }
    }

    private var picture: some View {
        TVImage(path: item.backdrop ?? (item.imageItem == nil ? item.still : nil), size: "w780", width: width, url: jellyfinImage)
            .frame(width: width, height: width * 9 / 16)
            .overlay(alignment: .bottomLeading) {
                if item.progress > 0 {
                    GeometryReader { g in
                        Capsule().fill(Color.white.opacity(0.3)).frame(height: 8)
                            .overlay(alignment: .leading) {
                                Capsule().fill(Color.accentColor).frame(width: g.size.width * CGFloat(max(3, item.progress)) / 100)
                            }
                            .frame(maxHeight: .infinity, alignment: .bottom)
                    }
                    .padding(16)
                }
            }
            .overlay(alignment: .topLeading) {
                if item.isNew {
                    Text("New").font(.caption2.weight(.heavy)).foregroundStyle(.black)
                        .padding(.horizontal, 12).padding(.vertical, 4).background(Color.accentColor, in: Capsule()).padding(14)
                }
            }
    }

    /// An episode nobody has yet: its season's page (Request is there).
    private var waitingRoute: Route? {
        guard UpNextAction.isWaiting(item), let id = item.tmdbId, let s = item.season else { return nil }
        return .season(show: id, number: s, showTitle: item.title)
    }

    private var statusLine: String? {
        if case let .status(_, label, _, _) = UpNextAction.of(item, profile: model.me?.profile) { return label }
        return nil
    }

    /// Jellyfin's own picture, through the server, when the card has no TMDB one.
    private var jellyfinImage: URL? {
        guard item.backdrop == nil, let id = item.seriesItem ?? item.imageItem else { return nil }
        return model.api.absolute("/api/v1/img/jf/\(id)?kind=Backdrop&w=780")
    }

    private func open() {
        guard let id = item.tmdbId else { return }
        if item.mediaType == "tv", let s = item.season, let e = item.episode {
            model.play = PlayRequest(media: "tv", tmdbId: id, season: s, episode: e)
        } else if let m = item.mediaType {
            model.play = PlayRequest(media: m, tmdbId: id)
        }
    }
}

/// A row of cards under its name. The row is a focus section, so moving
/// up or down from anywhere in it lands on the nearest card of the next
/// row, and it scrolls under the overscan margins to the screen's edge.
struct CardRow<Content: View>: View {
    let title: String
    var more: Route? = nil
    var id: String? = nil
    @ViewBuilder let content: () -> Content

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Text(title).font(.title3.weight(.semibold)).padding(.horizontal, 80)
                .accessibilityAddTraits(.isHeader)
            ScrollView(.horizontal, showsIndicators: false) {
                LazyHStack(alignment: .top, spacing: 48) {
                    content()
                    if let more {
                        NavigationLink(value: more) {
                            Label("See all", systemImage: "chevron.right").font(.headline)
                                .frame(width: 200, height: 300)
                        }
                        .buttonStyle(.card)
                        .accessibilityIdentifier("see-all-\(id ?? title)")
                    }
                }
                .padding(.horizontal, 80)
                .padding(.vertical, 36)
            }
            .scrollClipDisabled()
        }
        .focusSection()
        .accessibilityIdentifier(id.map { "row-\($0)" } ?? "row")
    }
}

/// A grid of posters that loads more as the focus nears its end.
struct PosterGrid: View {
    @Environment(TVModel.self) private var model
    let pager: Pager
    var empty = "Nothing here yet."
    /// A line under each poster (the requests: what was asked for, by whom).
    var caption: ((Card) -> String?)? = nil

    private let columns = Array(repeating: GridItem(.fixed(220), spacing: 48, alignment: .top), count: 6)

    var body: some View {
        LazyVGrid(columns: columns, alignment: .leading, spacing: 60) {
            ForEach(pager.items) { c in
                PosterButton(card: c, caption: caption?(c))
                    .onAppear { pager.appeared(c, model) }
            }
        }
        .padding(.horizontal, 80)
        .padding(.vertical, 30)
        if pager.items.isEmpty {
            if let e = pager.error {
                ErrorState(message: e) { Task { await pager.next(model) } }
            } else if pager.loading {
                ProgressView().frame(maxWidth: .infinity).padding(60)
            } else {
                Text(empty).foregroundStyle(.secondary).frame(maxWidth: .infinity).padding(60)
            }
        }
    }
}

/// A failure with nothing to show instead: the server's words and Try again.
struct ErrorState: View {
    let message: String
    let retry: () -> Void

    var body: some View {
        VStack(spacing: 30) {
            Image(systemName: "wifi.exclamationmark").font(.system(size: 60)).foregroundStyle(.secondary)
            Text(message).font(.headline).multilineTextAlignment(.center)
            Button("Try Again", action: retry)
        }
        .frame(maxWidth: .infinity)
        .padding(80)
    }
}

/// A grid page: a row's See all, a collection, a list, the requests.
struct GridPage: View {
    @Environment(TVModel.self) private var model
    let source: GridSource
    let title: String
    @State private var pager = Pager()

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 0) {
                Text(title).font(.title2.weight(.bold)).padding(.horizontal, 80).padding(.top, 20)
                if source == .requests {
                    PosterGrid(pager: pager, empty: "No requests yet.", caption: RequestWords.caption)
                } else {
                    PosterGrid(pager: pager)
                }
            }
        }
        .task { await pager.reset(model, source.path) }
    }
}

/// The words under a request's poster: what of a show was asked for, who
/// asked, and how far it is.
enum RequestWords {
    static func caption(_ c: Card) -> String? {
        [Words.askedFor(seasons: c.requestSeasons, episodes: c.requestEpisodes), c.requestedBy, Words.requestStatus(c)]
            .compactMap { $0 }.joined(separator: " · ")
    }
}

/// What was watched, newest first, as a grid that loads as the focus nears
/// its end (Profile → Recently Watched → See all). An episode opens its
/// season, with its number under the show's poster.
struct WatchedPage: View {
    @Environment(TVModel.self) private var model
    @State private var items: [HistoryItem] = []
    @State private var page = 0
    @State private var more = true
    @State private var loading = false
    @State private var error: String?

    private let columns = Array(repeating: GridItem(.fixed(220), spacing: 48, alignment: .top), count: 6)

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 0) {
                Text("Watched").font(.title2.weight(.bold)).padding(.horizontal, 80).padding(.top, 20)
                LazyVGrid(columns: columns, alignment: .leading, spacing: 60) {
                    ForEach(Array(items.enumerated()), id: \.offset) { i, h in
                        if let c = h.card {
                            PosterButton(card: c, caption: WatchedPage.caption(h), route: WatchedPage.route(h, c))
                                .onAppear { if i >= items.count - 12 { Task { await next() } } }
                        }
                    }
                }
                .padding(.horizontal, 80)
                .padding(.vertical, 30)
                if items.isEmpty {
                    if let error {
                        ErrorState(message: error) { Task { await next() } }
                    } else if loading {
                        ProgressView().frame(maxWidth: .infinity).padding(60)
                    } else {
                        Text("Nothing here yet.").foregroundStyle(.secondary).frame(maxWidth: .infinity).padding(60)
                    }
                }
            }
        }
        .task { if items.isEmpty { await next() } }
    }

    private func next() async {
        guard more, !loading else { return }
        loading = true
        defer { loading = false }
        do {
            let out: HistoryOut = try await model.api.get("/api/v1/history?page=\(page + 1)")
            items += out.items
            page += 1
            more = out.more && !out.items.isEmpty
            error = nil
        } catch {
            self.error = (error as? APIError)?.message ?? "Movie Night's answer couldn't be read"
            more = false
        }
    }

    /// "S2 E5" under an episode's poster.
    static func caption(_ h: HistoryItem) -> String? {
        guard let s = h.season, let e = h.episode else { return nil }
        return "S\(s) E\(e)"
    }

    /// An episode opens its season's page; a film its title's.
    static func route(_ h: HistoryItem, _ c: Card) -> Route? {
        guard let s = h.season else { return nil }
        return .season(show: c.tmdbId, number: s, showTitle: c.title)
    }
}
