import Foundation

// The Movie Night API's answers the iPhone app reads, by the server's
// schema names (docs/openapi.json). JSON keys are snake_case and are read
// with `.convertFromSnakeCase` (API.decoder), so `tmdb_id` is `tmdbId`.
// Only the fields the app uses are here; unknown fields are ignored, so a
// newer server never breaks this app. Required fields (by the schema) are
// plain properties; the rest are optional or `@Default...` (Defaults.swift).

public enum MediaType: String, Codable, Hashable, Sendable {
    case movie, tv
}

/// A title on a poster: rows, grids, search results.
public struct Card: Codable, Hashable, Identifiable, Sendable {
    public var key: String
    public var mediaType: String
    public var tmdbId: Int
    public var title: String
    public var year: Int?
    public var poster: String?
    public var backdrop: String?
    public var overview: String?
    public var vote: Double?
    public var genres: [String]?
    public var heroLabel: String?
    @Default.False public var inLibrary: Bool
    @Default.False public var watchlist: Bool
    @Default.False public var favorite: Bool
    @Default.Zero public var watched: Int
    public var rating: Int?
    public var request: String?
    public var progress: Progress?
    // A request's own details, on the Requests page (GET /api/v1/requests):
    // what of a show was asked for, by whom, and how it ended (requested,
    // dry_run, declined, failed). Empty or nil on every other card.
    @Default.List<Int> public var requestSeasons: [Int]
    @Default.List<EpisodeMark> public var requestEpisodes: [EpisodeMark]
    public var requestedBy: String?
    public var requestStatus: String?

    public var id: String { key }
    public var media: MediaType { MediaType(rawValue: mediaType) ?? .movie }
}

/// How far a download is (Radarr or Sonarr's queue).
public struct Progress: Codable, Hashable, Sendable {
    public var percent: Int
    public var eta: String?
    public var status: String?
}

/// A person's own state of a title: the badges and the title page's buttons.
public struct TitleState: Codable, Hashable, Sendable {
    @Default.False public var inLibrary: Bool
    @Default.False public var watchlist: Bool
    @Default.False public var favorite: Bool
    @Default.Zero public var watched: Int
    public var rating: Int?
    /// pending, processing, partial, available, approval (a kid's request
    /// waiting for a grown-up), dry_run, or nil when nobody asked.
    public var request: String?
    public var progress: Progress?
    public var requestedAt: String?

    public init() {}
}

public struct CastMember: Codable, Hashable, Sendable {
    public var id: Int?
    public var name: String?
    public var character: String?
    public var photo: String?
}

public struct RatingEntry: Codable, Hashable, Sendable {
    public var name: String
    public var rating: Int
    public var ratedAt: String
    public var review: String?
    @Default.False public var mine: Bool
}

public struct Community: Codable, Hashable, Sendable {
    public var average: Double?
    @Default.Zero public var count: Int
    public var mine: RatingEntry?
    @Default.List<RatingEntry> public var others: [RatingEntry]
}

public struct Scores: Codable, Hashable, Sendable {
    public var imdbRating: Double?
    public var rtCritics: Int?
    public var rtAudience: Int?
    public var rtUrl: String?
    public var metacritic: Int?
    public var letterboxd: Double?
    public var traktRating: Double?
}

public struct Season: Codable, Hashable, Sendable, Identifiable {
    public var number: Int
    public var name: String?
    public var poster: String?
    public var episodes: Int?
    public var airDate: String?
    /// Whether this season is requested or in the library (a request's state).
    public var status: String?
    @Default.Zero public var watched: Int
    public var id: Int { number }
}

/// Where the person stopped, from this app or any player Movie Night hears from.
public struct Resume: Codable, Hashable, Sendable {
    public var positionS: Int
    public var durationS: Int?
    public var percent: Int?
    public var season: Int?
    public var episode: Int?
    public var episodeTitle: String?
    public var state: String
    public var client: String?
}

public struct EpisodeRef: Codable, Hashable, Sendable {
    public var season: Int?
    public var episode: Int?
    public var name: String?
    public var airDate: String?
}

/// One watch in the history (the title page lists a film's watches).
public struct Watch: Codable, Hashable, Sendable {
    public var ids: [Int]
    public var watchedAt: String
    public var sources: [String]
}

public struct TitleDetail: Codable, Hashable, Sendable {
    public var key: String
    public var mediaType: String
    public var tmdbId: Int
    public var title: String
    public var year: Int?
    public var tagline: String?
    public var overview: String?
    public var poster: String?
    public var backdrop: String?
    public var runtime: Int?
    public var certification: String?
    public var vote: Double?
    @Default.List<String> public var genres: [String]
    @Default.List<String> public var directors: [String]
    public var directorLabel: String
    @Default.List<String> public var writers: [String]
    @Default.List<String> public var studios: [String]
    @Default.List<String> public var networks: [String]
    @Default.List<String> public var languages: [String]
    public var releaseDate: String?
    public var numberOfSeasons: Int?
    @Default.False public var ongoing: Bool
    @Default.List<Season> public var seasons: [Season]
    @Default.List<CastMember> public var cast: [CastMember]
    public var community: Community?
    public var scores: Scores?
    public var resume: Resume?
    public var nextEpisode: EpisodeRef?
    public var state: TitleState
    @Default.List<Watch> public var watches: [Watch]
    public var trailer: String?
    public var imdbUrl: String?
    public var tmdbUrl: String

    public var media: MediaType { MediaType(rawValue: mediaType) ?? .movie }
}

public struct ScoresOut: Codable, Hashable, Sendable {
    public var scores: Scores?
    public var note: String?
}

public struct RelatedCollection: Codable, Hashable, Sendable {
    public var name: String?
    @Default.List<Card> public var items: [Card]
}

public struct RelatedOut: Codable, Hashable, Sendable {
    @Default.List<Card> public var recommendations: [Card]
    public var collection: RelatedCollection?
}

/// The episode a show's Play starts, with that episode's own heart and stars.
public struct NextEpisode: Codable, Hashable, Sendable {
    public var season: Int
    public var episode: Int
    public var label: String
    @Default.False public var favorite: Bool
    public var rating: Int?
}

public struct NextEpisodeOut: Codable, Hashable, Sendable {
    public var next: NextEpisode?
}

public struct Episode: Codable, Hashable, Sendable, Identifiable {
    public var number: Int
    public var name: String
    public var overview: String?
    public var still: String?
    public var runtime: Int?
    public var vote: Double?
    @Default.True public var aired: Bool
    public var airDate: String?
    @Default.False public var inLibrary: Bool
    @Default.Zero public var watched: Int
    @Default.False public var favorite: Bool
    public var rating: Int?
    /// This episode's request: pending, processing, available, approval (a
    /// kid's ask waiting for a grown-up), or nil when nobody asked.
    public var request: String?
    public var id: Int { number }

    /// Nobody has it and nobody asked: it can be requested.
    public var requestable: Bool { !inLibrary && request == nil }
}

public struct SeasonOut: Codable, Hashable, Sendable {
    public var showId: Int
    public var number: Int
    public var name: String?
    public var overview: String?
    public var episodes: [Episode]
    /// Sonarr is set up and this profile may ask.
    @Default.False public var canRequest: Bool
}

/// One episode's state in a request's answer.
/// One episode, by its season and number (TMDB's numbering).
public struct EpisodeMark: Codable, Hashable, Sendable {
    public var season: Int
    public var episode: Int
    public init(season: Int, episode: Int) { self.season = season; self.episode = episode }
}

public struct EpisodeRequestState: Codable, Hashable, Sendable {
    public var season: Int
    public var episode: Int
    public var request: String?
}

// ---- Home

public struct HomeRowSpec: Codable, Hashable, Sendable, Identifiable {
    public var key: String
    public var title: String
    @Default.Blank public var style: String
    public var id: String { key }
}

public struct HomeOut: Codable, Hashable, Sendable {
    public var tab: String
    public var rows: [HomeRowSpec]
}

public struct RowMore: Codable, Hashable, Sendable {
    public var key: String
    public var title: String
}

/// A Continue watching / Up next card (wide).
public struct UpNextItem: Codable, Hashable, Sendable {
    public var key: String?
    @Default.Blank public var title: String
    public var subtitle: String?
    public var mediaType: String?
    public var tmdbId: Int?
    public var season: Int?
    public var episode: Int?
    public var backdrop: String?
    public var still: String?
    public var poster: String?
    public var imageItem: String?
    public var seriesItem: String?
    @Default.Zero public var progress: Int
    @Default.True public var playable: Bool
    public var runtimeMin: Int?
    public var request: String?
    public var download: Progress?
    @Default.False public var isNew: Bool

    enum CodingKeys: String, CodingKey {
        case key, title, subtitle, mediaType, tmdbId, season, episode, backdrop, still, poster, imageItem, seriesItem,
             progress, playable, runtimeMin, request, download
        case isNew = "new"
    }
}

/// One row of a Home row group: posters, or wide cards. The server sends
/// both kinds in one list, told apart by `style`.
public enum HomeRow: Hashable, Sendable, Identifiable {
    case posters(id: String, title: String, subtitle: String?, listId: Int?, more: RowMore?, items: [Card])
    case wide(id: String, title: String, subtitle: String?, items: [UpNextItem])

    public var id: String {
        switch self {
        case let .posters(id, _, _, _, _, _), let .wide(id, _, _, _): return id
        }
    }
    public var title: String {
        switch self {
        case let .posters(_, t, _, _, _, _), let .wide(_, t, _, _): return t
        }
    }
    public var isEmpty: Bool {
        switch self {
        case let .posters(_, _, _, _, _, items): return items.isEmpty
        case let .wide(_, _, _, items): return items.isEmpty
        }
    }
}

public struct RowsOut: Decodable, Hashable, Sendable {
    public var rows: [HomeRow]
    public var note: String?

    private struct Raw: Decodable {
        var id: String
        var title: String
        var subtitle: String?
        var style: String?
        var listId: Int?
        var more: RowMore?
    }
    private struct Posters: Decodable { var items: [Card] }
    private struct Wide: Decodable { var items: [UpNextItem] }
    private enum Keys: String, CodingKey { case rows, note }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: Keys.self)
        note = try c.decodeIfPresent(String.self, forKey: .note)
        var list = try c.nestedUnkeyedContainer(forKey: .rows)
        var out: [HomeRow] = []
        while !list.isAtEnd {
            // Each row is read twice: its heading, then its items as the
            // style says. A row this app can't read is skipped, not fatal.
            let one = try list.decode(AnyRow.self)
            if let row = one.row { out.append(row) }
        }
        rows = out
    }

    private struct AnyRow: Decodable {
        var row: HomeRow?
        init(from decoder: Decoder) throws {
            guard let raw = try? Raw(from: decoder) else { row = nil; return }
            if raw.style == "landscape" {
                let items = (try? Wide(from: decoder).items) ?? []
                row = .wide(id: raw.id, title: raw.title, subtitle: raw.subtitle, items: items)
            } else {
                let items = (try? Posters(from: decoder).items) ?? []
                row = .posters(id: raw.id, title: raw.title, subtitle: raw.subtitle, listId: raw.listId, more: raw.more, items: items)
            }
        }
    }
}

public struct CardsOut: Codable, Hashable, Sendable {
    public var items: [Card]
}

/// A page of a grid (Discover, Browse, a list, a collection).
public struct PageOut: Codable, Hashable, Sendable {
    public var items: [Card]
    @Default.False public var more: Bool
    public var note: String?
    public var count: Int?
}

// ---- Lists

public struct PersonalCollection: Codable, Hashable, Sendable {
    public var count: Int
    @Default.List<String> public var posters: [String]
}

public struct ListSummary: Codable, Hashable, Sendable, Identifiable {
    public var id: Int
    public var name: String
    public var kind: String
    public var group: String
    public var by: String
    public var count: Int?
    @Default.False public var starred: Bool
    @Default.False public var pinned: Bool
    @Default.List<String> public var posters: [String]
}

public struct ListsOut: Codable, Hashable, Sendable {
    public var watchlist: PersonalCollection
    public var favorites: PersonalCollection
    public var ratings: PersonalCollection
    public var lists: [ListSummary]
}

public struct ListOut: Codable, Hashable, Sendable {
    public var id: Int
    public var name: String
    public var kind: String
    public var group: String
    public var by: String
    public var count: Int?
    public var pinned: Bool
    public var starred: Bool
    public var editable: Bool
    @Default.Zero public var movies: Int
    @Default.Zero public var shows: Int
    @Default.Zero public var notShown: Int
    public var items: [Card]
    public var more: Bool
}

public struct ListFlags: Codable, Hashable, Sendable {
    @Default.False public var pinned: Bool
    @Default.False public var starred: Bool
}

public struct ListMembership: Codable, Hashable, Sendable, Identifiable {
    public var id: Int
    public var name: String
    public var inList: Bool
}

public struct ListsForTitleOut: Codable, Hashable, Sendable {
    public var lists: [ListMembership]
}

public struct NewID: Codable, Hashable, Sendable {
    public var id: Int
}

// ---- Search and people

public struct PersonHit: Codable, Hashable, Sendable, Identifiable {
    public var id: Int?
    public var name: String?
    public var photo: String?
    public var knownFor: String?
}

public struct SearchMore: Codable, Hashable, Sendable {
    @Default.False public var library: Bool
    @Default.False public var tmdb: Bool
    @Default.False public var people: Bool
}

public struct SearchOut: Codable, Hashable, Sendable {
    public var library: [Card]
    public var tmdb: [Card]
    public var people: [PersonHit]
    @Default.False public var ai: Bool
    public var corrected: String?
    @Default.Blank public var first: String
    public var more: SearchMore?
    public var note: String?
}

public struct AiGuess: Codable, Hashable, Sendable {
    public var card: Card
    public var why: String?
}

public struct AiGuessOut: Codable, Hashable, Sendable {
    public var matches: [AiGuess]
    public var note: String?
}

public struct PersonOut: Codable, Hashable, Sendable {
    public var name: String?
    public var photo: String?
    public var biography: String?
    public var birthday: String?
    public var placeOfBirth: String?
    public var knownFor: String?
    public var items: [Card]
}

public struct Genre: Codable, Hashable, Sendable, Identifiable {
    public var id: Int
    public var name: String
}

public struct GenresOut: Codable, Hashable, Sendable {
    public var genres: [Genre]
}

// ---- The person

public struct Profile: Codable, Hashable, Sendable, Identifiable {
    public var id: Int
    public var name: String
    @Default.Blank public var avatar: String
    @Default.Blank public var colour: String
    @Default.False public var active: Bool
    @Default.False public var kid: Bool
    @Default.False public var pin: Bool
    @Default.False public var owner: Bool
    /// A kid's requests: "off", "approval" (wait for a grown-up) or "on".
    @Default.Blank public var requests: String
}

public struct ProfilesOut: Codable, Hashable, Sendable {
    public var items: [Profile]
    @Default.Zero public var active: Int
}

public struct Stats: Codable, Hashable, Sendable {
    @Default.Zero public var movies: Int
    @Default.Zero public var episodes: Int
    @Default.Zero public var hours: Int
    @Default.Zero public var thisYear: Int
    @Default.Zero public var ratings: Int
    @Default.Zero public var watchlist: Int
}

public struct TextLimits: Codable, Hashable, Sendable {
    public var searchMaxChars: Int?
    public var textMaxChars: Int?
    public var batchMaxItems: Int?
}

public struct JellyfinLink: Codable, Hashable, Sendable {
    @Default.False public var linked: Bool
    @Default.False public var canPlay: Bool
    public var userName: String?
    public var playsNotice: String?
}

public struct Features: Codable, Hashable, Sendable {
    @Default.False public var requests: Bool
    @Default.False public var email: Bool
    @Default.False public var jellyfin: Bool
}

public struct MeOut: Codable, Hashable, Sendable {
    public var user: String
    public var displayName: String?
    @Default.False public var isAdmin: Bool
    public var stats: Stats
    public var jellyfin: JellyfinLink
    public var features: Features
    public var limits: TextLimits?
    public var profile: Profile
    @Default.Zero public var profileCount: Int
    public var timeZone: String?
    @Default.Blank public var timeZoneMode: String
    @Default.List<String> public var adminNotices: [String]
}

public struct HistoryItem: Codable, Hashable, Sendable {
    public var card: Card?
    public var ids: [Int]
    public var mediaType: String
    public var title: String
    public var watchedAt: String
    public var season: Int?
    public var episode: Int?
    @Default.False public var episodeFavorite: Bool
    public var episodeRating: Int?
}

public struct HistoryOut: Codable, Hashable, Sendable {
    public var items: [HistoryItem]
    @Default.False public var more: Bool
}

public struct DeviceOut: Codable, Hashable, Sendable, Identifiable {
    public var id: Int
    public var name: String
    public var kind: String?
    public var createdAt: String
    public var lastUsedAt: String?
    public var expiresAt: String
    public var expiresBecause: String
}

public struct EmailSettings: Codable, Hashable, Sendable {
    public var address: String?
    public var weekly: Bool
    public var monthly: Bool
    public var yearly: Bool
}

/// When subtitles show and in which language (GET/PUT /api/v1/me/subtitles).
public struct SubtitlePrefs: Codable, Hashable, Sendable {
    public var subtitleLanguage: String?
    /// off, foreign (forced tracks, and the full one for foreign audio) or always.
    public var subtitleMode: String

    public init(subtitleLanguage: String?, subtitleMode: String) {
        self.subtitleLanguage = subtitleLanguage
        self.subtitleMode = subtitleMode
    }

    enum CodingKeys: String, CodingKey { case subtitleLanguage, subtitleMode }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        subtitleLanguage = try c.decodeIfPresent(String.self, forKey: .subtitleLanguage)
        subtitleMode = try c.decodeIfPresent(String.self, forKey: .subtitleMode) ?? "foreign"
    }
}

public struct TimeZoneItem: Codable, Hashable, Sendable, Identifiable {
    public var name: String
    public var offset: String
    public var id: String { name }
}

public struct TimeZonesOut: Codable, Hashable, Sendable {
    public var zones: [TimeZoneItem]
}

/// A kid's request waiting for a grown-up's answer.
public struct Approval: Codable, Hashable, Sendable, Identifiable {
    public var id: Int
    public var profileName: String
    @Default.List<Int> public var seasons: [Int]
    /// Single episodes the kid asked for (with or besides whole seasons).
    @Default.List<EpisodeMark> public var episodes: [EpisodeMark]
    public var card: Card?
    public var createdAt: String
}

public struct ApprovalsOut: Codable, Hashable, Sendable {
    public var items: [Approval]
}

public struct RequestsOut: Codable, Hashable, Sendable {
    public var items: [Card]
    @Default.False public var more: Bool
    public var total: Int?
}

public struct RequestOut: Codable, Hashable, Sendable {
    @Default.False public var already: Bool
    public var state: TitleState
    /// Only when episodes were asked for: each one's status.
    @Default.List<EpisodeRequestState> public var episodes: [EpisodeRequestState]
}

// ---- Signing in

public struct ErrorReportsOut: Codable, Hashable, Sendable {
    @Default.False public var app: Bool
}

public struct SignInMethods: Codable, Hashable, Sendable {
    public var password: Bool
    public var oidc: Bool
    @Default.Blank public var oidcLabel: String
    public var errorReports: ErrorReportsOut?
}

public struct AppToken: Codable, Hashable, Sendable {
    public var token: String
    public var user: String
    public var deviceId: Int?
    public var knownDevice: String?

    public init(token: String, user: String, deviceId: Int?, knownDevice: String?) {
        self.token = token
        self.user = user
        self.deviceId = deviceId
        self.knownDevice = knownDevice
    }
}

public struct PairStart: Codable, Hashable, Sendable {
    public var code: String
    public var poll: String
    public var expiresIn: Int
    public var interval: Int
}

public struct PairPoll: Codable, Hashable, Sendable {
    public var status: String
    public var token: String?
    public var user: String?
    public var deviceId: Int?
}

public struct PairConfirm: Codable, Hashable, Sendable {
    public var device: String
}

public struct OK: Codable, Hashable, Sendable {
    public var ok: Bool?
}

/// A play the player is asked to start: a film, or a show's episode, from
/// where it stopped or from the start.
public struct PlayRequest: Identifiable, Equatable, Sendable {
    public let id = UUID()
    public var media: String
    public var tmdbId: Int
    public var season: Int?
    public var episode: Int?
    public var fromStart: Bool
    /// The second to start at, when the screen that asked shows one (the
    /// title page's "Resume 4:16" starts at 4:16 whichever player reported
    /// it last); nil: where the server says this play stopped.
    public var startAt: Double?

    public init(media: String, tmdbId: Int, season: Int? = nil, episode: Int? = nil, fromStart: Bool = false, startAt: Double? = nil) {
        self.media = media
        self.tmdbId = tmdbId
        self.season = season
        self.episode = episode
        self.fromStart = fromStart
        self.startAt = startAt
    }
}

/// Which kinds of notification a profile wants.
public struct PushPrefs: Codable, Hashable, Sendable {
    public var ready: Bool
    public var asked: Bool
    public var episodes: Bool
    public var tv: Bool
}
