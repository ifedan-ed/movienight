import Foundation

/// The movienight:// links the app opens, the same ones the Expo app's
/// routes answered (and the TV app's): a title, a season with an episode,
/// a person, a list, the TV sign-in page with its code, the player, and
/// the tabs. A notification carries one of these too (PushRegistrar).
///
///   movienight://title/movie/603            movienight://season/1396/2?episode=5
///   movienight://person/287                 movienight://list/12
///   movienight://link?code=ABCD2345         movienight://watch/movie/603
///   movienight://watch/tv/1396?season=1&episode=2
///   movienight://search  ://discover  ://lists  ://profile  ://requests
enum DeepLink: Equatable {
    case tab(MainTab)
    case title(media: String, id: Int)
    case season(show: Int, number: Int, episode: Int?)
    case person(Int)
    case list(Int)
    case link(code: String?)
    case requests
    case approvals
    case play(media: String, id: Int, season: Int?, episode: Int?)
    case e2eSignIn(token: String, server: String?)

    init?(url: URL) {
        guard url.scheme?.lowercased() == "movienight" else { return nil }
        // movienight://title/movie/1: "title" is the host, the rest the path.
        let parts = ([url.host ?? ""] + url.pathComponents.filter { $0 != "/" }).filter { !$0.isEmpty }
        let query = URLComponents(url: url, resolvingAgainstBaseURL: false)?.queryItems ?? []
        func q(_ name: String) -> String? { query.first { $0.name == name }?.value }
        func qi(_ name: String) -> Int? { q(name).flatMap(Int.init) }
        switch parts.first {
        case "title" where parts.count >= 3:
            guard ["movie", "tv"].contains(parts[1]), let id = Int(parts[2]) else { return nil }
            self = .title(media: parts[1], id: id)
        case "season" where parts.count >= 3:
            guard let show = Int(parts[1]), let n = Int(parts[2]) else { return nil }
            self = .season(show: show, number: n, episode: qi("episode"))
        case "person" where parts.count >= 2:
            guard let id = Int(parts[1]) else { return nil }
            self = .person(id)
        case "list" where parts.count >= 2:
            guard let id = Int(parts[1]) else { return nil }
            self = .list(id)
        case "link":
            self = .link(code: q("code"))
        case "watch" where parts.count >= 3:
            guard ["movie", "tv"].contains(parts[1]), let id = Int(parts[2]) else { return nil }
            self = .play(media: parts[1], id: id, season: qi("season"), episode: qi("episode"))
        case "requests":
            self = .requests
        case "approvals":
            self = .approvals
        case "e2e-signin":
            guard let token = q("token") else { return nil }
            self = .e2eSignIn(token: token, server: q("server"))
        case let tab?:
            guard let t = MainTab(rawValue: tab) else { return nil }
            self = .tab(t)
        default:
            return nil
        }
    }
}

/// The five tabs, as their links name them.
enum MainTab: String, CaseIterable, Hashable {
    case home, discover, search, lists, profile
}
