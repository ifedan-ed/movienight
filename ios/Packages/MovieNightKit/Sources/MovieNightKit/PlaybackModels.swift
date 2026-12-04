import Foundation

// Playback: POST /api/v1/title/{media}/{id}/watch and /watch/report, the
// subtitles found online, and the subtitle search. The same calls the
// website's player and the Android TV app make.

/// What this iPhone plays without help, in the server's vocabulary. The
/// server sends the file as it is when everything in it is listed, copies
/// the streams into HLS when only the container doesn't suit (MKV), and
/// converts only what isn't listed (Caps.swift in the app fills it in).
public struct WatchCaps: Codable, Hashable, Sendable {
    public var directContainers: [String]
    public var directVideo: [String]
    public var directAudio: [String]
    public var hlsVideo: [String]
    public var hlsAudio: [String]
    public var audioChannels: Int?

    public init(directContainers: [String], directVideo: [String], directAudio: [String], hlsVideo: [String], hlsAudio: [String], audioChannels: Int?) {
        self.directContainers = directContainers
        self.directVideo = directVideo
        self.directAudio = directAudio
        self.hlsVideo = hlsVideo
        self.hlsAudio = hlsAudio
        self.audioChannels = audioChannels
    }
}

/// A subtitle chosen in the player: one of the file's (by the server's
/// index) or one found online (by its id). Here, not in MovieNightPlayback,
/// so the menus built from it (PlayerChoices) are tested on Linux too.
public enum SubChoice: Hashable, Sendable {
    case track(Int)
    case online(Int)
}

public struct WatchIn: Codable, Hashable, Sendable {
    public var caps: WatchCaps
    public var season: Int?
    public var episode: Int?
    public var audio: Int?
    public var burnSubtitle: Int?
    public var replace: String?

    public init(caps: WatchCaps, season: Int?, episode: Int?, audio: Int? = nil, burnSubtitle: Int? = nil, replace: String? = nil) {
        self.caps = caps
        self.season = season
        self.episode = episode
        self.audio = audio
        self.burnSubtitle = burnSubtitle
        self.replace = replace
    }
}

/// A track of the file: the server's index, its label and codec.
public struct WatchTrack: Codable, Hashable, Sendable, Identifiable {
    public var index: Int
    public var label: String
    @Default.Blank public var codec: String
    public var language: String?
    /// "text" or "image" for subtitles; "ass" for styled ones.
    public var kind: String?
    /// A text subtitle's file (the server converts it to WebVTT or keeps
    /// ASS); nil for a picture subtitle, which HLS has burnt in.
    public var url: String?
    @Default.False public var external: Bool
    @Default.False public var isDefault: Bool
    @Default.False public var forced: Bool
    @Default.False public var hearingImpaired: Bool
    @Default.Zero public var channels: Int
    public var id: Int { index }

    enum CodingKeys: String, CodingKey {
        case index, label, codec, language, kind, url, external, forced, hearingImpaired, channels
        case isDefault = "default"
    }
}

/// A subtitle found online and kept as a track of the playing file for the
/// whole household.
public struct OnlineSubtitle: Codable, Hashable, Sendable, Identifiable {
    public var id: Int
    public var label: String
    @Default.Blank public var language: String
    @Default.Blank public var kind: String
    public var url: String
    @Default.Blank public var source: String
    @Default.Blank public var release: String
    @Default.False public var hearingImpaired: Bool
    @Default.ZeroDouble public var delayS: Double
    @Default.False public var canRemove: Bool
}

public struct WatchNext: Codable, Hashable, Sendable {
    public var season: Int
    public var episode: Int
    public var title: String
}

public struct WatchSegment: Codable, Hashable, Sendable {
    /// intro, credits, recap, preview.
    public var kind: String
    public var startS: Double
    public var endS: Double
}

public struct WatchChapter: Codable, Hashable, Sendable {
    public var startS: Double
    @Default.Blank public var name: String
}

public struct WatchOut: Codable, Hashable, Sendable {
    public var ticket: String
    /// "direct" (the file as it is) or "hls".
    public var mode: String
    public var url: String
    public var title: String
    @Default.ZeroDouble public var durationS: Double
    @Default.ZeroDouble public var resumeS: Double
    @Default.Blank public var backdrop: String
    public var year: Int?
    @Default.Blank public var mediaType: String
    public var season: Int?
    public var episode: Int?
    /// "library" (Movie Night's own media service, whose HLS segments carry
    /// the file's own timestamps) or "jellyfin".
    @Default.Blank public var source: String
    @Default.List<WatchTrack> public var audio: [WatchTrack]
    public var audioIndex: Int?
    @Default.List<WatchTrack> public var subtitles: [WatchTrack]
    public var subtitleIndex: Int?
    @Default.List<OnlineSubtitle> public var onlineSubtitles: [OnlineSubtitle]
    public var subtitleOnlineId: Int?
    public var burntSubtitle: Int?
    /// A subtitle source is set up: the menu offers Download subtitles.
    @Default.False public var subtitleSearch: Bool
    @Default.List<WatchChapter> public var chapters: [WatchChapter]
    @Default.List<WatchSegment> public var segments: [WatchSegment]
    public var next: WatchNext?

    public var isHLS: Bool { mode == "hls" }
    /// The media service's own HLS (not Jellyfin's): read on the file's clock.
    public var isLibraryHLS: Bool { isHLS && source != "jellyfin" }
}

public struct WatchReportIn: Codable, Hashable, Sendable {
    public var ticket: String
    /// start, progress, pause, stop.
    public var event: String
    public var positionS: Double
    public var durationS: Double
    public var paused: Bool
    public var transcoded: Bool
    public var audio: Int?
    public var subtitle: Int?

    public init(ticket: String, event: String, positionS: Double, durationS: Double, paused: Bool, transcoded: Bool, audio: Int?, subtitle: Int?) {
        self.ticket = ticket
        self.event = event
        self.positionS = positionS
        self.durationS = durationS
        self.paused = paused
        self.transcoded = transcoded
        self.audio = audio
        self.subtitle = subtitle
    }
}

public struct WatchReportOut: Codable, Hashable, Sendable {
    @Default.False public var watched: Bool
}

public struct SubtitleLanguage: Codable, Hashable, Sendable, Identifiable {
    public var code: String
    public var name: String
    public var id: String { code }
}

public struct SubtitleLanguages: Codable, Hashable, Sendable {
    @Default.False public var enabled: Bool
    @Default.Blank public var `default`: String
    @Default.List<SubtitleLanguage> public var languages: [SubtitleLanguage]
}

public struct SubtitleResult: Codable, Hashable, Sendable, Identifiable {
    public var source: String
    @Default.Blank public var sourceLabel: String
    public var id: String
    @Default.Blank public var language: String
    @Default.Blank public var release: String
    @Default.False public var hearingImpaired: Bool
    @Default.False public var machineTranslated: Bool
    @Default.False public var hashMatch: Bool
    @Default.Zero public var downloads: Int
    @Default.True public var available: Bool
}

public struct SubtitleSearchOut: Codable, Hashable, Sendable {
    @Default.List<SubtitleResult> public var results: [SubtitleResult]
    @Default.Zero public var hidden: Int
    @Default.List<String> public var notes: [String]

    public init(notes: [String]) { self.notes = notes }
}

public struct SubtitleAddIn: Codable, Hashable, Sendable {
    public var ticket: String
    public var source: String
    public var id: String
    public init(ticket: String, source: String, id: String) { self.ticket = ticket; self.source = source; self.id = id }
}

public struct SubtitleChoiceIn: Codable, Hashable, Sendable {
    public var ticket: String
    /// The file's track index as a string, "o<id>" for an online one, "" for off.
    public var track: String
    public var language: String
    public var forced: Bool
    public var hearingImpaired: Bool
    public init(ticket: String, track: String, language: String = "", forced: Bool = false, hearingImpaired: Bool = false) {
        self.ticket = ticket
        self.track = track
        self.language = language
        self.forced = forced
        self.hearingImpaired = hearingImpaired
    }
}

public struct SubtitleDelayIn: Codable, Hashable, Sendable {
    public var delayS: Double
    public init(delayS: Double) { self.delayS = delayS }
}
