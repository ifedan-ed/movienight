import SwiftUI
import MovieNightKit

/// One season: every episode with a tick (watched; marks Jellyfin played
/// too), a heart and stars (that episode only, not the show), Play for
/// episodes in the library, and Request for a season nobody has. Opened on
/// an episode (from Up next, Continue watching, Recently watched) it
/// scrolls to that episode and shows its summary.
struct SeasonView: View {
    @Environment(AppModel.self) private var model
    let show: Int
    @State var number: Int
    let focus: Int?
    @State private var detail = Loader<TitleDetail>()
    @State private var season = Loader<SeasonOut>()
    @State private var open: Int?

    init(show: Int, number: Int, focus: Int?) {
        self.show = show
        _number = State(initialValue: number)
        self.focus = focus
        _open = State(initialValue: focus)
    }

    private var path: String { API.titlePath("tv", show) }

    var body: some View {
        ScrollViewReader { proxy in
            List {
                if let seasons = detail.value?.seasons, seasons.count > 1 {
                    ScrollView(.horizontal, showsIndicators: false) {
                        HStack(spacing: 8) {
                            ForEach(seasons) { s in
                                Chip(label: s.number == 0 ? "Specials" : "Season \(s.number)", on: s.number == number) { number = s.number }
                            }
                        }
                        .padding(.horizontal)
                    }
                    .listRowInsets(EdgeInsets())
                    .listRowBackground(Color.clear)
                }
                if let s = season.value {
                    tools(s)
                    ForEach(s.episodes) { e in
                        row(e).id(e.number)
                    }
                } else if let e = season.error {
                    ErrorBox(message: e) { Task { await load(force: true) } }
                } else {
                    ProgressView().frame(maxWidth: .infinity)
                }
            }
            .listStyle(.plain)
            .navigationTitle(season.value?.name ?? "Season \(number)")
            .toolbar {
                ToolbarItem(placement: .principal) {
                    NavigationLink(value: Route.title(media: "tv", id: show)) {
                        VStack(spacing: 0) {
                            Text(season.value?.name ?? "Season \(number)").font(.headline)
                            if let t = detail.value?.title { Text(t).font(.caption).foregroundStyle(.secondary) }
                        }
                    }
                    .buttonStyle(.plain)
                    .accessibilityIdentifier("season-show-link")
                }
            }
            .refreshable { await load(force: true) }
            .task(id: number) {
                await load(force: false)
                if let focus, season.value?.episodes.contains(where: { $0.number == focus }) == true {
                    try? await Task.sleep(nanoseconds: 150_000_000)
                    withAnimation { proxy.scrollTo(focus, anchor: .center) }
                }
            }
            .onChange(of: model.refreshTick) { Task { await load(force: true) } }
        }
    }

    private func load(force: Bool) async {
        async let d: () = detail.load(model, path, force: force)
        await season.load(model, "\(path)/season/\(number)", force: force)
        await d
    }

    @ViewBuilder private func tools(_ s: SeasonOut) -> some View {
        let aired = s.episodes.filter(\.aired)
        let allSeen = !aired.isEmpty && aired.allSatisfy { $0.watched > 0 }
        VStack(alignment: .leading, spacing: 8) {
        Text("\(s.episodes.filter { $0.watched > 0 }.count) of \(s.episodes.count) watched")
            .font(.subheadline).foregroundStyle(.secondary)
        HStack(spacing: 8) {
            if !aired.isEmpty {
                Chip(label: allSeen ? "Season watched" : "Mark season watched", symbol: allSeen ? "checkmark.circle.fill" : "checkmark.circle", on: allSeen) {
                    mark(allSeen ? aired : aired.filter { $0.watched == 0 }, watched: !allSeen)
                }
            }
            // Request season while any of its aired episodes is left to ask for.
            if s.canRequest && aired.contains(where: \.requestable) {
                Chip(label: "Request season", symbol: "arrow.down.circle") { Task { await request(season: true, episodes: []) } }
                    .accessibilityIdentifier("season-request")
            }
        }
        }
        .listRowSeparator(.hidden)
    }

    /// One episode: the still (with Play when the library has it), its
    /// number, name and line, the summary when opened, and below them the
    /// episode's own heart and stars; the tick on the right. The text gets
    /// the row's whole width beside the still.
    private func row(_ e: Episode) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(alignment: .top, spacing: 12) {
                ZStack(alignment: .bottomTrailing) {
                    RemoteImage(path: e.still, size: "w300", width: 124).frame(width: 124, height: 70)
                        .clipShape(RoundedRectangle(cornerRadius: 8, style: .continuous))
                    if e.inLibrary {
                        Button {
                            model.play = PlayRequest(media: "tv", tmdbId: show, season: number, episode: e.number)
                        } label: {
                            Image(systemName: "play.fill").font(.footnote.weight(.bold)).foregroundStyle(.black)
                                .frame(width: 32, height: 32).background(.white, in: Circle())
                        }
                        .buttonStyle(.plain)
                        .padding(5)
                        .accessibilityLabel("Play episode \(e.number)")
                        .accessibilityIdentifier("episode-play-\(e.number)")
                    }
                }
                VStack(alignment: .leading, spacing: 3) {
                    Text("\(e.number). \(e.name)").font(.subheadline.weight(.semibold)).lineLimit(2)
                        .foregroundStyle(e.watched > 0 ? .secondary : .primary)
                    Text([e.airDate.map { e.aired ? $0 : "Airs \($0)" } ?? "Date to come", e.runtime.map { "\($0) min" }, e.vote.map { "★ \(String(format: "%.1f", $0))" }]
                        .compactMap { $0 }.joined(separator: " · "))
                        .font(.caption).foregroundStyle(.secondary)
                    episodeRequest(e)
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .contentShape(Rectangle())
                .onTapGesture { withAnimation { open = open == e.number ? nil : e.number } }
                .accessibilityAddTraits(.isButton)
                .accessibilityHint(e.overview == nil ? "" : (open == e.number ? "Hides the summary" : "Shows the summary"))
                Button { mark([e], watched: e.watched == 0) } label: {
                    Image(systemName: e.watched > 0 ? "checkmark.circle.fill" : "circle").font(.title2)
                        .foregroundStyle(e.watched > 0 ? .green : .secondary).frame(width: 44, height: 44)
                }
                .buttonStyle(.plain)
                .disabled(!e.aired && e.watched == 0)
                .accessibilityLabel(e.watched > 0 ? "Mark episode \(e.number) unwatched" : "Mark episode \(e.number) watched")
                .accessibilityIdentifier("episode-tick-\(e.number)")
            }
            if open == e.number, let o = e.overview, !o.isEmpty {
                Text(o).font(.footnote).foregroundStyle(.secondary)
            }
            HStack(spacing: 0) {
                Spacer()
                EpisodeMarks(show: show, showTitle: detail.value?.title, season: number, number: e.number, name: e.name,
                             favorite: e.favorite, rating: e.rating) { fav, rating in
                    season.update { s in
                        if let i = s.episodes.firstIndex(where: { $0.number == e.number }) {
                            s.episodes[i].favorite = fav
                            s.episodes[i].rating = rating
                        }
                    }
                }
            }
            .padding(.top, -8)
        }
        .opacity(e.aired ? 1 : 0.6)
        .padding(.vertical, 4)
    }

    /// An episode nobody has: Request (that episode only), or how far its
    /// request is.
    @ViewBuilder private func episodeRequest(_ e: Episode) -> some View {
        if !e.inLibrary && e.aired {
            if let r = e.request {
                let (symbol, label): (String, String) = {
                    switch r {
                    case "processing": return ("arrow.down.circle", "Downloading")
                    case "available": return ("checkmark", "Available")
                    case "approval": return ("clock", "Asked a grown-up")
                    default: return ("clock", "Requested")
                    }
                }()
                Label(label, systemImage: symbol).font(.caption.weight(.semibold)).foregroundStyle(.secondary)
                    .padding(.top, 2)
                    .accessibilityIdentifier("episode-request-status-\(e.number)")
            } else if season.value?.canRequest == true {
                Button { Task { await request(season: false, episodes: [e.number]) } } label: {
                    Label("Request", systemImage: "arrow.down.circle").font(.caption.weight(.semibold))
                }
                .buttonStyle(.bordered).controlSize(.small)
                .padding(.top, 2)
                .accessibilityIdentifier("episode-request-\(e.number)")
            }
        }
    }

    /// Ticks, shown at once and sent through the outbox, as many episodes a
    /// call as the server takes (BATCH_MAX_ITEMS, from /me).
    private func mark(_ eps: [Episode], watched: Bool) {
        let numbers = Set(eps.map(\.number))
        season.update { s in
            for i in s.episodes.indices where numbers.contains(s.episodes[i].number) {
                s.episodes[i].watched = watched ? max(1, s.episodes[i].watched) : 0
            }
        }
        struct Mark: Encodable, Sendable { var season: Int; var episode: Int }
        struct In: Encodable, Sendable { var episodes: [Mark]; var watched: Bool }
        let per = max(1, model.me?.limits?.batchMaxItems ?? 500)
        let all = eps.map { Mark(season: number, episode: $0.number) }
        for start in stride(from: 0, to: all.count, by: per) {
            model.send("POST", "\(path)/episodes", In(episodes: Array(all[start..<min(all.count, start + per)]), watched: watched))
        }
        UIImpactFeedbackGenerator(style: .light).impactOccurred()
        if eps.count > 1 { model.say(watched ? "Marked \(eps.count) episodes as watched" : "Unmarked \(eps.count) episodes") }
    }

    /// A request for the season or some of its episodes; the rows show the
    /// answer at once (a kid's profile: "Asked a grown-up").
    private func request(season whole: Bool, episodes: [Int]) async {
        struct Ep: Encodable { var season: Int; var episode: Int }
        struct In: Encodable { var seasons: [Int]?; var episodes: [Ep]? }
        let body = In(seasons: whole ? [number] : nil, episodes: whole ? nil : episodes.map { Ep(season: number, episode: $0) })
        do {
            let r: RequestOut = try await model.api.post("\(path)/request", body)
            season.update { s in
                for i in s.episodes.indices {
                    if let got = r.episodes.first(where: { $0.season == number && $0.episode == s.episodes[i].number }) {
                        s.episodes[i].request = got.request
                    } else if whole, s.episodes[i].requestable, s.episodes[i].aired {
                        s.episodes[i].request = r.state.request == "approval" ? "approval" : "pending"
                    }
                }
            }
            let asked = r.state.request == "approval" || r.episodes.contains { $0.request == "approval" }
            model.say(r.already ? "Already requested" : asked ? "Asked a grown-up"
                      : whole ? "Requested season \(number)" : "Requested episode \(episodes.first ?? 0)")
        } catch { model.fail(error) }
    }
}
