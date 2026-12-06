import SwiftUI
import MovieNightKit

/// Signed out, "Who's watching?", or the tabs; the player over all of it.
struct TVRoot: View {
    @Environment(TVModel.self) private var model

    var body: some View {
        @Bindable var model = model
        ZStack {
            switch model.phase {
            case .starting, .checkingProfiles:
                // Black for the moment the profiles take (at most 4 s), so
                // Home doesn't flash up before the picker.
                Color.black.ignoresSafeArea()
            case .signedOut:
                SignInView()
            case let .picking(closable):
                WhoView(closable: closable)
            case .ready:
                MainTabs().id(model.generation)
            }
        }
        .toasts()
        .fullScreenCover(item: $model.play, onDismiss: { model.playerClosed() }) { request in
            PlayerScreen(request: request)
        }
    }
}

/// The tabs along the top, as the TV's own apps have them, each with its
/// own stack of pages. Menu on the remote goes back a page, then to the
/// tab bar, then out of the app (tvOS's own rule for a tab bar).
struct MainTabs: View {
    @Environment(TVModel.self) private var model
    @State private var tab: MainTab = .home

    enum MainTab: Hashable { case home, movies, shows, search, lists, profile }

    var body: some View {
        TabView(selection: $tab) {
            // Home, Movies and Shows are the website's three Home tabs
            // (For You, Movies, Shows), each the person's own rows for it.
            stack { HomeView(tab: .forYou) }
                .tabItem { Text("Home") }.tag(MainTab.home)
            stack { HomeView(tab: .movies) }
                .tabItem { Text("Movies") }.tag(MainTab.movies)
            stack { HomeView(tab: .shows) }
                .tabItem { Text("Shows") }.tag(MainTab.shows)
            stack { SearchView() }
                .tabItem { Image(systemName: "magnifyingglass").accessibilityLabel("Search") }.tag(MainTab.search)
            stack { ListsView() }
                .tabItem { Text("My Lists") }.tag(MainTab.lists)
            stack { ProfileView() }
                .tabItem { Text(model.me?.profile.name ?? "Profile") }.tag(MainTab.profile)
        }
    }

    private func stack(@ViewBuilder _ root: () -> some View) -> some View {
        NavigationStack {
            root().navigationDestination(for: Route.self) { RouteView(route: $0) }
        }
    }
}

/// Where a press on a card goes.
enum Route: Hashable {
    case title(media: String, id: Int)
    case season(show: Int, number: Int, showTitle: String)
    case person(Int)
    /// A grid of titles: a row's See all, a collection, a list, the requests.
    case grid(GridSource, title: String)
    /// What was watched, newest first.
    case watched
    /// Browse Movies or Shows by sort and genre (nil: All Genres).
    case browse(media: String, genre: Int?)
}

/// What a grid page lists, and the address of its pages.
enum GridSource: Hashable {
    case browse(key: String, tab: String)
    case collection(String)
    case list(Int)
    case requests

    var path: String {
        switch self {
        case let .browse(key, tab): return "/api/v1/browse?key=\(API.enc(key))&tab=\(API.enc(tab))"
        case let .collection(kind): return "/api/v1/collection/\(API.enc(kind))"
        case let .list(id): return "/api/v1/lists/\(id)"
        case .requests: return "/api/v1/requests?mine=true"
        }
    }
}

extension Card {
    var route: Route { .title(media: mediaType, id: tmdbId) }
}

/// The page for a route.
struct RouteView: View {
    let route: Route

    var body: some View {
        switch route {
        case let .title(media, id): TitleView(media: media, id: id)
        case let .season(show, n, name): SeasonView(show: show, number: n, showTitle: name)
        case let .person(id): PersonView(id: id)
        case let .grid(source, title): GridPage(source: source, title: title)
        case .watched: WatchedPage()
        case let .browse(media, genre): BrowseView(media: media, genre: genre)
        }
    }
}

// ------------------------------------------------------------ toasts

extension View {
    /// The model's toasts, at the top right as the TV's own notices show,
    /// for three seconds.
    func toasts() -> some View { modifier(ToastLayer()) }
}

private struct ToastLayer: ViewModifier {
    @Environment(TVModel.self) private var model

    func body(content: Content) -> some View {
        content.overlay(alignment: .topTrailing) {
            if let t = model.toast {
                Label(t.text, systemImage: t.error ? "exclamationmark.circle.fill" : "checkmark.circle.fill")
                    .font(.headline)
                    .padding(.horizontal, 30).padding(.vertical, 18)
                    .background(.regularMaterial, in: Capsule())
                    .foregroundStyle(t.error ? Color.red : Color.primary)
                    .padding(.top, 50).padding(.trailing, 80)
                    .transition(.move(edge: .top).combined(with: .opacity))
                    .accessibilityIdentifier("toast")
                    .task(id: t.id) {
                        try? await Task.sleep(nanoseconds: 3_000_000_000)
                        if model.toast?.id == t.id { withAnimation { model.toast = nil } }
                    }
            }
        }
        .animation(.easeOut(duration: 0.25), value: model.toast)
    }
}
