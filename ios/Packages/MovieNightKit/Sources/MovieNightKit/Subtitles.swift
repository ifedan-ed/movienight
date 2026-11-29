import Foundation

// Text subtitles, drawn by the app itself rather than by AVPlayer.
//
// Why: the lines must follow the player's position on the file's own clock
// (HLSClock.swift), with a delay the person sets by tenths of a second, and
// stay right through pauses, seeks and a fresh stream from the same second.
// AVPlayer's own subtitle rendering knows only WebVTT inside HLS, has no
// delay, and can't show a subtitle found online while the film plays on.
// So the file is fetched and parsed once (WebVTT, SubRip or ASS), and the
// lines on screen are chosen from the position on every tick (CueIndex).

/// A piece of a line with its look.
public struct CueRun: Hashable, Sendable {
    public var text: String
    public var italic: Bool
    public var bold: Bool
    public init(_ text: String, italic: Bool = false, bold: Bool = false) {
        self.text = text
        self.italic = italic
        self.bold = bold
    }
}

/// One subtitle line: from `start` to `end` seconds on the file's clock.
public struct Cue: Hashable, Sendable {
    public var start: Double
    public var end: Double
    /// The text as runs; "\n" inside a run breaks the line.
    public var runs: [CueRun]
    /// Drawn at the top of the picture (ASS \an8, a WebVTT line at the top),
    /// usually signs or a second speaker.
    public var top: Bool

    public init(start: Double, end: Double, runs: [CueRun], top: Bool = false) {
        self.start = start
        self.end = end
        self.runs = runs
        self.top = top
    }

    public var plainText: String { runs.map(\.text).joined() }
}

public enum SubtitleFormat: Sendable { case webVTT, subRip, ass }

public enum SubtitleParser {
    /// Parses a file, its format told by its contents (the server sends
    /// WebVTT for converted tracks, ASS as it is, and online subtitles in
    /// whatever their site had): a WebVTT header, an ASS section, else SubRip.
    public static func parse(_ data: Data) -> [Cue] {
        let text = decodeText(data)
        let cues: [Cue]
        switch format(of: text) {
        case .webVTT: cues = parseWebVTT(text)
        case .ass: cues = parseASS(text)
        case .subRip: cues = parseSubRip(text)
        }
        return cues.filter { $0.end > $0.start && !$0.plainText.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty }
            .sorted { $0.start < $1.start }
    }

    public static func format(of text: String) -> SubtitleFormat {
        let head = text.prefix(4096)
        if head.hasPrefix("WEBVTT") { return .webVTT }
        if head.contains("[Script Info]") || head.contains("[Events]") || head.contains("[V4+ Styles]") { return .ass }
        return .subRip
    }

    /// UTF-8 (with or without its byte-order mark), else Windows-1252,
    /// which older SubRip files from subtitle sites often are.
    public static func decodeText(_ data: Data) -> String {
        var bytes = data
        if bytes.starts(with: [0xEF, 0xBB, 0xBF]) { bytes = bytes.dropFirst(3) }
        if bytes.starts(with: [0xFF, 0xFE]) || bytes.starts(with: [0xFE, 0xFF]) {
            if let s = String(data: data, encoding: .utf16) { return normalizeNewlines(s) }
        }
        if let s = String(data: bytes, encoding: .utf8) { return normalizeNewlines(s) }
        if let s = String(data: bytes, encoding: .windowsCP1252) { return normalizeNewlines(s) }
        return normalizeNewlines(String(decoding: bytes, as: UTF8.self))
    }

    private static func normalizeNewlines(_ s: String) -> String {
        s.replacingOccurrences(of: "\r\n", with: "\n").replacingOccurrences(of: "\r", with: "\n")
    }

    // ------------------------------------------------------------ times

    /// "01:02:03.456", "02:03.456", "01:02:03,456" (SubRip) or "1:02:03.45"
    /// (ASS, hundredths) in seconds.
    public static func time(_ raw: Substring) -> Double? {
        let s = raw.trimmingCharacters(in: .whitespaces).replacingOccurrences(of: ",", with: ".")
        let parts = s.split(separator: ":")
        guard parts.count == 2 || parts.count == 3 else { return nil }
        var total = 0.0
        for p in parts {
            guard let v = Double(p) else { return nil }
            total = total * 60 + v
        }
        return total
    }

    // ------------------------------------------------------------ WebVTT

    public static func parseWebVTT(_ text: String) -> [Cue] {
        var out: [Cue] = []
        for block in text.components(separatedBy: "\n\n") {
            let lines = block.split(separator: "\n", omittingEmptySubsequences: false).map(String.init)
            guard let ti = lines.firstIndex(where: { $0.contains("-->") }) else { continue }
            let first = lines[0]
            if first.hasPrefix("NOTE") || first.hasPrefix("STYLE") || first.hasPrefix("REGION") { continue }
            let timing = lines[ti]
            let halves = timing.components(separatedBy: "-->")
            guard halves.count == 2 else { continue }
            let endAndSettings = halves[1].trimmingCharacters(in: .whitespaces).split(separator: " ", maxSplits: 1)
            guard let start = time(Substring(halves[0])), let endRaw = endAndSettings.first, let end = time(endRaw) else { continue }
            let settings = endAndSettings.count > 1 ? String(endAndSettings[1]) : ""
            let body = lines[(ti + 1)...].joined(separator: "\n")
            out.append(Cue(start: start, end: end, runs: markupRuns(body), top: vttIsTop(settings)))
        }
        return out
    }

    /// A WebVTT line setting at the top ("line:0", "line:10%").
    private static func vttIsTop(_ settings: String) -> Bool {
        for s in settings.split(separator: " ") where s.hasPrefix("line:") {
            let v = s.dropFirst(5).split(separator: ",").first ?? ""
            if v.hasSuffix("%"), let p = Double(v.dropLast()) { return p < 40 }
            if let n = Int(v) { return n >= 0 && n < 4 }
        }
        return false
    }

    // ------------------------------------------------------------ SubRip

    public static func parseSubRip(_ text: String) -> [Cue] {
        var out: [Cue] = []
        for block in text.components(separatedBy: "\n\n") {
            let lines = block.split(separator: "\n", omittingEmptySubsequences: true).map(String.init)
            guard let ti = lines.firstIndex(where: { $0.contains("-->") }) else { continue }
            let halves = lines[ti].components(separatedBy: "-->")
            guard halves.count == 2, let start = time(Substring(halves[0])),
                  let end = time(halves[1].trimmingCharacters(in: .whitespaces).split(separator: " ").first ?? "") else { continue }
            var body = lines[(ti + 1)...].joined(separator: "\n")
            // SubRip files from subtitle sites often carry ASS's position tag.
            let top = body.contains("{\\an8}") || body.contains("{\\an7}") || body.contains("{\\an9}")
            body = body.replacingOccurrences(of: #"\{\\[^}]*\}"#, with: "", options: .regularExpression)
            out.append(Cue(start: start, end: end, runs: markupRuns(body), top: top))
        }
        return out
    }

    /// WebVTT and SubRip markup: <i>, <b> (and <u>, <font>, <c.x>, <v Name>,
    /// inline timestamps, which are dropped), and HTML entities.
    public static func markupRuns(_ body: String) -> [CueRun] {
        var runs: [CueRun] = []
        var italic = 0, bold = 0
        var text = ""
        func flush() {
            if !text.isEmpty { runs.append(CueRun(entities(text), italic: italic > 0, bold: bold > 0)); text = "" }
        }
        var i = body.startIndex
        while i < body.endIndex {
            let c = body[i]
            if c == "<", let close = body[i...].firstIndex(of: ">") {
                let tag = body[body.index(after: i)..<close].lowercased()
                switch tag {
                case "i": flush(); italic += 1
                case "/i": flush(); italic = max(0, italic - 1)
                case "b": flush(); bold += 1
                case "/b": flush(); bold = max(0, bold - 1)
                default: break // <u>, <font ...>, <c.x>, <v Name>, <00:01.000>: no look of their own here
                }
                i = body.index(after: close)
                continue
            }
            text.append(c)
            i = body.index(after: i)
        }
        flush()
        return mergeRuns(runs)
    }

    private static func entities(_ s: String) -> String {
        guard s.contains("&") else { return s }
        return s.replacingOccurrences(of: "&lt;", with: "<").replacingOccurrences(of: "&gt;", with: ">")
            .replacingOccurrences(of: "&nbsp;", with: "\u{00A0}").replacingOccurrences(of: "&quot;", with: "\"")
            .replacingOccurrences(of: "&#39;", with: "'").replacingOccurrences(of: "&amp;", with: "&")
    }

    private static func mergeRuns(_ runs: [CueRun]) -> [CueRun] {
        var out: [CueRun] = []
        for r in runs {
            if var last = out.last, last.italic == r.italic, last.bold == r.bold {
                last.text += r.text
                out[out.count - 1] = last
            } else {
                out.append(r)
            }
        }
        return out
    }

    // ------------------------------------------------------------ ASS

    /// Advanced SubStation Alpha: the Dialogue lines of [Events], read by
    /// their Format line; the style's italic, bold and alignment, and the
    /// line's own {\i1}, {\b1} and {\anN} overrides. Drawings ({\p1}) and
    /// the rest of ASS's typesetting (fonts, colours, positions, motion) are
    /// left out: the lines read as ordinary subtitles.
    public static func parseASS(_ text: String) -> [Cue] {
        struct Style { var italic = false, bold = false, top = false }
        var styles: [String: Style] = [:]
        var styleFormat: [String] = []
        var eventFormat: [String] = []
        var section = ""
        var out: [Cue] = []

        for raw in text.split(separator: "\n", omittingEmptySubsequences: true) {
            let line = raw.trimmingCharacters(in: .whitespaces)
            if line.hasPrefix("[") { section = line.lowercased(); continue }
            if section.contains("styles") {
                if line.hasPrefix("Format:") {
                    styleFormat = fields(line.dropFirst(7), count: Int.max)
                } else if line.hasPrefix("Style:"), !styleFormat.isEmpty {
                    let f = fields(line.dropFirst(6), count: styleFormat.count)
                    var s = Style()
                    func value(_ name: String) -> String? {
                        styleFormat.firstIndex(where: { $0.caseInsensitiveCompare(name) == .orderedSame }).flatMap { $0 < f.count ? f[$0] : nil }
                    }
                    s.italic = (value("Italic").flatMap(Int.init) ?? 0) != 0
                    s.bold = (value("Bold").flatMap(Int.init) ?? 0) != 0
                    s.top = [7, 8, 9].contains(value("Alignment").flatMap(Int.init) ?? 2)
                    if let name = value("Name") { styles[name] = s }
                }
            } else if section.contains("events") {
                if line.hasPrefix("Format:") {
                    eventFormat = fields(line.dropFirst(7), count: Int.max)
                } else if line.hasPrefix("Dialogue:") {
                    let format = eventFormat.isEmpty
                        ? ["Layer", "Start", "End", "Style", "Name", "MarginL", "MarginR", "MarginV", "Effect", "Text"] : eventFormat
                    let f = fields(line.dropFirst(9), count: format.count)
                    func value(_ name: String) -> String? {
                        format.firstIndex(where: { $0.caseInsensitiveCompare(name) == .orderedSame }).flatMap { $0 < f.count ? f[$0] : nil }
                    }
                    guard let s = value("Start").flatMap({ time(Substring($0)) }), let e = value("End").flatMap({ time(Substring($0)) }),
                          let body = value("Text") else { continue }
                    let style = styles[value("Style") ?? ""] ?? Style()
                    let (runs, top, drawing) = assRuns(body, style: (style.italic, style.bold, style.top))
                    if drawing { continue }
                    out.append(Cue(start: s, end: e, runs: runs, top: top))
                }
            }
        }
        // ASS often repeats a line in several layers (an outline, a shadow):
        // the same text at the same time shows once.
        var seen = Set<String>()
        return out.filter { seen.insert("\($0.start)|\($0.end)|\($0.plainText)").inserted }
    }

    /// Splits "a, b, c" into `count` fields, the last taking the rest (an
    /// ASS line's text has commas of its own).
    private static func fields(_ s: Substring, count: Int) -> [String] {
        var out: [String] = []
        var rest = s[...]
        while out.count < count - 1, let comma = rest.firstIndex(of: ",") {
            out.append(rest[..<comma].trimmingCharacters(in: .whitespaces))
            rest = rest[rest.index(after: comma)...]
        }
        out.append(count == Int.max ? rest.trimmingCharacters(in: .whitespaces) : String(rest.drop(while: { $0 == " " })))
        return out.filter { count != Int.max || !$0.isEmpty }
    }

    /// One ASS line's text as runs: override blocks change the look, \N and
    /// \n break the line, \h is a hard space. Returns whether it is drawn at
    /// the top, and whether nothing but drawing is left (skipped).
    static func assRuns(_ body: String, style: (Bool, Bool, Bool)) -> ([CueRun], Bool, Bool) {
        var italic = style.0, bold = style.1, top = style.2, drawing = false
        var runs: [CueRun] = []
        var text = ""
        func flush() { if !text.isEmpty { runs.append(CueRun(text, italic: italic, bold: bold)); text = "" } }
        var i = body.startIndex
        while i < body.endIndex {
            let c = body[i]
            if c == "{", let close = body[i...].firstIndex(of: "}") {
                let block = body[body.index(after: i)..<close]
                for tag in block.split(separator: "\\") {
                    if tag == "i1" { flush(); italic = true } else if tag == "i0" { flush(); italic = false }
                    else if tag == "b1" || (tag.hasPrefix("b") && (Int(tag.dropFirst()) ?? 0) >= 600) { flush(); bold = true }
                    else if tag == "b0" { flush(); bold = false }
                    else if tag.hasPrefix("an"), let n = Int(tag.dropFirst(2)) { top = n >= 7 }
                    else if tag.hasPrefix("p"), let n = Int(tag.dropFirst()) { drawing = n > 0 }
                    else if tag == "r" { flush(); italic = style.0; bold = style.1 }
                }
                i = body.index(after: close)
                continue
            }
            if c == "\\", body.index(after: i) < body.endIndex {
                let n = body[body.index(after: i)]
                if n == "N" || n == "n" { text.append("\n"); i = body.index(i, offsetBy: 2); continue }
                if n == "h" { text.append("\u{00A0}"); i = body.index(i, offsetBy: 2); continue }
            }
            // A drawing's commands ({\p1}m 0 0 l ...) are shapes, not words.
            if !drawing { text.append(c) }
            i = body.index(after: i)
        }
        flush()
        return (mergeRuns(runs), top, runs.isEmpty)
    }
}

/// Which lines are on screen at a moment, from their start and end times
/// (sorted by start). WebVTT and SubRip lines rarely overlap; ASS lines can,
/// so from the latest line that started, earlier ones are checked too, up
/// to `maxOverlap` back (lines last seconds, so a handful covers any real
/// file). A binary search: this runs 25 times a second.
public struct CueIndex: Sendable {
    public let cues: [Cue]
    private let starts: [Double]
    private let maxOverlap: Int

    public init(_ cues: [Cue], maxOverlap: Int = 12) {
        self.cues = cues.sorted { $0.start < $1.start }
        starts = self.cues.map(\.start)
        self.maxOverlap = maxOverlap
    }

    /// The lines showing at `position` (the file's clock) with `delay`
    /// seconds (positive shows the lines later), in file order.
    public func active(at position: Double, delay: Double = 0) -> [Cue] {
        let t = position - delay
        var lo = 0, hi = starts.count
        while lo < hi {
            let mid = (lo + hi) / 2
            if starts[mid] <= t { lo = mid + 1 } else { hi = mid }
        }
        var i = lo - 1
        var out: [Cue] = []
        var walked = 0
        while i >= 0 && walked < maxOverlap {
            if t < cues[i].end { out.insert(cues[i], at: 0) }
            i -= 1
            walked += 1
        }
        return out
    }
}
