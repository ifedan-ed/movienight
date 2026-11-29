import SwiftUI
import MovieNightKit

/// Home: For You, Movies or Shows; the hero; then the rows chosen on the
/// website's Home rows screen (the same settings everywhere).
struct HomeView: View {
    @Environment(AppModel.self) private var model
    @State private var tab = "for_you"
    @State private var spec = Loader<HomeOut>()
    @State private var hero = Loader<CardsOut>()

    var body: some View {
        ScrollView {
            LazyVStack(alignment: .leading, spacing: 4) {
                Picker("Show", selection: $tab) {
                    Text("For You").tag("for_you")
                    Text("Movies").tag("movies")
                    Text("Shows").tag("shows")
                }
                .pickerStyle(.segmented)
                .padding(.horizontal)
                .padding(.bottom, 8)

                HeroCarousel(items: hero.value?.items ?? [])

                if let e = spec.error, spec.value == nil {
                    ErrorBox(message: e) { Task { await load(force: true) } }
                } else if spec.value == nil {
                    ProgressView().frame(maxWidth: .infinity).padding(40)
                }
                ForEach(spec.value?.rows ?? []) { r in
                    HomeRowGroup(tab: tab, spec: r)
                }
            }
            .padding(.bottom, 24)
        }
        .navigationTitle("Movie Night")
        .refreshable { await load(force: true) }
        .task(id: tab) { await load(force: false) }
        .onChange(of: model.refreshTick) { Task { await load(force: true) } }
    }

    private func load(force: Bool) async {
        async let a: () = spec.load(model, "/api/v1/home?tab=\(tab)", force: force)
        async let b: () = hero.load(model, "/api/v1/hero?tab=\(tab)", force: force)
        _ = await (a, b)
    }
}

/// The big slides at the top: a backdrop with the title, its line and Play
/// or the title page.
struct HeroCarousel: View {
    @Environment(AppModel.self) private var model
    let items: [Card]
    @State private var index = 0

    var body: some View {
        if items.isEmpty {
            RoundedRectangle(cornerRadius: 20, style: .continuous).fill(Color(.secondarySystemFill))
                .frame(height: 230).padding(.horizontal)
        } else {
            TabView(selection: $index) {
                ForEach(Array(items.enumerated()), id: \.element.key) { i, c in
                    NavigationLink(value: c.route) { slide(c) }
                        .buttonStyle(.plain)
                        .tag(i)
                        .padding(.horizontal)
                }
            }
            .tabViewStyle(.page(indexDisplayMode: items.count > 1 ? .always : .never))
            .frame(height: 250)
        }
    }

    private func slide(_ c: Card) -> some View {
        ZStack(alignment: .bottomLeading) {
            RemoteImage(path: c.backdrop ?? c.poster, size: "w1280", width: 420)
            LinearGradient(colors: [.clear, .black.opacity(0.8)], startPoint: .center, endPoint: .bottom)
            VStack(alignment: .leading, spacing: 4) {
                Text((c.heroLabel ?? "Featured").uppercased()).font(.caption.weight(.heavy)).foregroundStyle(Color.accentColor)
                Text(c.title).font(.title2.weight(.bold)).lineLimit(2)
                Text([c.year.map(String.init), c.vote.map { "★ \(String(format: "%.1f", $0))" }, (c.genres ?? []).prefix(2).joined(separator: ", ")]
                    .compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " · "))
                    .font(.subheadline).foregroundStyle(.white.opacity(0.85))
            }
            .foregroundStyle(.white)
            .padding(16)
            .padding(.bottom, 18)
        }
        .clipShape(RoundedRectangle(cornerRadius: 20, style: .continuous))
        .accessibilityElement(children: .combine)
    }
}

/// One of Home's row groups: one or more rows of posters or wide cards
/// (Up next, a list, "Because you watched"), or why it is empty.
struct HomeRowGroup: View {
    @Environment(AppModel.self) private var model
    let tab: String
    let spec: HomeRowSpec
    @State private var rows = Loader<RowsOut>()

    var body: some View {
        // A VStack, not a Group: an empty Group is no view at all, so its
        // .task would never start and the row would never load.
        VStack(alignment: .leading, spacing: 4) {
            if rows.value == nil { Color.clear.frame(height: 1) }
            if let out = rows.value {
                let shown = out.rows.filter { !$0.isEmpty }
                if shown.isEmpty, let note = out.note {
                    SectionHeader(title: spec.title)
                    Text(note).font(.subheadline).foregroundStyle(.secondary).padding(.horizontal)
                }
                ForEach(shown) { row in rowView(row) }
            }
        }
        .task(id: tab) { await rows.load(model, "/api/v1/rows/\(API.enc(spec.key))?tab=\(tab)") }
        .onChange(of: model.refreshTick) { Task { await rows.load(model, "/api/v1/rows/\(API.enc(spec.key))?tab=\(tab)", force: true) } }
    }

    @ViewBuilder private func rowView(_ row: HomeRow) -> some View {
        switch row {
        case let .posters(id, title, subtitle, listId, more, items):
            PosterRowView(title: title, subtitle: subtitle, items: items, more: moreAction(id: id, listId: listId, more: more))
        case let .wide(_, title, subtitle, items):
            VStack(alignment: .leading, spacing: 8) {
                SectionHeader(title: title, subtitle: subtitle)
                ScrollView(.horizontal, showsIndicators: false) {
                    LazyHStack(spacing: 12) {
                        ForEach(Array(items.enumerated()), id: \.offset) { _, e in WideCard(item: e) }
                    }
                    .padding(.horizontal)
                }
            }
        }
    }

    /// Where a row's "See all" goes: its list, the person's own
    /// collection, or the row as an endless grid.
    private func moreAction(id: String, listId: Int?, more: RowMore?) -> Route? {
        if let listId { return .list(listId) }
        if ["watchlist", "favorites", "rated"].contains(id) { return .collection(id) }
        if let more { return .browse(key: more.key, tab: tab, title: more.title) }
        return nil
    }
}
