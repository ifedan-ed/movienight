import SwiftUI
import MovieNightKit

/// A title's page: its backdrop over the whole screen, the name, the line
/// (year, length, rating, genres, scores) and the plot, then the buttons:
/// Resume (focused, with what is left) or Play, Start Over, Watchlist,
/// Favorite and Add to List; for a title no library has, Request and then
/// how far the request is, followed live. A show lists its seasons (each
/// opens its episodes); then the cast and More Like This.
struct TitleView: View {
    @Environment(TVModel.self) private var model
    let media: String
    let id: Int
    @State private var detail = Loader<TitleDetail>()
    @State private var next = Loader<NextEpisodeOut>()
    @State private var related = Loader<RelatedOut>()
    /// The title's own state after a press here (watchlist, favorite, a request).
    @State private var state: TitleState?
    @State private var lists = false
    @State private var busy = false
    @State private var availableSince: Date?
    @FocusState private var playFocused: Bool

    private var base: String { API.titlePath(media, id) }

    var body: some View {
        ZStack(alignment: .topLeading) {
            Backdrop(spot: detail.value.map { Spotlight(title: $0.title, backdrop: $0.backdrop ?? $0.poster) })
            if let d = detail.value {
                page(d, state ?? d.state)
            } else if let e = detail.error {
                ErrorState(message: e) { Task { await load() } }
            } else {
                ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
            }
        }
        .task { await load() }
        .onChange(of: model.refreshTick) { Task { await load() } }
        .sheet(isPresented: $lists) {
            if let d = detail.value { ListsSheet(media: d.mediaType, id: d.tmdbId, title: d.title) }
        }
    }

    private func load() async {
        async let a: () = detail.load(model, base)
        async let b: () = loadNext()
        async let c: () = related.load(model, base + "/related")
        _ = await (a, b, c)
        state = nil
    }

    /// A show's next episode to play (Play starts it; Resume is for it).
    private func loadNext() async {
        if media == "tv" { await next.load(model, base + "/next") }
    }

    private func page(_ d: TitleDetail, _ s: TitleState) -> some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 24) {
                header(d)
                    .padding(.horizontal, 80)
                    .padding(.top, 200)
                buttons(d, s)
                    .padding(.horizontal, 80)
                    .focusSection()
                    .task(id: "\(s.request ?? "")|\(s.inLibrary)") { await follow(d) }
                if d.media == .tv && !d.seasons.isEmpty {
                    CardRow(title: "Seasons", id: "seasons") {
                        ForEach(d.seasons) { season in SeasonButton(show: d, season: season) }
                    }
                }
                if !d.cast.isEmpty {
                    CardRow(title: "Cast", id: "cast") {
                        ForEach(Array(d.cast.prefix(20).enumerated()), id: \.offset) { _, c in
                            PersonButton(cast: c)
                        }
                    }
                }
                if let col = related.value?.collection, !col.items.isEmpty {
                    CardRow(title: col.name ?? "Collection", id: "collection") { ForEach(col.items) { PosterButton(card: $0) } }
                }
                if let more = related.value?.recommendations, !more.isEmpty {
                    CardRow(title: "More Like This", id: "related") { ForEach(more) { PosterButton(card: $0) } }
                }
                credits(d).padding(.horizontal, 80).padding(.bottom, 80)
            }
        }
    }

    // ------------------------------------------------------------ words

    private func header(_ d: TitleDetail) -> some View {
        VStack(alignment: .leading, spacing: 18) {
            Text(d.title).font(.system(size: 72, weight: .heavy)).lineLimit(2)
                .accessibilityIdentifier("title-name")
            Text(line(d)).font(.headline).foregroundStyle(.secondary)
            if let scores = scoreLine(d) { Text(scores).font(.callout).foregroundStyle(.secondary) }
            if let o = d.overview, !o.isEmpty {
                Text(o).font(.callout).lineLimit(5).frame(maxWidth: 1200, alignment: .leading)
            }
        }
    }

    private func line(_ d: TitleDetail) -> String {
        var parts: [String] = []
        if let y = d.year { parts.append(String(y)) }
        if d.media == .tv, let n = d.numberOfSeasons { parts.append(n == 1 ? "1 season" : "\(n) seasons") }
        if let r = Words.runtime(d.runtime) { parts.append(r) }
        if let c = d.certification, !c.isEmpty { parts.append(c) }
        if !d.genres.isEmpty { parts.append(d.genres.prefix(3).joined(separator: ", ")) }
        return parts.joined(separator: " · ")
    }

    private func scoreLine(_ d: TitleDetail) -> String? {
        var parts: [String] = []
        if let i = d.scores?.imdbRating { parts.append(String(format: "IMDb %.1f", i)) }
        if let rt = d.scores?.rtCritics { parts.append("Rotten Tomatoes \(rt)%") }
        if let m = d.scores?.metacritic { parts.append("Metacritic \(m)") }
        if parts.isEmpty, let v = d.vote, v > 0 { parts.append(String(format: "TMDB %.1f", v)) }
        return parts.isEmpty ? nil : parts.joined(separator: "   ")
    }

    @ViewBuilder private func credits(_ d: TitleDetail) -> some View {
        let rows: [(String, String)] = [
            (d.directorLabel, d.directors.joined(separator: ", ")),
            ("Writers", d.writers.prefix(4).joined(separator: ", ")),
            (d.media == .tv ? "Networks" : "Studios", (d.media == .tv ? d.networks : d.studios).prefix(3).joined(separator: ", ")),
        ].filter { !$0.1.isEmpty }
        if !rows.isEmpty {
            Grid(alignment: .leading, horizontalSpacing: 30, verticalSpacing: 10) {
                ForEach(rows, id: \.0) { k, v in
                    GridRow {
                        Text(k).foregroundStyle(.secondary)
                        Text(v)
                    }
                }
            }
            .font(.caption)
        }
    }

    // ------------------------------------------------------------ buttons

    @ViewBuilder private func buttons(_ d: TitleDetail, _ s: TitleState) -> some View {
        HStack(spacing: 30) {
            if s.inLibrary {
                playButtons(d)
            } else {
                switch RequestButton.of(s, profile: model.me?.profile) {
                case .play:
                    playButtons(d)
                case .request:
                    Button { Task { await request(d) } } label: {
                        Label(busy ? "Requesting" : "Request", systemImage: "arrow.down.circle.fill")
                    }
                    .disabled(busy)
                    .focused($playFocused)
                    .accessibilityIdentifier("title-request")
                case let .status(symbol, label):
                    Label(label, systemImage: symbol).font(.headline)
                        .padding(.horizontal, 36).padding(.vertical, 22)
                        .background(.ultraThinMaterial, in: Capsule())
                        .accessibilityIdentifier("title-request-status")
                }
            }
            Button { Task { await toggle("watchlist", on: !s.watchlist, d) } } label: {
                Label("Watchlist", systemImage: s.watchlist ? "checkmark" : "plus")
            }
            .accessibilityIdentifier("title-watchlist")
            .accessibilityValue(s.watchlist ? "On" : "Off")
            Button { Task { await toggle("favorite", on: !s.favorite, d) } } label: {
                Label("Favorite", systemImage: s.favorite ? "heart.fill" : "heart")
            }
            .accessibilityIdentifier("title-favorite")
            .accessibilityValue(s.favorite ? "On" : "Off")
            Button { lists = true } label: { Label("Add to List", systemImage: "text.badge.plus") }
                .accessibilityIdentifier("title-lists")
        }
        .labelStyle(.titleAndIcon)
        .onAppear { playFocused = true }
    }

    @ViewBuilder private func playButtons(_ d: TitleDetail) -> some View {
        let n = next.value?.next
        let label = d.media == .tv ? (n.map { "Play S\($0.season) E\($0.episode)" } ?? "Play") : "Play"
        if let r = ResumeRule.of(d, next: n) {
            Button { play(d, n, fromStart: false, at: Double(r.positionS)) } label: {
                Label(resumeLabel(r), systemImage: "play.fill")
            }
            .focused($playFocused)
            .accessibilityIdentifier("title-resume")
            Button { play(d, n, fromStart: true) } label: { Label("Start Over", systemImage: "arrow.counterclockwise") }
                .accessibilityIdentifier("title-start-over")
        } else {
            Button { play(d, n, fromStart: false) } label: { Label(label, systemImage: "play.fill") }
                .focused($playFocused)
                .accessibilityIdentifier("title-play")
        }
    }

    /// "Resume · 1:02:03 left" for a film; an episode's code first.
    private func resumeLabel(_ r: Resume) -> String {
        let code = r.season.flatMap { s in r.episode.map { "S\(s) E\($0) · " } } ?? ""
        if let d = r.durationS, d > r.positionS { return "Resume · \(code)\(Words.clock(Double(d - r.positionS))) left" }
        return "Resume · \(code)\(Words.clock(Double(r.positionS)))"
    }

    private func play(_ d: TitleDetail, _ n: NextEpisode?, fromStart: Bool, at: Double? = nil) {
        model.play = PlayRequest(media: d.mediaType, tmdbId: d.tmdbId, season: n?.season, episode: n?.episode, fromStart: fromStart, startAt: at)
    }

    private func toggle(_ what: String, on: Bool, _ d: TitleDetail) async {
        do {
            if on { let _: Blank = try await model.api.post("\(base)/\(what)") } else { try await model.api.delete("\(base)/\(what)") }
            var s = state ?? d.state
            if what == "watchlist" { s.watchlist = on } else { s.favorite = on }
            state = s
            model.say(what == "watchlist" ? (on ? "Added to your watchlist" : "Removed from your watchlist")
                                          : (on ? "Added to your favorites" : "Removed from your favorites"))
        } catch { model.fail(error) }
    }

    private func request(_ d: TitleDetail) async {
        busy = true
        defer { busy = false }
        do {
            let r: RequestOut = try await model.api.post("\(base)/request")
            var s = state ?? d.state
            s.inLibrary = r.state.inLibrary
            s.request = r.state.request
            s.progress = r.state.progress
            state = s
            model.say(r.already ? "Already requested" : r.state.request == "approval" ? "Asked a grown-up" : "Requested \(d.title)")
        } catch { model.fail(error) }
    }

    /// While requested or downloading, the state is asked for every 8 s;
    /// once Radarr or Sonarr has the files, every 15 s for up to 5 minutes,
    /// until the library has picked it up and Play shows.
    private func follow(_ d: TitleDetail) async {
        while !Task.isCancelled {
            let now = state ?? d.state
            guard RequestButton.isWaiting(now) else { availableSince = nil; return }
            let landing = now.request == "available" && !now.inLibrary
            if landing {
                if availableSince == nil { availableSince = Date() }
                if let since = availableSince, Date().timeIntervalSince(since) > 300 { return }
            }
            try? await Task.sleep(nanoseconds: (landing ? 15 : 8) * 1_000_000_000)
            if Task.isCancelled { return }
            if let fresh: TitleState = try? await model.api.get(base + "/status") {
                var s = state ?? d.state
                s.inLibrary = fresh.inLibrary
                s.request = fresh.request
                s.progress = fresh.progress
                state = s
            }
        }
    }
}

/// A season's poster: its episodes' page.
struct SeasonButton: View {
    let show: TitleDetail
    let season: Season

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            NavigationLink(value: Route.season(show: show.tmdbId, number: season.number, showTitle: show.title)) {
                TVImage(path: season.poster ?? show.poster, width: 200)
                    .frame(width: 200, height: 300)
            }
            .buttonStyle(.card)
            .accessibilityLabel(season.name ?? "Season \(season.number)")
            .accessibilityIdentifier("season-\(season.number)")
            VStack(alignment: .leading, spacing: 2) {
                Text(season.name ?? "Season \(season.number)").font(.caption.weight(.semibold)).lineLimit(1)
                if let n = season.episodes { Text(n == 1 ? "1 episode" : "\(n) episodes").font(.caption2).foregroundStyle(.secondary) }
            }
            .frame(width: 200, alignment: .leading)
        }
    }
}

/// Add to List: the person's own lists, ticked where the title is, and a
/// new list made with the title in it.
struct ListsSheet: View {
    @Environment(TVModel.self) private var model
    @Environment(\.dismiss) private var dismiss
    let media: String
    let id: Int
    let title: String
    @State private var lists: [ListMembership]?
    @State private var newName = ""

    var body: some View {
        NavigationStack {
            List {
                Section {
                    ForEach(lists ?? []) { l in
                        Button { Task { await set(l, !l.inList) } } label: {
                            HStack {
                                Text(l.name)
                                Spacer()
                                if l.inList { Image(systemName: "checkmark").foregroundStyle(Color.accentColor) }
                            }
                        }
                    }
                    if lists == nil { ProgressView() }
                }
                Section {
                    TextField("New List", text: $newName).onSubmit { Task { await make() } }
                        .accessibilityIdentifier("new-list")
                }
            }
            .navigationTitle(title)
        }
        .task { await load() }
    }

    private func load() async {
        let out: ListsForTitleOut? = try? await model.api.get(API.titlePath(media, id) + "/lists")
        lists = out?.lists ?? []
    }

    private struct ItemIn: Encodable { var mediaType: String; var tmdbId: Int }

    private func set(_ l: ListMembership, _ on: Bool) async {
        do {
            if on {
                let _: Blank = try await model.api.post("/api/v1/lists/\(l.id)/items", ItemIn(mediaType: media, tmdbId: id))
            } else {
                try await model.api.delete("/api/v1/lists/\(l.id)/items/\(media)/\(id)")
            }
            lists = lists?.map { var m = $0; if m.id == l.id { m.inList = on }; return m }
            model.say(on ? "Added to \(l.name)" : "Removed from \(l.name)")
        } catch { model.fail(error) }
    }

    private func make() async {
        let name = newName.trimmingCharacters(in: .whitespaces)
        guard !name.isEmpty else { return }
        struct ListIn: Encodable { var name: String }
        do {
            let made: NewID = try await model.api.post("/api/v1/lists", ListIn(name: name))
            let _: Blank = try await model.api.post("/api/v1/lists/\(made.id)/items", ItemIn(mediaType: media, tmdbId: id))
            newName = ""
            model.say("Added to \(name)")
            dismiss()
        } catch { model.fail(error) }
    }
}
