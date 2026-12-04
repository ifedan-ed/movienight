import Foundation

// The words and numbers the app shows, as plain functions of plain values,
// so they are tested without a phone (Tests/MovieNightKitTests/WordsTests).

public enum Words {
    /// 1:02:03 or 2:03.
    /// "1 title", "3 titles": a count of titles as lists and pages show it.
    public static func titles(_ n: Int) -> String { n == 1 ? "1 title" : "\(n) titles" }

    /// What of a show a request names: "Seasons 2, 3", "S1 E3, E4",
    /// "Season 2 · S1 E3", or nil for a film or the whole show. Episodes are
    /// grouped by season, in order.
    public static func askedFor(seasons: [Int], episodes: [EpisodeMark]) -> String? {
        var parts: [String] = []
        let ss = seasons.sorted()
        if !ss.isEmpty { parts.append((ss.count == 1 ? "Season " : "Seasons ") + ss.map(String.init).joined(separator: ", ")) }
        let bySeason = Dictionary(grouping: episodes, by: \.season)
        for s in bySeason.keys.sorted() {
            let numbers = bySeason[s]!.map(\.episode).sorted()
            parts.append("S\(s) " + numbers.map { "E\($0)" }.joined(separator: ", "))
        }
        return parts.isEmpty ? nil : parts.joined(separator: " · ")
    }

    public static func clock(_ seconds: Double) -> String {
        let s = max(0, Int(seconds.isFinite ? seconds : 0))
        let h = s / 3600, m = (s % 3600) / 60, sec = s % 60
        return h > 0 ? String(format: "%d:%02d:%02d", h, m, sec) : String(format: "%d:%02d", m, sec)
    }

    /// 2 h 4 min, 54 min.
    public static func runtime(_ minutes: Int?) -> String? {
        guard let minutes, minutes > 0 else { return nil }
        if minutes < 60 { return "\(minutes) min" }
        return minutes % 60 == 0 ? "\(minutes / 60) h" : "\(minutes / 60) h \(minutes % 60) min"
    }

    /// +0.3 s, −1.2 s, 0.0 s.
    public static func signedSeconds(_ s: Double) -> String {
        if s > 0.0001 { return String(format: "+%.1f s", s) }
        if s < -0.0001 { return String(format: "\u{2212}%.1f s", -s) }
        return "0.0 s"
    }

    /// How long until an ISO time, as the title page says it.
    public static func until(_ iso: String?, now: Date = Date()) -> String {
        guard let iso, let date = parseDate(iso) else { return "" }
        let s = date.timeIntervalSince(now)
        if s <= 60 { return "almost done" }
        if s < 3600 { return "\(Int((s / 60).rounded())) min left" }
        if s < 86400 { return "\(Int((s / 3600).rounded())) h left" }
        return "\(Int((s / 86400).rounded())) d left"
    }

    /// An ISO date ("2026-11-28") or time ("2026-11-28T20:00:00Z", with or
    /// without fractions). A bare date is noon that day, so no time zone
    /// moves it to the day before.
    public static func parseDate(_ iso: String) -> Date? {
        if iso.count <= 10 {
            let f = DateFormatter()
            f.locale = Locale(identifier: "en_US_POSIX")
            f.dateFormat = "yyyy-MM-dd HH:mm"
            return f.date(from: iso + " 12:00")
        }
        let f = ISO8601DateFormatter()
        f.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        if let d = f.date(from: iso) { return d }
        f.formatOptions = [.withInternetDateTime]
        return f.date(from: iso)
    }

    /// The picture's size as a TV names it, from the width and height (a
    /// 1920 x 800 scope film is still 1080p).
    public static func resolutionBadge(width: Int, height: Int) -> String? {
        if width <= 0 || height <= 0 { return nil }
        if width >= 3200 || height >= 1800 { return "4K" }
        if width >= 1800 || height >= 1000 { return "1080p" }
        if width >= 1200 || height >= 700 { return "720p" }
        if height >= 560 { return "576p" }
        return "SD"
    }

    /// The sound's format, from the server's codec name, as a receiver names it.
    public static func audioCodecName(_ codec: String) -> String? {
        switch codec.lowercased() {
        case "": return nil
        case "ac3": return "Dolby Digital"
        case "eac3": return "Dolby Digital+"
        case "truehd": return "TrueHD"
        case "dts": return "DTS"
        case "aac": return "AAC"
        case "opus": return "Opus"
        case "flac": return "FLAC"
        case "mp3": return "MP3"
        case "vorbis": return "Vorbis"
        case "alac": return "ALAC"
        default: return codec.uppercased()
        }
    }

    /// 2.0, 5.1, 7.1.
    public static func channels(_ n: Int) -> String? {
        switch n {
        case ...0: return nil
        case 1: return "Mono"
        case 2: return "2.0"
        case 3: return "2.1"
        case 6: return "5.1"
        case 7: return "6.1"
        case 8: return "7.1"
        default: return "\(n) ch"
        }
    }

    /// A language code from a track ("eng", "pt-BR") in English words.
    public static func language(_ code: String?) -> String? {
        guard let code, !code.isEmpty, code != "und" else { return nil }
        let name = Locale(identifier: "en").localizedString(forLanguageCode: code)
        return (name?.isEmpty == false ? name : nil) ?? code.uppercased()
    }

    /// What the player's title line shows. An episode's watch title is
    /// "Show · S01E02 · Episode name"; a film's is its name.
    public struct TitleLines: Equatable, Sendable {
        public var title: String
        public var code: String?
        public var episode: String?
    }

    public static func titleLines(_ watchTitle: String) -> TitleLines {
        let parts = watchTitle.components(separatedBy: " · ")
        if parts.count >= 3, parts[1].range(of: #"^S\d+E\d+$"#, options: .regularExpression) != nil {
            return TitleLines(title: parts[0], code: parts[1], episode: parts[2...].joined(separator: " · "))
        }
        return TitleLines(title: watchTitle, code: nil, episode: nil)
    }

    /// A track's label without the container's noise ("English - Default - SUBRIP").
    public static func trackLabel(_ label: String) -> String {
        label.replacingOccurrences(of: #" - (Default|SUBRIP|SRT|ASS|SSA|WEBVTT|PGSSUB)\b"#, with: "", options: [.regularExpression, .caseInsensitive])
    }

    /// A request's state in a few words, as the Requests pages say it: its
    /// own end first (declined, failed, a test), then where the title is.
    public static func requestStatus(_ card: Card) -> String {
        switch card.requestStatus {
        case "declined": return "Declined"
        case "failed": return "Failed"
        case "dry_run": return "Test only (nothing sent)"
        default: break
        }
        switch card.request {
        case "available": return "Available"
        case "partial": return "Partly here"
        case "processing":
            if let p = card.progress { return "Downloading \(p.percent)%" }
            return "Downloading"
        case "approval": return "Asked a grown-up"
        case "pending": return "Requested · waiting for a release"
        default: return card.inLibrary ? "In your library" : "Requested"
        }
    }

    /// "3 changes made on this phone weren't saved: ..."
    public static func lostChanges(_ n: Int) -> String {
        n == 1
            ? "1 change made on this phone wasn't saved: it was still waiting to reach Movie Night when this phone was signed out."
            : "\(n) changes made on this phone weren't saved: they were still waiting to reach Movie Night when this phone was signed out."
    }
}

/// Sign-in codes, as Jellyfin's Quick Connect: shown and typed as ABCD-2345,
/// 8 letters and digits, any case, with or without the dash.
public enum PairCode {
    public static func format(_ input: String) -> String {
        let c = String(input.uppercased().unicodeScalars.filter { CharacterSet.alphanumerics.contains($0) && $0.isASCII }.map(Character.init).prefix(8))
        return c.count > 4 ? "\(c.prefix(4))-\(c.dropFirst(4))" : c
    }

    public static func complete(_ input: String) -> Bool { format(input).count == 9 }

    /// The website page another device's camera opens from this code's QR
    /// code (the code without its dash keeps the address short).
    public static func linkURL(server: String, code: String) -> String {
        "\(API.normalize(server))/link?code=\(code.replacingOccurrences(of: "-", with: ""))"
    }

    /// A code from what a camera read: a /link?code= address of a Movie
    /// Night (a TV's QR code), a movienight://link?code= link, or the code
    /// itself.
    public static func fromScan(_ text: String) -> String? {
        if let comps = URLComponents(string: text), let code = comps.queryItems?.first(where: { $0.name == "code" })?.value {
            return complete(code) ? format(code) : nil
        }
        // Only a code on its own: any other text (an address) isn't one.
        let bare = text.trimmingCharacters(in: .whitespacesAndNewlines)
        return bare.range(of: #"^[A-Za-z0-9]{4}[- ]?[A-Za-z0-9]{4}$"#, options: .regularExpression) != nil ? format(bare) : nil
    }
}

/// What an Up next card offers, from the card the server sent and, after a
/// tap on Request, the state that request came back with. The website's
/// rules (web/static/js/ui.js landscapeCard): a next episode nobody has yet
/// gets no play button but Request for its season, or how far Sonarr is.
public enum UpNextAction: Equatable, Sendable {
    case play
    case request(season: Int)
    /// A label and no action. `percent` fills the label while downloading.
    case status(symbol: String, label: String, spoken: String?, percent: Int?)

    public static func isWaiting(_ e: UpNextItem) -> Bool {
        !e.playable && e.key != nil && e.season != nil
    }

    /// A kid's profile asks only when its requests wait for a grown-up.
    public static func canRequest(_ profile: Profile?) -> Bool {
        guard let profile else { return true }
        return !profile.kid || profile.requests == "approval"
    }

    public static func of(_ e: UpNextItem, live: TitleState? = nil, profile: Profile?, now: Date = Date()) -> UpNextAction {
        guard isWaiting(e) else { return .play }
        let request = live.map(\.request) ?? e.request
        let progress = live.map(\.progress) ?? e.download
        switch request {
        case "processing", "partial":
            guard let p = progress else { return .status(symbol: "clock", label: "Requested", spoken: nil, percent: nil) }
            let left = Words.until(p.eta, now: now)
            let short = left.isEmpty ? "" : " · " + left.replacingOccurrences(of: " left", with: "")
            return .status(symbol: "arrow.down.circle", label: "\(p.percent)%\(short)",
                           spoken: "Downloading \(p.percent)%" + (left.isEmpty ? "" : " · " + left), percent: p.percent)
        case "pending": return .status(symbol: "clock", label: "Requested", spoken: nil, percent: nil)
        case "available": return .status(symbol: "checkmark", label: "Available", spoken: nil, percent: nil)
        case "approval": return .status(symbol: "clock", label: "Asked a grown-up", spoken: nil, percent: nil)
        case "dry_run": return .status(symbol: "info.circle", label: "Test mode: request not sent", spoken: nil, percent: nil)
        default: break
        }
        if !canRequest(profile) { return .status(symbol: "info.circle", label: "Not in the library", spoken: nil, percent: nil) }
        return .request(season: e.season ?? 1)
    }
}

/// The title page's big button for a title nobody has in a library: how
/// far its request is, or Request.
public enum RequestButton: Equatable, Sendable {
    case play
    case request
    case status(symbol: String, label: String)

    public static func of(_ s: TitleState, profile: Profile?, now: Date = Date()) -> RequestButton {
        if s.inLibrary { return .play }
        switch s.request {
        case "processing", "partial":
            if let p = s.progress {
                let left = Words.until(p.eta, now: now)
                return .status(symbol: "arrow.down.circle", label: "Downloading \(p.percent)%" + (left.isEmpty ? "" : " · " + left))
            }
            return .status(symbol: "clock", label: "Requested · waiting for a download")
        case "pending": return .status(symbol: "clock", label: "Requested · waiting for a release")
        case "available": return .status(symbol: "checkmark", label: "Available")
        case "approval": return .status(symbol: "clock", label: "Asked a grown-up")
        case "dry_run": return .status(symbol: "info.circle", label: "Test mode: request not sent")
        default: break
        }
        if !UpNextAction.canRequest(profile) { return .status(symbol: "info.circle", label: "Not in the library") }
        return .request
    }

    /// Whether the title page keeps asking for the request's state.
    public static func isWaiting(_ s: TitleState) -> Bool {
        ["pending", "processing", "partial", "approval"].contains(s.request ?? "") || (s.request == "available" && !s.inLibrary)
    }
}

/// Where a title page's Resume starts: the last play's position, when it
/// stopped part way (at least 30 s in, short of the last 5 %), and for a
/// show only when it is the episode Play starts (the next one to watch).
public enum ResumeRule {
    public static func of(_ detail: TitleDetail, next: NextEpisode?) -> Resume? {
        guard let r = detail.resume, r.positionS >= 30 else { return nil }
        if let d = r.durationS, d > 0, Double(r.positionS) >= Double(d) * 0.95 { return nil }
        if detail.media == .tv { return r.season == next?.season && r.episode == next?.episode ? r : nil }
        return r
    }
}
