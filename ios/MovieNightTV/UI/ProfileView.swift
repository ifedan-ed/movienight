import SwiftUI
import MovieNightKit

/// Profile: who is watching (Switch Profile with more than one), what was
/// watched lately (See all: everything watched), the profile's requests,
/// and Sign Out of this TV. Settings stay on the phone and
/// the website.
struct ProfileView: View {
    @Environment(TVModel.self) private var model
    @State private var history = Loader<HistoryOut>()
    @State private var requests = Loader<PageOut>()
    @State private var confirming = false

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 40) {
                if let me = model.me {
                    HStack(spacing: 50) {
                        AvatarView(name: me.profile.name, avatar: me.profile.avatar, colour: me.profile.colour, size: 180)
                        VStack(alignment: .leading, spacing: 12) {
                            Text(me.profile.name).font(.system(size: 56, weight: .heavy)).accessibilityIdentifier("profile-name")
                            Text(stats(me.stats)).font(.headline).foregroundStyle(.secondary)
                            Text(ServerAddress.display(model.server)).font(.caption).foregroundStyle(.tertiary)
                        }
                    }
                    .padding(.horizontal, 80)
                }
                HStack(spacing: 30) {
                    if (model.me?.profileCount ?? 0) > 1 {
                        Button { model.openPicker() } label: { Label("Switch Profile", systemImage: "person.2") }
                            .accessibilityIdentifier("switch-profile")
                    }
                    // Not a red button: tvOS draws a destructive bordered
                    // button's words red on red. The dialog asks first.
                    Button { confirming = true } label: { Label("Sign Out", systemImage: "rectangle.portrait.and.arrow.right") }
                        .accessibilityIdentifier("sign-out")
                }
                .padding(.horizontal, 80)
                .focusSection()
                let watched = (history.value?.items ?? []).compactMap { h -> (HistoryItem, Card)? in h.card.map { (h, $0) } }
                if !watched.isEmpty {
                    CardRow(title: "Recently Watched", more: .watched, id: "history") {
                        ForEach(Array(watched.prefix(20).enumerated()), id: \.offset) { _, pair in
                            PosterButton(card: pair.1, caption: WatchedPage.caption(pair.0), route: WatchedPage.route(pair.0, pair.1))
                        }
                    }
                }
                if let asked = requests.value?.items, !asked.isEmpty {
                    CardRow(title: "Your Requests", more: .grid(.requests, title: "Your Requests"), id: "requests") {
                        ForEach(asked.prefix(20)) { PosterButton(card: $0, caption: RequestWords.caption($0)) }
                    }
                }
            }
            .padding(.vertical, 40)
        }
        .task { await load() }
        .onChange(of: model.refreshTick) { Task { await load() } }
        .confirmationDialog("Sign out of this TV?", isPresented: $confirming, titleVisibility: .visible) {
            Button("Sign Out", role: .destructive) { Task { await model.signOut() } }
            Button("Cancel", role: .cancel) {}
        }
    }

    private func load() async {
        await model.loadMe()
        async let a: () = history.load(model, "/api/v1/history?page=1")
        async let b: () = requests.load(model, "/api/v1/requests?mine=true&page=1")
        _ = await (a, b)
    }

    /// "214 films · 1,032 episodes · 1,870 hours".
    private func stats(_ s: Stats) -> String {
        [s.movies == 1 ? "1 film" : "\(s.movies.formatted()) films",
         s.episodes == 1 ? "1 episode" : "\(s.episodes.formatted()) episodes",
         s.hours == 1 ? "1 hour" : "\(s.hours.formatted()) hours"].joined(separator: " · ")
    }
}
