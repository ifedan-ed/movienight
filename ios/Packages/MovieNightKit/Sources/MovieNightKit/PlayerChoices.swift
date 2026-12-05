import Foundation

/// One line of a player menu: what it says, what it adds in smaller words,
/// whether it is the one in use, and the value picking it hands back.
///
/// The Apple TV app draws these as the system player's own menus (a
/// UIMenu in the transport bar); the rules for what is listed, in which
/// order and under which words live here, as plain values, so they are
/// tested on Linux like the rest of the package and stay the same on every
/// screen that lists them.
public struct MenuChoice<Value: Hashable & Sendable>: Hashable, Sendable, Identifiable {
    /// Stable across rebuilds of the menu ("off", "t3", "o12", "a1", "x1.25").
    public var id: String
    public var label: String
    public var detail: String?
    public var value: Value
    public var selected: Bool

    public init(id: String, label: String, detail: String? = nil, value: Value, selected: Bool) {
        self.id = id
        self.label = label
        self.detail = detail
        self.value = value
        self.selected = selected
    }
}

public enum PlayerChoices {
    /// Subtitles: Off, then the file's tracks in the server's order, then
    /// the ones found online (oldest first, as the server lists them). A
    /// track is named by its language where it has one ("English"), else by
    /// its label without the container's noise; the detail says what makes
    /// two English tracks different (Forced, HI, burnt in, a separate file,
    /// where an online one came from).
    public static func subtitles(_ w: WatchOut, online: [OnlineSubtitle], current: SubChoice?) -> [MenuChoice<SubChoice?>] {
        var out = [MenuChoice<SubChoice?>(id: "off", label: "Off", value: nil, selected: current == nil)]
        for t in w.subtitles {
            let detail = [t.forced ? "Forced" : nil, t.hearingImpaired ? "HI" : nil,
                          t.url == nil ? "Burnt in" : nil, t.external ? "File" : nil].compactMap { $0 }
            out.append(MenuChoice(id: "t\(t.index)", label: trackName(language: t.language, label: t.label),
                                  detail: detail.isEmpty ? nil : detail.joined(separator: " · "),
                                  value: .track(t.index), selected: current == .track(t.index)))
        }
        for o in online {
            let detail = [sourceName(o.source), o.hearingImpaired ? "HI" : nil].compactMap { $0 }
            out.append(MenuChoice(id: "o\(o.id)", label: Words.language(o.language) ?? o.label,
                                  detail: detail.isEmpty ? nil : detail.joined(separator: " · "),
                                  value: .online(o.id), selected: current == .online(o.id)))
        }
        return out
    }

    /// The sound tracks, by language, with the format beside it ("Dolby
    /// Digital 5.1"). Nothing to choose from one track: an empty list.
    public static func audio(_ w: WatchOut, current: Int?) -> [MenuChoice<Int>] {
        guard w.audio.count > 1 else { return [] }
        // With no index from the server the first track is the one playing.
        let playing = current ?? w.audio.first?.index
        return w.audio.map { t in
            let detail = [Words.audioCodecName(t.codec), Words.channels(t.channels)].compactMap { $0 }.joined(separator: " ")
            return MenuChoice(id: "a\(t.index)", label: trackName(language: t.language, label: t.label),
                              detail: detail.isEmpty ? nil : detail, value: t.index, selected: t.index == playing)
        }
    }

    /// The speeds, "Normal" for 1×.
    public static func speeds(_ speeds: [Float], current: Float) -> [MenuChoice<Float>] {
        speeds.map { x in
            MenuChoice(id: "x\(x)", label: x == 1 ? "Normal" : "\(speedText(x))×", value: x, selected: x == current)
        }
    }

    /// The chapters with their start, the one the position is in ticked.
    /// An unnamed chapter is "Chapter 3".
    public static func chapters(_ w: WatchOut, position: Double) -> [MenuChoice<Double>] {
        let current = w.chapters.lastIndex { $0.startS <= position }
        return w.chapters.enumerated().map { i, c in
            MenuChoice(id: "c\(i)", label: c.name.isEmpty ? "Chapter \(i + 1)" : c.name, detail: Words.clock(c.startS),
                       value: c.startS, selected: i == current)
        }
    }

    /// The Up next card's line: "S2 E1 · in 8 s", the seconds rounded up so
    /// it never says "in 0 s" while the episode still plays.
    public static func upNextLine(_ n: WatchNext, left: Double) -> String {
        let s = max(0, Int(left.rounded(.up)))
        return "S\(n.season) E\(n.episode) · in \(s) s"
    }

    /// The name of the skip button for a skip mark the position is in, or
    /// nil for marks with no button (credits: the Up next card is there).
    public static func skipLabel(_ kind: String) -> String? {
        switch kind {
        case "intro": return "Skip Intro"
        case "recap": return "Skip Recap"
        case "preview": return "Skip Preview"
        default: return nil
        }
    }

    /// "Ends at 21:47": the clock when the rest plays at this speed, in
    /// the TV's time zone and 24-hour or 12-hour as the locale says.
    public static func endsAt(position: Double, duration: Double, speed: Float, now: Date = Date(),
                              locale: Locale = .current, timeZone: TimeZone = .current) -> String? {
        guard duration > 0, position.isFinite, speed > 0 else { return nil }
        let left = max(0, duration - position) / Double(speed)
        let f = DateFormatter()
        f.locale = locale
        f.timeZone = timeZone
        f.setLocalizedDateFormatFromTemplate("jmm")
        return "Ends at " + f.string(from: now.addingTimeInterval(left))
    }

    /// A subtitle site as it names itself ("opensubtitles" is OpenSubtitles);
    /// one this app doesn't know keeps the server's word.
    public static func sourceName(_ source: String) -> String? {
        switch source.lowercased() {
        case "": return nil
        case "opensubtitles": return "OpenSubtitles"
        case "subdl": return "SubDL"
        case "gestdown": return "Gestdown"
        case "podnapisi": return "Podnapisi"
        case "subsource": return "SubSource"
        default: return source
        }
    }

    private static func trackName(language: String?, label: String) -> String {
        Words.language(language) ?? Words.trackLabel(label)
    }

    /// 1.25 → "1.25", 2 → "2", 0.75 → "0.75" (no trailing zeros).
    private static func speedText(_ x: Float) -> String {
        var s = String(format: "%.2f", x)
        while s.hasSuffix("0") { s.removeLast() }
        if s.hasSuffix(".") { s.removeLast() }
        return s
    }
}
