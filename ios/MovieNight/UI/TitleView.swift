import SwiftUI
import MovieNightKit

/// A title: the backdrop and poster, scores, Play (or Resume and Start
/// over) or the request's state, Up next for a show, the five actions
/// (Watchlist, Watched, Rate, Favorite, Add to list), ratings and comments,
/// details, seasons, cast, the collection and More like this.
struct TitleView: View {
    @Environment(AppModel.self) private var model
    let media: String
    let id: Int
    @State private var detail = Loader<TitleDetail>()
    @State private var related = Loader<RelatedOut>()
    @State private var next = Loader<NextEpisodeOut>()
    @State private var fetchedScores: ScoresOut?
    @State private var sheet: Sheet?

    enum Sheet: String, Identifiable { case rate, watched, lists; var id: String { rawValue } }

    private var path: String { API.titlePath(media, id) }

    var body: some View {
        ScrollView {
            if let d = detail.value {
                content(d)
            } else if let e = detail.error {
                ErrorBox(message: e) { Task { await load(force: true) } }.padding(.top, 80)
            } else {
                ProgressView().padding(.top, 120)
            }
        }
        .ignoresSafeArea(edges: .top)
        // The bar is see-through over the backdrop and turns to the system's
        // material once the page scrolls under it.
        .navigationBarTitleDisplayMode(.inline)
        .refreshable { await load(force: true) }
        .task { await load(force: false) }
        .onChange(of: model.refreshTick) { Task { await load(force: true) } }
        .sheet(item: $sheet) { s in
            if let d = detail.value {
                switch s {
                case .rate: RateSheet(detail: d) { Task { await load(force: true) } }
                case .watched: WatchedSheet(detail: d) { Task { await load(force: true) } }
                case .lists: ListsSheet(media: d.mediaType, id: d.tmdbId, title: d.title)
                }
            }
        }
    }

    private func load(force: Bool) async {
        await detail.load(model, path, force: force)
        guard let d = detail.value else { return }
        model.titles.remember(d.key, d.state)
        async let r: () = related.load(model, path + "/related", force: force)
        if media == "tv" { await next.load(model, "/api/v1/title/tv/\(id)/next", force: force) }
        // Outside scores are filled in ahead of time; a title without them
        // asks once (MDBList may be refusing, which the note says).
        if d.scores?.rtCritics == nil, fetchedScores == nil {
            fetchedScores = try? await model.api.get(path + "/scores")
        }
        await r
    }

    @ViewBuilder private func content(_ d: TitleDetail) -> some View {
        let state = model.titles.state(d.key, fallback: d.state)
        VStack(alignment: .leading, spacing: 0) {
            ZStack(alignment: .bottomLeading) {
                RemoteImage(path: d.backdrop ?? d.poster, size: d.backdrop != nil ? "w1280" : "w780", width: 430)
                    .frame(height: 300).frame(maxWidth: .infinity)
                LinearGradient(colors: [.clear, Color(.systemBackground)], startPoint: .center, endPoint: .bottom)
                    .frame(height: 300)
            }
            // A veil of the page's own colour at the top, so the clock (dark
            // text in light appearance, light in dark) and the back button
            // read on any backdrop: a bright sky, desert sand.
            .overlay(alignment: .top) {
                LinearGradient(colors: [Color(.systemBackground).opacity(0.75), .clear], startPoint: .top, endPoint: .bottom)
                    .frame(height: 130).allowsHitTesting(false)
            }
            HStack(alignment: .bottom, spacing: 14) {
                RemoteImage(path: d.poster, width: 110).frame(width: 110, height: 165)
                    .clipShape(RoundedRectangle(cornerRadius: 12, style: .continuous))
                    .shadow(radius: 8, y: 4)
                VStack(alignment: .leading, spacing: 6) {
                    Text(d.title).font(.title.weight(.bold)).lineLimit(3).minimumScaleFactor(0.8)
                        .accessibilityAddTraits(.isHeader)
                    Text(meta(d)).font(.subheadline.weight(.medium)).foregroundStyle(.secondary)
                }
            }
            .padding(.horizontal)
            .padding(.top, -90)

            VStack(alignment: .leading, spacing: 14) {
                if !d.genres.isEmpty {
                    Text(d.genres.joined(separator: " · ")).font(.subheadline).foregroundStyle(.secondary)
                }
                ScoreChips(detail: d, scores: fetchedScores?.scores ?? d.scores)
                if let note = fetchedScores?.note { Text(note).font(.footnote).foregroundStyle(.secondary) }

                PlayArea(detail: d, state: state, next: next.value?.next)

                if media == "tv", let n = next.value?.next { upNext(d, n) }
                if let r = d.resume, r.positionS > 0 { resumeLine(r) }

                actions(d, state)

                if let t = d.tagline, !t.isEmpty { Text(t).italic().foregroundStyle(.secondary) }
                if let o = d.overview, !o.isEmpty { Text(o).font(.body) }

                ratings(d)
                facts(d)
                links(d)
            }
            .padding(.horizontal)
            .padding(.top, 16)

            if !d.seasons.isEmpty { seasons(d) }
            if !d.cast.isEmpty { cast(d) }
            if let c = related.value?.collection, c.items.count > 1 {
                PosterRowView(title: c.name ?? "Collection", items: c.items)
            }
            if let recs = related.value?.recommendations, !recs.isEmpty {
                PosterRowView(title: "More like this", items: recs, more: .browse(key: "recs:\(media):\(id)", tab: "for_you", title: "More like \(d.title)"))
            }
        }
        .padding(.bottom, 30)
    }

    private func meta(_ d: TitleDetail) -> String {
        var parts: [String] = []
        if let y = d.year { parts.append(String(y)) }
        if media == "tv" {
            if let n = d.numberOfSeasons { parts.append(n == 1 ? "1 season" : "\(n) seasons") }
        } else if let r = Words.runtime(d.runtime) { parts.append(r) }
        if let c = d.certification, !c.isEmpty { parts.append(c) }
        if d.ongoing { parts.append("Ongoing") }
        return parts.joined(separator: " · ")
    }

    // ------------------------------------------------------------ up next and resume

    private func upNext(_ d: TitleDetail, _ n: NextEpisode) -> some View {
        HStack(spacing: 4) {
            NavigationLink(value: Route.season(show: d.tmdbId, number: n.season, episode: n.episode)) {
                HStack {
                    Text("UP NEXT").font(.caption.weight(.heavy)).foregroundStyle(.secondary)
                    Text("S\(n.season) · E\(n.episode)").font(.headline)
                    Image(systemName: "chevron.right").font(.caption.weight(.bold)).foregroundStyle(.tertiary)
                    Spacer()
                }
                .frame(minHeight: 44)
            }
            .buttonStyle(.plain)
            .accessibilityIdentifier("upnext-open")
            EpisodeMarks(show: d.tmdbId, showTitle: d.title, season: n.season, number: n.episode, name: nil,
                         favorite: n.favorite, rating: n.rating, idPrefix: "upnext") { fav, rating in
                next.update { o in
                    o.next?.favorite = fav
                    o.next?.rating = rating
                }
            }
        }
        .padding(.leading, 14).padding(.trailing, 4)
        .background(Color(.secondarySystemGroupedBackground), in: RoundedRectangle(cornerRadius: 14, style: .continuous))
    }

    private func resumeLine(_ r: Resume) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            ProgressView(value: Double(max(3, r.percent ?? 0)), total: 100).tint(.accentColor)
            let ep = r.episode.map { "S\(r.season ?? 0) · E\($0) · " } ?? ""
            let left = r.durationS.map { " · \(max(0, ($0 - r.positionS) / 60)) min left" } ?? ""
            let where_ = r.state == "stopped" ? "Stopped at \(Words.clock(Double(r.positionS)))" : "Watching now · \(Words.clock(Double(r.positionS)))"
            Text(ep + where_ + left + (r.client.map { " · \($0)" } ?? "")).font(.footnote).foregroundStyle(.secondary)
        }
    }

    // ------------------------------------------------------------ actions

    private func actions(_ d: TitleDetail, _ s: TitleState) -> some View {
        let tv = media == "tv"
        return HStack(spacing: 8) {
            ActionTile(symbol: s.watchlist ? "bookmark.fill" : "bookmark", label: s.watchlist ? "In watchlist" : "Watchlist", on: s.watchlist) {
                toggle(d, "watchlist", !s.watchlist)
            }
            ActionTile(symbol: s.watched > 0 ? "checkmark.circle.fill" : "eye", label: tv ? (s.watched > 0 ? "\(s.watched) eps" : "Episodes") : (s.watched > 1 ? "Watched ×\(s.watched)" : "Watched"),
                       on: s.watched > 0, tint: .green) {
                if tv {
                    let n = next.value?.next
                    let first = d.seasons.first { $0.number > 0 }?.number ?? d.seasons.first?.number ?? 1
                    model.pendingLink = .season(show: d.tmdbId, number: n?.season ?? first, episode: n?.episode)
                } else {
                    sheet = .watched
                }
            }
            .accessibilityIdentifier("title-watched")
            ActionTile(symbol: s.rating != nil ? "star.fill" : "star", label: s.rating.map { tv ? "Show \($0)/10" : "\($0)/10" } ?? (tv ? "Rate show" : "Rate"), on: s.rating != nil) {
                sheet = .rate
            }
            .accessibilityIdentifier("title-rate")
            ActionTile(symbol: s.favorite ? "heart.fill" : "heart", label: s.favorite ? "Favorite" : "Favorite", on: s.favorite, tint: .pink) {
                toggle(d, "favorite", !s.favorite)
            }
            .accessibilityIdentifier("title-favorite")
            ActionTile(symbol: "text.badge.plus", label: "List", on: false) { sheet = .lists }
                .accessibilityIdentifier("title-lists")
        }
    }

    /// Watchlist and favourite: shown at once, kept in the outbox until the
    /// server has them (offline included).
    private func toggle(_ d: TitleDetail, _ field: String, _ on: Bool) {
        model.titles.set(d.key, { s in
            if field == "watchlist" { s.watchlist = on } else { s.favorite = on }
        }, base: d.state)
        model.send(on ? "POST" : "DELETE", path + "/" + field)
        UIImpactFeedbackGenerator(style: .light).impactOccurred()
        model.say(on ? (field == "watchlist" ? "Added to your watchlist" : "Added to your favorites")
                     : (field == "watchlist" ? "Removed from your watchlist" : "Removed from your favorites"))
    }

    // ------------------------------------------------------------ the rest

    @ViewBuilder private func ratings(_ d: TitleDetail) -> some View {
        let c = d.community
        VStack(alignment: .leading, spacing: 10) {
            HStack(alignment: .firstTextBaseline) {
                Text("Ratings").font(.title3.weight(.bold))
                if let c, c.count > 0, let avg = c.average {
                    Text("\(String(format: "%.1f", avg))/10 from \(c.count)").font(.subheadline).foregroundStyle(.secondary)
                }
            }
            if let mine = c?.mine {
                ratingCard(mine, mine: true)
            } else {
                Button { sheet = .rate } label: { Label("Rate it", systemImage: "star") }
                    .buttonStyle(.bordered)
            }
            ForEach(c?.others ?? [], id: \.self) { ratingCard($0, mine: false) }
        }
        .padding(.top, 8)
    }

    private func ratingCard(_ r: RatingEntry, mine: Bool) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack {
                Text(mine ? "You" : r.name).font(.headline)
                Text(String(repeating: "★", count: max(0, r.rating / 2))).foregroundStyle(Color.accentColor)
                Text("\(r.rating)/10").foregroundStyle(.secondary)
                Spacer()
                if mine { Button("Edit") { sheet = .rate }.font(.subheadline.weight(.semibold)) }
            }
            if let review = r.review, !review.isEmpty { Text(review).font(.callout) }
        }
        .padding(12)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Color(.secondarySystemGroupedBackground), in: RoundedRectangle(cornerRadius: 14, style: .continuous))
    }

    private func facts(_ d: TitleDetail) -> some View {
        let tv = media == "tv"
        let rows: [(String, String)] = [
            (d.directorLabel, d.directors.joined(separator: ", ")),
            ("Written by", d.writers.joined(separator: ", ")),
            (tv ? "Network" : "Studio", (tv ? d.networks : d.studios).joined(separator: ", ")),
            (tv ? "First aired" : "Released", d.releaseDate.flatMap(Self.day) ?? ""),
            ("Next episode", d.nextEpisode.flatMap { n in n.airDate.flatMap(Self.day).map { "S\(n.season ?? 0) · E\(n.episode ?? 0) on \($0)" } } ?? ""),
            ("Language", d.languages.joined(separator: ", ")),
        ].filter { !$0.1.isEmpty }
        return VStack(alignment: .leading, spacing: 8) {
            ForEach(rows, id: \.0) { k, v in
                HStack(alignment: .firstTextBaseline, spacing: 12) {
                    Text(k).foregroundStyle(.secondary).frame(width: 110, alignment: .leading)
                    Text(v).frame(maxWidth: .infinity, alignment: .leading)
                }
                .font(.subheadline)
            }
        }
        .padding(.top, 8)
    }

    private func links(_ d: TitleDetail) -> some View {
        HStack(spacing: 10) {
            if let t = d.trailer, let u = URL(string: t) { Link(destination: u) { Label("Trailer", systemImage: "play.rectangle") } }
            if let i = d.imdbUrl, let u = URL(string: i) { Link("IMDb", destination: u) }
            if let u = URL(string: d.tmdbUrl) { Link("TMDB", destination: u) }
        }
        .buttonStyle(.bordered)
        .font(.subheadline.weight(.semibold))
    }

    private func seasons(_ d: TitleDetail) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            SectionHeader(title: "Seasons")
            ScrollView(.horizontal, showsIndicators: false) {
                LazyHStack(alignment: .top, spacing: 12) {
                    ForEach(d.seasons) { s in
                        NavigationLink(value: Route.season(show: d.tmdbId, number: s.number, episode: nil)) {
                            VStack(alignment: .leading, spacing: 4) {
                                RemoteImage(path: s.poster, width: 110).frame(width: 110, height: 165)
                                    .clipShape(RoundedRectangle(cornerRadius: 10, style: .continuous))
                                    .overlay(alignment: .topLeading) {
                                        if s.watched > 0 {
                                            Text(s.episodes.map { s.watched >= $0 ? "Seen" : "\(s.watched)/\($0)" } ?? "\(s.watched)")
                                                .font(.caption2.weight(.bold)).foregroundStyle(.white)
                                                .padding(.horizontal, 7).frame(height: 22).background(.black.opacity(0.65), in: Capsule()).padding(6)
                                        }
                                    }
                                Text(s.name ?? "Season \(s.number)").font(.subheadline.weight(.semibold)).lineLimit(1)
                                Text("\(s.episodes ?? 0) episodes").font(.caption).foregroundStyle(.secondary)
                            }
                            .frame(width: 110)
                        }
                        .buttonStyle(.plain)
                    }
                }
                .padding(.horizontal)
            }
        }
    }

    private func cast(_ d: TitleDetail) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            SectionHeader(title: "Cast")
            ScrollView(.horizontal, showsIndicators: false) {
                LazyHStack(alignment: .top, spacing: 14) {
                    ForEach(Array(d.cast.enumerated()), id: \.offset) { _, p in
                        let card = VStack(spacing: 4) {
                            RemoteImage(path: p.photo, size: "w185", width: 72).frame(width: 72, height: 72).clipShape(Circle())
                            Text(p.name ?? "").font(.caption.weight(.semibold)).lineLimit(2).multilineTextAlignment(.center)
                            if let ch = p.character { Text(ch).font(.caption2).foregroundStyle(.secondary).lineLimit(2).multilineTextAlignment(.center) }
                        }
                        .frame(width: 84)
                        if let pid = p.id {
                            NavigationLink(value: Route.person(pid)) { card }.buttonStyle(.plain)
                        } else {
                            card
                        }
                    }
                }
                .padding(.horizontal)
            }
        }
    }

    static func day(_ iso: String) -> String? {
        Words.parseDate(iso).map { $0.formatted(date: .abbreviated, time: .omitted) }
    }
}

/// One of the five tiles under the big button.
struct ActionTile: View {
    let symbol: String
    let label: String
    let on: Bool
    var tint: Color = .accentColor
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            VStack(spacing: 6) {
                Image(systemName: symbol).font(.title3)
                Text(label).font(.caption2.weight(.semibold)).lineLimit(2).multilineTextAlignment(.center).minimumScaleFactor(0.8)
            }
            .foregroundStyle(on ? tint : .primary)
            .frame(maxWidth: .infinity, minHeight: 66)
            .background(on ? tint.opacity(0.14) : Color(.secondarySystemGroupedBackground), in: RoundedRectangle(cornerRadius: 14, style: .continuous))
        }
        .buttonStyle(.plain)
        .accessibilityLabel(label)
        .accessibilityAddTraits(on ? .isSelected : [])
    }
}

/// The scores: Movie Night's own, TMDB, IMDb, Rotten Tomatoes, Metacritic,
/// Letterboxd and Trakt, each a chip (a tap opens the source where it has one).
struct ScoreChips: View {
    let detail: TitleDetail
    let scores: Scores?

    var body: some View {
        let chips = items
        if !chips.isEmpty {
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 8) {
                    ForEach(chips, id: \.0) { name, value, url in
                        let chip = HStack(spacing: 5) {
                            Text(name).font(.caption.weight(.heavy)).foregroundStyle(.secondary)
                            Text(value).font(.subheadline.weight(.bold))
                        }
                        .padding(.horizontal, 10).frame(height: 32)
                        .background(Color(.secondarySystemGroupedBackground), in: RoundedRectangle(cornerRadius: 9, style: .continuous))
                        if let url, let u = URL(string: url) { Link(destination: u) { chip }.buttonStyle(.plain) } else { chip }
                    }
                }
            }
        }
    }

    private var items: [(String, String, String?)] {
        var out: [(String, String, String?)] = []
        if let c = detail.community, c.count > 0, let a = c.average { out.append(("Movie Night", String(format: "%.1f", a), nil)) }
        if let v = detail.vote, v > 0 { out.append(("TMDB", String(format: "%.1f", v), nil)) }
        if let s = scores {
            if let i = s.imdbRating { out.append(("IMDb", String(format: "%.1f", i), detail.imdbUrl)) }
            if let r = s.rtCritics { out.append(("Critics", "\(r)%", s.rtUrl)) }
            if let r = s.rtAudience { out.append(("Audience", "\(r)%", s.rtUrl)) }
            if let m = s.metacritic { out.append(("Metacritic", "\(m)", nil)) }
            if let l = s.letterboxd { out.append(("Letterboxd", String(format: "%.1f", l), nil)) }
            if let t = s.traktRating { out.append(("Trakt", String(format: "%.0f%%", t > 10 ? t : t * 10), nil)) }
        }
        return out
    }
}
