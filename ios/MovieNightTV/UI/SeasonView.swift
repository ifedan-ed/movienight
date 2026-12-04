import SwiftUI
import MovieNightKit

/// A season's page: the episodes one under another, each with its still,
/// name, length and plot, a tick once watched, and its request's state.
/// OK on an episode a library has plays it (from where it stopped); on one
/// nobody has, it asks for that episode. Request Season asks for the rest.
struct SeasonView: View {
    @Environment(TVModel.self) private var model
    let show: Int
    let number: Int
    let showTitle: String
    @State private var season = Loader<SeasonOut>()
    @State private var busy = false

    private var path: String { API.titlePath("tv", show) + "/season/\(number)" }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 30) {
                VStack(alignment: .leading, spacing: 10) {
                    Text(showTitle).font(.headline).foregroundStyle(.secondary)
                    Text(season.value?.name ?? "Season \(number)").font(.system(size: 56, weight: .heavy))
                        .accessibilityIdentifier("season-name")
                    if let o = season.value?.overview, !o.isEmpty {
                        Text(o).font(.callout).lineLimit(3).frame(maxWidth: 1300, alignment: .leading)
                    }
                }
                .padding(.horizontal, 80)
                if let s = season.value, canAsk(s) {
                    Button { Task { await request(whole: true, episodes: []) } } label: {
                        Label("Request Season", systemImage: "arrow.down.circle")
                    }
                    .disabled(busy)
                    .padding(.horizontal, 80)
                    .accessibilityIdentifier("season-request")
                }
                if let s = season.value {
                    LazyVStack(alignment: .leading, spacing: 40) {
                        ForEach(s.episodes) { e in row(e, s) }
                    }
                    .padding(.horizontal, 80)
                    .padding(.bottom, 80)
                } else if let e = season.error {
                    ErrorState(message: e) { Task { await season.load(model, path) } }
                } else {
                    ProgressView().frame(maxWidth: .infinity).padding(60)
                }
            }
            .padding(.top, 40)
        }
        .task { await season.load(model, path) }
        .onChange(of: model.refreshTick) { Task { await season.load(model, path) } }
    }

    /// A season with episodes nobody has (and aired) can be asked for, by
    /// a profile that may ask.
    private func canAsk(_ s: SeasonOut) -> Bool {
        s.canRequest && model.canRequest && s.episodes.contains { $0.requestable && $0.aired }
    }

    private func row(_ e: Episode, _ s: SeasonOut) -> some View {
        Button { press(e, s) } label: {
            HStack(alignment: .top, spacing: 40) {
                TVImage(path: e.still, size: "w300", width: 400)
                    .overlay {
                        // No still from TMDB: the episode's number, not an empty grey box.
                        if e.still == nil { Text("\(e.number)").font(.system(size: 90, weight: .heavy)).foregroundStyle(.white.opacity(0.25)) }
                    }
                    .frame(width: 400, height: 225)
                    .overlay(alignment: .topTrailing) {
                        if e.watched > 0 {
                            Image(systemName: "checkmark").font(.caption.weight(.bold)).foregroundStyle(.white)
                                .frame(width: 44, height: 44).background(.green, in: Circle()).padding(12)
                        }
                    }
                VStack(alignment: .leading, spacing: 10) {
                    Text("\(e.number). \(e.name)").font(.headline).lineLimit(1)
                    Text(meta(e)).font(.caption).foregroundStyle(.secondary)
                    if let o = e.overview, !o.isEmpty { Text(o).font(.caption).lineLimit(3) }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.vertical, 16)
                .padding(.trailing, 30)
            }
        }
        .buttonStyle(.card)
        .disabled(!e.inLibrary && !(e.requestable && e.aired && s.canRequest && model.canRequest))
        .accessibilityLabel("Episode \(e.number), \(e.name)")
        .accessibilityIdentifier("episode-\(e.number)")
    }

    /// The episode's length, when it aired, and how far it is when nobody has it.
    private func meta(_ e: Episode) -> String {
        var parts: [String] = []
        if let r = Words.runtime(e.runtime) { parts.append(r) }
        if let a = e.airDate, let d = Words.parseDate(a) { parts.append(d.formatted(date: .abbreviated, time: .omitted)) }
        if !e.inLibrary {
            switch e.request {
            case "pending", "processing": parts.append("Requested")
            case "approval": parts.append("Asked a grown-up")
            case "available": parts.append("Available soon")
            default: parts.append(e.aired ? (model.canRequest ? "Not in the library · Request" : "Not in the library") : "Not aired yet")
            }
        }
        return parts.joined(separator: " · ")
    }

    private func press(_ e: Episode, _ s: SeasonOut) {
        if e.inLibrary {
            model.play = PlayRequest(media: "tv", tmdbId: show, season: number, episode: e.number)
        } else if e.requestable && e.aired {
            Task { await request(whole: false, episodes: [e.number]) }
        }
    }

    /// A request for the season or one episode; the rows show the answer
    /// at once (a kid's profile: "Asked a grown-up").
    private func request(whole: Bool, episodes: [Int]) async {
        struct Ep: Encodable { var season: Int; var episode: Int }
        struct In: Encodable { var seasons: [Int]?; var episodes: [Ep]? }
        busy = true
        defer { busy = false }
        let body = In(seasons: whole ? [number] : nil, episodes: whole ? nil : episodes.map { Ep(season: number, episode: $0) })
        do {
            let r: RequestOut = try await model.api.post(API.titlePath("tv", show) + "/request", body)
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
