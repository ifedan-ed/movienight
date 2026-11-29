import SwiftUI
import MovieNightKit

/// Profile: who, the numbers, recently watched, switching profile, the
/// requests (and a grown-up's answers to a kid's), the settings, and
/// signing this phone out. A kid's profile has no settings (the server
/// refuses them), so it sees its numbers, Switch profile and Sign out.
struct ProfileView: View {
    @Environment(AppModel.self) private var model
    @State private var history = Loader<HistoryOut>()
    @State private var approvals = Loader<ApprovalsOut>()
    @State private var askSignOut = false
    @State private var zoneOpen = false

    var body: some View {
        List {
            if let m = model.me {
                let many = m.profileCount > 1
                Section {
                    HStack(spacing: 14) {
                        AvatarView(name: many ? m.profile.name : (m.displayName ?? m.user), avatar: many ? m.profile.avatar : "", colour: m.profile.colour, size: 60)
                        VStack(alignment: .leading, spacing: 2) {
                            Text(many ? m.profile.name : (m.displayName ?? m.user)).font(.title2.weight(.bold))
                            Text(many ? (m.displayName ?? m.user) : model.server.replacingOccurrences(of: #"^https?://"#, with: "", options: .regularExpression))
                                .font(.subheadline).foregroundStyle(.secondary)
                        }
                    }
                    .padding(.vertical, 4)
                    stats(m.stats)
                }
                ForEach(m.adminNotices, id: \.self) { n in
                    Label(n, systemImage: "exclamationmark.triangle").font(.callout).foregroundStyle(.orange)
                }
                if let items = history.value?.items.filter({ $0.card != nil }), !items.isEmpty {
                    Section("Recently watched") {
                        ScrollView(.horizontal, showsIndicators: false) {
                            LazyHStack(alignment: .top, spacing: 12) {
                                ForEach(Array(items.prefix(20).enumerated()), id: \.offset) { _, x in recent(x) }
                            }
                            .padding(.horizontal)
                        }
                        .listRowInsets(EdgeInsets(top: 8, leading: 0, bottom: 8, trailing: 0))
                    }
                }
                Section {
                    if many {
                        Button { model.openPicker() } label: { Label("Switch profile", systemImage: "person.2") }
                            .accessibilityIdentifier("profile-switch")
                    }
                    NavigationLink(value: Route.requests) { Label("Requests", systemImage: "arrow.down.circle") }
                    if !m.profile.kid, let n = approvals.value?.items.count, n > 0 {
                        NavigationLink(value: Route.approvals) {
                            Label("Asked by a kid", systemImage: "hand.raised").badge(n)
                        }
                    }
                }
                if m.profile.kid {
                    // A kid's profile has no settings of its own but its
                    // notifications (requests ready, new episodes).
                    Section("Settings") {
                        NavigationLink(value: Route.notifications) { Label("Notifications", systemImage: "bell.badge") }
                    }
                } else {
                    Section("Settings") {
                        NavigationLink(value: Route.notifications) { Label("Notifications", systemImage: "bell.badge") }
                        NavigationLink(value: Route.subtitles) { Label("Subtitles", systemImage: "captions.bubble") }
                        if m.features.email { NavigationLink(value: Route.emails) { Label("Emails", systemImage: "envelope") } }
                        Button { zoneOpen = true } label: {
                            LabeledContent { Text(zoneSummary(m)).foregroundStyle(.secondary) } label: { Label("Time zone", systemImage: "globe") }
                        }
                        .foregroundStyle(.primary)
                        if m.features.jellyfin { NavigationLink(value: Route.jellyfin) { Label("Jellyfin", systemImage: "server.rack") } }
                        NavigationLink(value: Route.devices) { Label("Signed-in devices", systemImage: "iphone") }
                        NavigationLink(value: Route.link(code: nil)) { Label("Sign in a TV", systemImage: "tv") }
                    }
                }
                Section {
                    Button(role: .destructive) { Task { await signOut() } } label: { Text("Sign out of this phone") }
                        .accessibilityIdentifier("profile-signout")
                }
            } else {
                ProgressView().frame(maxWidth: .infinity)
            }
        }
        .navigationTitle("Profile")
        .refreshable { await reload(force: true) }
        .task { await reload(force: false) }
        .onChange(of: model.refreshTick) { Task { await reload(force: true) } }
        .sheet(isPresented: $zoneOpen) { TimeZoneSheet() }
        .confirmationDialog("Sign out of this phone?", isPresented: $askSignOut, titleVisibility: .visible) {
            Button("Sign out anyway", role: .destructive) { Task { await model.signOut() } }
            Button("Stay signed in", role: .cancel) {}
        } message: {
            Text(model.waiting == 1 ? "1 change hasn't reached Movie Night yet and would be lost."
                 : "\(model.waiting) changes haven't reached Movie Night yet and would be lost.")
        }
    }

    private func reload(force: Bool) async {
        await model.loadMe()
        await history.load(model, "/api/v1/history?page=1", force: force)
        if model.me?.profile.kid == false { await approvals.load(model, "/api/v1/approvals", force: force) }
    }

    /// Changes waiting on this phone go first; any that can't (offline)
    /// would be lost with the sign-out, so it asks before.
    private func signOut() async {
        await model.outbox.flush()
        if await model.outbox.waiting > 0 { askSignOut = true } else { await model.signOut() }
    }

    private func stats(_ s: Stats) -> some View {
        Grid(horizontalSpacing: 10, verticalSpacing: 10) {
            GridRow { stat(s.movies, "Movies"); stat(s.hours, "Hours"); stat(s.episodes, "Episodes") }
            GridRow { stat(s.thisYear, "This year"); stat(s.ratings, "Ratings"); stat(s.watchlist, "Watchlist") }
        }
        .padding(.vertical, 4)
    }

    private func stat(_ n: Int, _ label: String) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(n.formatted()).font(.title2.weight(.bold)).monospacedDigit()
            Text(label).font(.caption).foregroundStyle(.secondary)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    /// An episode opens that episode (its season page), with its own
    /// rating and heart in the corner; a film opens its page.
    @ViewBuilder private func recent(_ x: HistoryItem) -> some View {
        if let c = x.card {
            let ep = x.mediaType == "episode" && x.season != nil && x.episode != nil
            NavigationLink(value: ep ? Route.season(show: c.tmdbId, number: x.season!, episode: x.episode) : c.route) {
                PosterCard(card: c, width: 104,
                           episode: ep ? (x.season!, x.episode!, x.episodeFavorite, x.episodeRating) : nil,
                           caption: ep ? "S\(x.season!) · E\(x.episode!)" : Words.parseDate(x.watchedAt)?.formatted(.dateTime.month(.abbreviated).day()))
            }
            .buttonStyle(.plain)
            .accessibilityIdentifier(ep ? "recent-episode-\(c.tmdbId)-\(x.season!)-\(x.episode!)" : "recent-\(c.key)")
        }
    }

    private func zoneSummary(_ m: MeOut) -> String {
        guard let z = m.timeZone else { return "This phone's" }
        return m.timeZoneMode == "manual" ? z : "\(z) (this phone's)"
    }
}
