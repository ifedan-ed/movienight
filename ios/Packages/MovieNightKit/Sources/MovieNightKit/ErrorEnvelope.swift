import Foundation

/// A crash or error report as a Sentry envelope, for POST
/// /api/v1/errors/app: the Movie Night server checks and limits it and
/// forwards it with its own collector's DSN (GlitchTip on example.com).
/// The app holds no collector key; the DSN in the envelope's header is a
/// placeholder the server replaces.
///
/// What goes: the error's type and words, a stack of frames when there is
/// one, the app's version and build, the system's version and the device's
/// model ("iPhone15,2", "AppleTV14,1"). What never goes: who (no user, no profile, no device
/// name), any token, an address's query, anything typed.
public struct ErrorReport: Sendable {
    public struct Frame: Sendable {
        public var function: String
        public var module: String?
        public var address: String?
        public init(function: String, module: String? = nil, address: String? = nil) {
            self.function = function
            self.module = module
            self.address = address
        }
    }

    public var type: String
    public var message: String
    public var fatal: Bool
    public var frames: [Frame]
    /// Where it happened, in the app's words ("decode TitleDetail").
    public var context: String?
    public var date: Date

    public init(type: String, message: String, fatal: Bool, frames: [Frame] = [], context: String? = nil, date: Date = Date()) {
        self.type = type
        self.message = ErrorReport.scrub(message)
        self.fatal = fatal
        self.frames = frames
        self.context = context.map(ErrorReport.scrub)
        self.date = date
    }

    /// Words with no token or query in them: an mn_ token, a Bearer value
    /// and anything after a "?" in an address are cut out.
    public static func scrub(_ s: String) -> String {
        var out = s.replacingOccurrences(of: #"mn_[A-Za-z0-9_-]{8,}"#, with: "mn_<token>", options: .regularExpression)
        out = out.replacingOccurrences(of: #"(?i)bearer\s+[A-Za-z0-9._-]+"#, with: "Bearer <token>", options: .regularExpression)
        out = out.replacingOccurrences(of: #"(https?://[^\s?#]+)[?#][^\s]*"#, with: "$1", options: .regularExpression)
        return String(out.prefix(2000))
    }

    /// The envelope's bytes: a header line, an item header, the event.
    /// `os` and `app` tell the iPhone app's reports from the Apple TV
    /// app's ("tvOS", "tvos-native") in the collector, which groups and
    /// filters by them.
    public func envelope(server: String, release: String, osVersion: String, model: String,
                         os: String = "iOS", app: String = "ios-native") -> Data {
        let host = URL(string: server)?.host ?? "localhost"
        let scheme = URL(string: server)?.scheme ?? "https"
        let id = UUID().uuidString.replacingOccurrences(of: "-", with: "").lowercased()
        let iso = ISO8601DateFormatter().string(from: date)
        var exception: [String: Any] = ["type": type, "value": message]
        if !frames.isEmpty {
            // Sentry lists frames oldest first.
            exception["stacktrace"] = ["frames": frames.reversed().map { f -> [String: Any] in
                var d: [String: Any] = ["function": f.function, "in_app": f.module == "MovieNight" || f.module == "MovieNightKit"]
                if let m = f.module { d["package"] = m }
                if let a = f.address { d["instruction_addr"] = a }
                return d
            }]
        }
        var event: [String: Any] = [
            "event_id": id,
            "timestamp": iso,
            "platform": "cocoa",
            "level": fatal ? "fatal" : "error",
            "release": release,
            "exception": ["values": [exception]],
            "tags": ["os": os, "os_version": osVersion, "device_model": model, "app": app],
            "contexts": ["os": ["name": os, "version": osVersion], "device": ["model": model]],
        ]
        if let context { event["transaction"] = context }
        let body = (try? JSONSerialization.data(withJSONObject: event)) ?? Data("{}".utf8)
        let header: [String: Any] = ["event_id": id, "sent_at": iso, "dsn": "\(scheme)://public@\(host)/0"]
        var out = (try? JSONSerialization.data(withJSONObject: header)) ?? Data("{}".utf8)
        out.append(0x0A)
        out.append(Data(#"{"type":"event","length":\#(body.count)}"#.utf8))
        out.append(0x0A)
        out.append(body)
        out.append(0x0A)
        return out
    }
}
