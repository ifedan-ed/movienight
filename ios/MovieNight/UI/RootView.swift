import Combine
import SwiftUI
import MovieNightKit

/// Signed out, "Who's watching?", or the tabs; the player over all of it.
struct RootView: View {
    @Environment(AppModel.self) private var model

    var body: some View {
        @Bindable var model = model
        Group {
            switch model.phase {
            case .starting, .checkingProfiles:
                // A blank screen for the moment the profiles take (at most 4 s),
                // so Home doesn't flash up before the picker.
                Color(.systemBackground).ignoresSafeArea()
            case .signedOut:
                SignInView()
            case let .picking(closable):
                WhoView(closable: closable)
            case .ready:
                MainTabs().id(model.generation)
            }
        }
        .toasts()
        // Back from the player, what it changed (the resume point, a watch
        // recorded at the end) shows at once: the screens fetch again once
        // the player's last report has had a moment to land.
        .fullScreenCover(item: $model.play, onDismiss: {
            Task {
                try? await Task.sleep(nanoseconds: 1_200_000_000)
                model.resync()
            }
        }) { req in
            PlayerScreen(request: req)
        }
        .onOpenURL { url in handle(url) }
        .onReceive(NotificationCenter.default.publisher(for: UIApplication.didBecomeActiveNotification)) { _ in model.resync() }
    }

    private func handle(_ url: URL) {
        guard let link = DeepLink(url: url) else { return }
        #if E2E
        if case let .e2eSignIn(token, server) = link { model.e2eSignIn(token: token, server: server); return }
        #endif
        if case .e2eSignIn = link { return }
        model.open(link)
    }
}

/// The five tabs, each with its own stack of pages.
struct MainTabs: View {
    @Environment(AppModel.self) private var model
    @State private var tab: MainTab = .home
    @State private var paths: [MainTab: [Route]] = [:]

    var body: some View {
        TabView(selection: $tab) {
            stack(.home) { HomeView() }
                .tabItem { Label("Home", systemImage: "house") }.tag(MainTab.home)
            stack(.discover) { DiscoverView() }
                .tabItem { Label("Discover", systemImage: "safari") }.tag(MainTab.discover)
            stack(.search) { SearchView() }
                .tabItem { Label("Search", systemImage: "magnifyingglass") }.tag(MainTab.search)
            stack(.lists) { ListsView() }
                .tabItem { Label("Lists", systemImage: "list.bullet.rectangle") }.tag(MainTab.lists)
            stack(.profile) { ProfileView() }
                .tabItem { Label("Profile", systemImage: "person.crop.circle") }.tag(MainTab.profile)
        }
        .onChange(of: model.pendingLink) { _, link in follow(link) }
        .onAppear { follow(model.pendingLink) }
    }

    private func stack(_ t: MainTab, @ViewBuilder _ root: () -> some View) -> some View {
        NavigationStack(path: Binding(get: { paths[t] ?? [] }, set: { paths[t] = $0 })) {
            root().navigationDestination(for: Route.self) { RouteView(route: $0) }
        }
    }

    /// A link from outside (or a card that opens a page in another tab).
    private func follow(_ link: DeepLink?) {
        guard let link else { return }
        model.pendingLink = nil
        switch link {
        case let .tab(t): tab = t
        case let .title(media, id): push(.title(media: media, id: id))
        case let .season(show, n, e): push(.season(show: show, number: n, episode: e))
        case let .person(id): push(.person(id))
        case let .list(id): tab = .lists; paths[.lists, default: []].append(.list(id))
        case let .link(code): tab = .profile; paths[.profile, default: []].append(.link(code: code))
        case .requests: tab = .profile; paths[.profile, default: []].append(.requests)
        case .approvals: tab = .profile; paths[.profile, default: []].append(.approvals)
        case .play: model.open(link)
        case .e2eSignIn: break
        }
    }

    /// A page opens on top of the tab in use.
    private func push(_ r: Route) {
        paths[tab, default: []].append(r)
    }
}

/// The page for a route.
struct RouteView: View {
    let route: Route

    var body: some View {
        switch route {
        case let .title(media, id): TitleView(media: media, id: id)
        case let .season(show, n, e): SeasonView(show: show, number: n, focus: e)
        case let .person(id): PersonView(id: id)
        case let .list(id): ListPageView(id: id)
        case let .collection(kind): CollectionView(kind: kind)
        case let .browse(key, tab, title): BrowseView(key: key, tab: tab, title: title)
        case let .link(code): LinkTVView(code: code)
        case .devices: DevicesView()
        case .emails: EmailsView()
        case .requests: RequestsView()
        case .approvals: ApprovalsView()
        case .subtitles: SubtitleSettingsView()
        case .jellyfin: JellyfinView()
        case .notifications: NotificationsView()
        }
    }
}
