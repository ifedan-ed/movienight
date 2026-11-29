import SwiftUI
import MovieNightKit

/// The title page's big button: Play (with Resume and Start over when the
/// last play stopped part way), or for a title no library has, Request and
/// then how far the request is, followed live (Requested, Downloading with
/// the percentage, Available until the library picks it up). A kid's
/// request whose profile waits for a grown-up says "Asked a grown-up"; one
/// whose requests are off says it isn't in the library.
struct PlayArea: View {
    @Environment(AppModel.self) private var model
    let detail: TitleDetail
    let state: TitleState
    let next: NextEpisode?
    @State private var busy = false
    @State private var availableSince: Date?

    var body: some View {
        Group {
            if state.inLibrary {
                playButtons
            } else {
                switch RequestButton.of(state, profile: model.me?.profile) {
                case .play:
                    playButtons
                case .request:
                    Button { Task { await request() } } label: {
                        Label(busy ? "Requesting" : "Request", systemImage: "arrow.down.circle.fill").frame(maxWidth: .infinity, minHeight: 36)
                    }
                    .buttonStyle(.borderedProminent)
                    .disabled(busy)
                    .accessibilityIdentifier("title-request")
                case let .status(symbol, label):
                    Label(label, systemImage: symbol).font(.headline)
                        .frame(maxWidth: .infinity, minHeight: 50)
                        .background(Color(.secondarySystemGroupedBackground), in: RoundedRectangle(cornerRadius: 12, style: .continuous))
                        .accessibilityIdentifier("title-request-status")
                }
            }
        }
        .font(.headline)
        .task(id: "\(state.request ?? "")|\(state.inLibrary)") { await follow() }
    }

    /// The resume point applies to the episode Play starts (a show) or the film.
    private var resume: Resume? {
        guard let r = detail.resume, r.positionS >= 30 else { return nil }
        if let d = r.durationS, d > 0, Double(r.positionS) >= Double(d) * 0.95 { return nil }
        if detail.media == .tv { return r.season == next?.season && r.episode == next?.episode ? r : nil }
        return r
    }

    @ViewBuilder private var playButtons: some View {
        let label = detail.media == .tv ? (next.map { "Play S\($0.season) · E\($0.episode)" } ?? "Play") : "Play"
        if let r = resume {
            HStack(spacing: 10) {
                Button { play(fromStart: false, at: Double(r.positionS)) } label: {
                    Label("Resume \(Words.clock(Double(r.positionS)))", systemImage: "play.fill").frame(maxWidth: .infinity, minHeight: 36)
                }
                .buttonStyle(.borderedProminent)
                .accessibilityIdentifier("title-resume")
                Button { play(fromStart: true) } label: {
                    Label("Start over", systemImage: "arrow.counterclockwise").frame(minHeight: 36)
                }
                .buttonStyle(.bordered)
                .accessibilityIdentifier("title-start-over")
            }
        } else {
            Button { play(fromStart: false) } label: {
                Label(label, systemImage: "play.fill").frame(maxWidth: .infinity, minHeight: 36)
            }
            .buttonStyle(.borderedProminent)
            .accessibilityIdentifier("title-play")
        }
    }

    private func play(fromStart: Bool, at: Double? = nil) {
        model.play = PlayRequest(media: detail.mediaType, tmdbId: detail.tmdbId, season: next?.season, episode: next?.episode,
                                 fromStart: fromStart, startAt: at)
    }

    private func request() async {
        busy = true
        defer { busy = false }
        do {
            let r: RequestOut = try await model.api.post(API.titlePath(detail.mediaType, detail.tmdbId) + "/request")
            model.titles.setRequest(detail.key, r.state, base: detail.state)
            model.say(r.already ? "Already requested" : r.state.request == "approval" ? "Asked a grown-up" : "Requested \(detail.title)")
        } catch { model.fail(error) }
    }

    /// While requested or downloading, the state is asked for every 8 s;
    /// once Radarr or Sonarr has the files, every 15 s for up to 5 minutes,
    /// until the library has picked it up and Play shows.
    private func follow() async {
        while !Task.isCancelled {
            let now = model.titles.state(detail.key, fallback: detail.state)
            guard RequestButton.isWaiting(now) else { availableSince = nil; return }
            let landing = now.request == "available" && !now.inLibrary
            if landing {
                if availableSince == nil { availableSince = Date() }
                if let since = availableSince, Date().timeIntervalSince(since) > 300 { return }
            }
            try? await Task.sleep(nanoseconds: (landing ? 15 : 8) * 1_000_000_000)
            if Task.isCancelled { return }
            if let s: TitleState = try? await model.api.get(API.titlePath(detail.mediaType, detail.tmdbId) + "/status") {
                model.titles.setRequest(detail.key, s, base: detail.state)
            }
        }
    }
}

/// One episode's own heart and stars (that episode, never the show), sent
/// through the outbox, in the order tapped.
struct EpisodeMarks: View {
    @Environment(AppModel.self) private var model
    let show: Int
    let showTitle: String?
    let season: Int
    let number: Int
    let name: String?
    let favorite: Bool
    let rating: Int?
    var idPrefix = "episode"
    let changed: (Bool, Int?) -> Void
    @State private var rating_ = false

    var body: some View {
        HStack(spacing: 0) {
            Button {
                let on = !favorite
                changed(on, rating)
                model.send(on ? "POST" : "DELETE", "/api/v1/title/tv/\(show)/episode/\(season)/\(number)/favorite")
                UIImpactFeedbackGenerator(style: .light).impactOccurred()
            } label: {
                Image(systemName: favorite ? "heart.fill" : "heart").font(.title3)
                    .foregroundStyle(favorite ? .pink : .secondary).frame(width: 44, height: 44)
            }
            .accessibilityLabel(favorite ? "Unlike episode \(number)" : "Like episode \(number)")
            .accessibilityIdentifier("\(idPrefix)-like-\(number)")
            Button { rating_ = true } label: {
                ZStack {
                    Image(systemName: rating != nil ? "star.fill" : "star").font(rating != nil ? .body : .title3)
                        .foregroundStyle(rating != nil ? Color.accentColor : .secondary)
                    if let rating { Text("\(rating)").font(.caption2.weight(.heavy)).foregroundStyle(Color.accentColor).offset(y: 14) }
                }
                .frame(width: 44, height: 44)
            }
            .accessibilityLabel(rating.map { "Episode \(number) rated \($0) out of 10" } ?? "Rate episode \(number)")
            .accessibilityIdentifier("\(idPrefix)-rate-\(number)")
        }
        .buttonStyle(.plain)
        .sheet(isPresented: $rating_) {
            StarsSheet(title: "Rate episode \(number)",
                       subtitle: [showTitle, "S\(season) · E\(number)", name].compactMap { $0 }.joined(separator: " · "),
                       current: rating, comment: nil, maxComment: nil) { value, _ in
                let url = "/api/v1/title/tv/\(show)/episode/\(season)/\(number)/rating"
                if let value {
                    struct In: Encodable, Sendable { var rating: Int }
                    model.send("PUT", url, In(rating: value))
                    model.say("Rated episode \(number): \(value)/10")
                } else {
                    model.send("DELETE", url)
                    model.say("Rating removed")
                }
                changed(favorite, value)
            }
        }
    }
}

/// The title's rating: 1 to 10 with an optional comment.
struct RateSheet: View {
    @Environment(AppModel.self) private var model
    let detail: TitleDetail
    let saved: () -> Void

    var body: some View {
        let s = model.titles.state(detail.key, fallback: detail.state)
        StarsSheet(title: "Rate \(detail.title)", subtitle: detail.media == .tv ? "The whole show" : nil,
                   current: s.rating, comment: detail.community?.mine?.review ?? "", maxComment: model.me?.limits?.textMaxChars ?? 5000) { value, review in
            let path = API.titlePath(detail.mediaType, detail.tmdbId) + "/rating"
            if let value {
                struct In: Encodable, Sendable { var rating: Int; var review: String }
                model.send("POST", path, In(rating: value, review: review ?? ""))
                model.titles.set(detail.key, { $0.rating = value }, base: detail.state)
                model.say("Rated \(detail.title): \(value)/10")
            } else {
                model.send("DELETE", path)
                model.titles.set(detail.key, { $0.rating = nil }, base: detail.state)
                model.say("Rating removed")
            }
            saved()
        }
    }
}

/// Ten stars, a comment box when asked for, Save and Remove.
struct StarsSheet: View {
    @Environment(\.dismiss) private var dismiss
    let title: String
    let subtitle: String?
    let current: Int?
    /// nil: no comment box (an episode).
    let comment: String?
    let maxComment: Int?
    let save: (Int?, String?) -> Void
    @State private var value = 0
    @State private var text = ""

    static let words = ["", "Awful", "Very bad", "Bad", "Poor", "Average", "Fair", "Good", "Very good", "Great", "Masterpiece"]

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    VStack(spacing: 10) {
                        HStack(spacing: 2) {
                            ForEach(1...10, id: \.self) { i in
                                Button { value = i } label: {
                                    Image(systemName: i <= value ? "star.fill" : "star").font(.title2)
                                        .foregroundStyle(i <= value ? Color.accentColor : .secondary)
                                        .frame(maxWidth: .infinity, minHeight: 44)
                                }
                                .buttonStyle(.plain)
                                .accessibilityLabel("\(i) out of 10")
                                .accessibilityIdentifier("star-\(i)")
                            }
                        }
                        Text(value > 0 ? "\(value)/10 · \(Self.words[value])" : " ").font(.headline)
                    }
                    .sensoryFeedback(.selection, trigger: value)
                } footer: {
                    if let subtitle { Text(subtitle) }
                }
                if comment != nil {
                    Section {
                        TextField("What did you think?", text: $text, axis: .vertical).lineLimit(3...8)
                        if let maxComment, text.count > maxComment {
                            Text("\(text.count - maxComment) characters too long").font(.footnote).foregroundStyle(.red)
                        }
                    }
                }
                if current != nil {
                    Section {
                        Button("Remove rating", role: .destructive) { save(nil, nil); dismiss() }
                            .accessibilityIdentifier("rate-remove")
                    }
                }
            }
            .navigationTitle(title)
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() } }
                ToolbarItem(placement: .confirmationAction) {
                    Button("Save") { save(value, comment == nil ? nil : text.trimmingCharacters(in: .whitespacesAndNewlines)); dismiss() }
                        .disabled(value == 0 || (maxComment.map { text.count > $0 } ?? false))
                        .accessibilityIdentifier("rate-save")
                }
            }
            .onAppear { value = current ?? 0; text = comment ?? "" }
        }
        .presentationDetents([.medium, .large])
    }
}

/// Watched (a film): just now, yesterday or a day picked, as the website
/// asks; with the watches already recorded, each one removable.
struct WatchedSheet: View {
    @Environment(AppModel.self) private var model
    @Environment(\.dismiss) private var dismiss
    let detail: TitleDetail
    let changed: () -> Void
    @State private var day = Date()

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    Button { mark(nil) } label: { Label("Just now", systemImage: "checkmark") }
                    Button { mark(Self.evening(Date().addingTimeInterval(-86400))) } label: { Label("Yesterday", systemImage: "calendar") }
                }
                Section("Another day") {
                    DatePicker("Day", selection: $day, in: ...Date(), displayedComponents: .date)
                        .datePickerStyle(.graphical)
                    Button("Save \(day.formatted(date: .abbreviated, time: .omitted))") { mark(Self.evening(day)) }
                }
                if !detail.watches.isEmpty {
                    Section("Your watches") {
                        ForEach(detail.watches, id: \.self) { w in
                            HStack {
                                VStack(alignment: .leading) {
                                    Text(TitleView.day(w.watchedAt) ?? w.watchedAt)
                                    Text(w.sources.map(Self.source).joined(separator: " + ")).font(.caption).foregroundStyle(.secondary)
                                }
                                Spacer()
                                Button(role: .destructive) { remove(w) } label: { Image(systemName: "trash") }
                                    .accessibilityLabel("Remove this watch")
                            }
                        }
                    }
                }
            }
            .navigationTitle(detail.watches.isEmpty ? "Mark as watched" : "Watched again?")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar { ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() } } }
        }
    }

    static func source(_ s: String) -> String {
        ["manual": "Marked here", "jellyfin": "Jellyfin", "api": "Other app", "player": "Played here", "kodi": "Kodi"][s] ?? s
    }

    /// That day at 20:00 with this phone's offset: a bare date would be read
    /// as the evening in the server's own time zone.
    static func evening(_ d: Date) -> String {
        var c = Calendar.current.dateComponents([.year, .month, .day], from: d)
        c.hour = 20
        let date = Calendar.current.date(from: c) ?? d
        let f = ISO8601DateFormatter()
        f.timeZone = .current
        f.formatOptions = [.withInternetDateTime]
        return f.string(from: date)
    }

    private func mark(_ when: String?) {
        struct In: Encodable, Sendable { var watchedAt: String? }
        model.titles.set(detail.key, { $0.watched += 1; $0.watchlist = false }, base: detail.state)
        model.send("POST", API.titlePath(detail.mediaType, detail.tmdbId) + "/watched", In(watchedAt: when))
        model.say("Marked \(detail.title) as watched")
        changed()
        dismiss()
    }

    private func remove(_ w: Watch) {
        struct In: Encodable, Sendable { var ids: [Int] }
        model.titles.set(detail.key, { $0.watched = max(0, $0.watched - 1) }, base: detail.state)
        model.send("POST", API.titlePath(detail.mediaType, detail.tmdbId) + "/unwatch", In(ids: w.ids))
        model.say("Removed from history")
        changed()
        dismiss()
    }
}

/// Add to a list: the person's lists with a tick each, and a new list.
struct ListsSheet: View {
    @Environment(AppModel.self) private var model
    @Environment(\.dismiss) private var dismiss
    let media: String
    let id: Int
    let title: String
    @State private var lists: [ListMembership]?
    @State private var name = ""
    @State private var error: String?

    var body: some View {
        NavigationStack {
            Form {
                if let lists {
                    Section {
                        ForEach(lists) { l in
                            Button { flip(l) } label: {
                                HStack {
                                    Text(l.name).foregroundStyle(.primary)
                                    Spacer()
                                    if l.inList { Image(systemName: "checkmark").foregroundStyle(Color.accentColor).fontWeight(.semibold) }
                                }
                            }
                            .accessibilityAddTraits(l.inList ? .isSelected : [])
                        }
                    }
                } else if let error {
                    Text(error).foregroundStyle(.red)
                } else {
                    ProgressView()
                }
                Section("New list") {
                    HStack {
                        TextField("Name", text: $name).submitLabel(.done).onSubmit { Task { await create() } }
                        Button("Create") { Task { await create() } }.disabled(name.trimmingCharacters(in: .whitespaces).isEmpty)
                    }
                }
            }
            .navigationTitle("Add to a list")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar { ToolbarItem(placement: .confirmationAction) { Button("Done") { dismiss() } } }
            .task {
                do {
                    let r: ListsForTitleOut = try await model.api.get(API.titlePath(media, id) + "/lists")
                    lists = r.lists
                } catch { self.error = (error as? APIError)?.message ?? "Something went wrong" }
            }
        }
        .presentationDetents([.medium, .large])
    }

    private struct ItemIn: Encodable, Sendable { var mediaType: String; var tmdbId: Int }

    private func flip(_ l: ListMembership) {
        lists = lists?.map { x in var y = x; if y.id == l.id { y.inList.toggle() }; return y }
        if l.inList {
            model.send("DELETE", "/api/v1/lists/\(l.id)/items/\(media)/\(id)")
            model.say("Removed from \(l.name)")
        } else {
            model.send("POST", "/api/v1/lists/\(l.id)/items", ItemIn(mediaType: media, tmdbId: id))
            model.say("Added to \(l.name)")
        }
        UIImpactFeedbackGenerator(style: .light).impactOccurred()
    }

    private func create() async {
        let n = name.trimmingCharacters(in: .whitespaces)
        guard !n.isEmpty else { return }
        struct In: Encodable { var name: String }
        do {
            let made: NewID = try await model.api.post("/api/v1/lists", In(name: n))
            let _: Blank = try await model.api.post("/api/v1/lists/\(made.id)/items", ItemIn(mediaType: media, tmdbId: id))
            model.say("Added to \(n)")
            dismiss()
        } catch { model.fail(error) }
    }
}
