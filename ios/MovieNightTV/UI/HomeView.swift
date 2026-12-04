import SwiftUI
import MovieNightKit

/// Home: the focused title's picture fills the screen behind its name and
/// plot (the spotlight), and the rows sit below it: Continue watching and
/// Up next as wide cards (Play at once), then the rows chosen on the
/// website's Home rows screen, the same everywhere. Featured titles first.
struct HomeView: View {
    @Environment(TVModel.self) private var model
    @State private var spec = Loader<HomeOut>()
    @State private var hero = Loader<CardsOut>()
    @State private var spot: Spotlight?

    private let tab = "for_you"

    var body: some View {
        ZStack(alignment: .topLeading) {
            Backdrop(spot: spot)
            ScrollView(.vertical) {
                LazyVStack(alignment: .leading, spacing: 10) {
                    SpotlightText(spot: spot)
                        .frame(height: 420, alignment: .bottomLeading)
                        .padding(.horizontal, 80)
                    if let items = hero.value?.items, !items.isEmpty {
                        CardRow(title: "Featured", id: "featured") {
                            ForEach(items) { PosterButton(card: $0, caption: $0.heroLabel) }
                        }
                    }
                    if let e = spec.error, spec.value == nil {
                        ErrorState(message: e) { Task { await load() } }
                    } else if spec.value == nil {
                        ProgressView().frame(maxWidth: .infinity).padding(60)
                    }
                    ForEach(spec.value?.rows ?? []) { r in
                        HomeRowGroup(tab: tab, spec: r)
                    }
                }
                .padding(.bottom, 80)
            }
        }
        .environment(\.spotlight, { s in withAnimation(.easeInOut(duration: 0.35)) { spot = s } })
        .task { await load() }
        .onChange(of: model.refreshTick) { Task { await load() } }
    }

    private func load() async {
        async let a: () = spec.load(model, "/api/v1/home?tab=\(tab)")
        async let b: () = hero.load(model, "/api/v1/hero?tab=\(tab)")
        _ = await (a, b)
        // Before anything has the focus, the first featured title is the spotlight.
        if spot == nil, let first = hero.value?.items.first { spot = first.spot }
    }
}

/// One of the website's Home rows: the server answers it as one or more
/// rows (a "Because you watched" group is several).
struct HomeRowGroup: View {
    @Environment(TVModel.self) private var model
    let tab: String
    let spec: HomeRowSpec
    @State private var rows = Loader<RowsOut>()

    var body: some View {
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
        .task { await rows.load(model, "/api/v1/rows/\(API.enc(spec.key))?tab=\(tab)") }
        .onChange(of: model.refreshTick) { Task { await rows.load(model, "/api/v1/rows/\(API.enc(spec.key))?tab=\(tab)") } }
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
