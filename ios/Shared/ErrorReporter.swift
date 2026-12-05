import Foundation
#if os(iOS)
import MetricKit
#endif
import UIKit
import MovieNightKit

/// Crash and error reports, sent to the Movie Night server the phone talks
/// to (POST /api/v1/errors/app), never straight to a collector: the server
/// checks them, limits them and forwards them to GlitchTip with its own key
/// (ERROR_REPORTS_APP_DSN). Off until that server says it takes them
/// (GET /api/v1/auth/methods → error_reports.app), and on at once at the
/// next start for the server that took them last time.
///
/// What is caught:
/// - crashes, from iOS itself: MetricKit hands the app the crash's
///   diagnostic (the signal, the exception, the call stack) at the next
///   launch, so nothing in the crashing process has to work;
/// - an Objective-C exception that ends the app, kept on disk at once and
///   sent at the next launch;
/// - errors the app chooses to report (an answer from the server that
///   couldn't be read).
/// Never a person, a token, an address's query or anything typed
/// (ErrorReport.scrub).
///
/// Shared by the iPhone app and the Apple TV app (ios/Shared/). tvOS has no
/// MetricKit, so a TV reports the Objective-C exceptions that end it and
/// the errors the app chooses to report; a crash from a signal (a Swift
/// fatal error) is not seen there.
final class ErrorReporter: NSObject, @unchecked Sendable {
    static let shared = ErrorReporter()

    private let lock = NSLock()
    private var server: String?
    private let remembered = "errorReports.server"
    private var pendingFile: URL {
        // A TV app may write only to its caches (tvOS keeps no other
        // files); a report lost when tvOS clears them is a small loss.
        #if os(tvOS)
        let dir = FileManager.default.urls(for: .cachesDirectory, in: .userDomainMask)[0]
        #else
        let dir = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask)[0]
        #endif
        try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        return dir.appendingPathComponent("pending-crash.json")
    }

    /// Which app the report is from, in the collector's words.
    #if os(tvOS)
    private let platform = (release: "movienight-tvos", os: "tvOS", app: "tvos-native")
    #else
    private let platform = (release: "movienight-ios", os: "iOS", app: "ios-native")
    #endif

    private var release: String {
        let v = Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? "0"
        let b = Bundle.main.object(forInfoDictionaryKey: "CFBundleVersion") as? String ?? "0"
        return "\(platform.release)@\(v)+\(b)"
    }

    private var osVersion: String {
        let v = ProcessInfo.processInfo.operatingSystemVersion
        return "\(v.majorVersion).\(v.minorVersion).\(v.patchVersion)"
    }

    private var model: String {
        var info = utsname()
        uname(&info)
        return withUnsafeBytes(of: &info.machine) { raw in
            String(decoding: raw.prefix { $0 != 0 }, as: UTF8.self)
        }
    }

    /// At launch: the crash handler and MetricKit.
    func install() {
        #if DEBUG
        return // development builds show errors in Xcode; nothing goes out
        #else
        NSSetUncaughtExceptionHandler { e in
            ErrorReporter.shared.keep(ErrorReport(type: e.name.rawValue, message: e.reason ?? "", fatal: true,
                                                  frames: e.callStackSymbols.prefix(60).map { ErrorReport.Frame(function: $0) }))
        }
        #if os(iOS)
        MXMetricManager.shared.add(self)
        #endif
        #endif
    }

    /// The server's answer for an address: reports on or off for it.
    func set(server: String, on: Bool) {
        lock.withLock { self.server = on ? server : nil }
        if on { UserDefaults.standard.set(server, forKey: remembered) } else { UserDefaults.standard.removeObject(forKey: remembered) }
        if on { sendPending() }
    }

    /// At start: on at once when they were on for this same server last time.
    func resume(server: String) {
        if UserDefaults.standard.string(forKey: remembered) == server {
            lock.withLock { self.server = server }
            sendPending()
        }
    }

    /// A non-fatal error worth knowing about.
    func capture(_ error: Error, context: String) {
        send(ErrorReport(type: String(describing: type(of: error)), message: String(describing: error), fatal: false, context: context))
    }

    // ------------------------------------------------------------ sending

    private func keep(_ r: ErrorReport) {
        let d: [String: Any] = ["type": r.type, "message": r.message, "frames": r.frames.map(\.function)]
        if let data = try? JSONSerialization.data(withJSONObject: d) { try? data.write(to: pendingFile, options: .atomic) }
    }

    private func sendPending() {
        guard let data = try? Data(contentsOf: pendingFile),
              let d = try? JSONSerialization.jsonObject(with: data) as? [String: Any] else { return }
        try? FileManager.default.removeItem(at: pendingFile)
        send(ErrorReport(type: d["type"] as? String ?? "Exception", message: d["message"] as? String ?? "", fatal: true,
                         frames: (d["frames"] as? [String] ?? []).map { ErrorReport.Frame(function: $0) }))
    }

    private func send(_ r: ErrorReport) {
        guard let server = lock.withLock({ self.server }), let url = URL(string: server + "/api/v1/errors/app") else { return }
        var req = URLRequest(url: url, timeoutInterval: 20)
        req.httpMethod = "POST"
        req.setValue("application/x-sentry-envelope", forHTTPHeaderField: "Content-Type")
        // Every /api write must carry it (the server's CSRF guard).
        req.setValue("movienight", forHTTPHeaderField: "X-Requested-With")
        req.httpBody = r.envelope(server: server, release: release, osVersion: osVersion, model: model, os: platform.os, app: platform.app)
        URLSession.shared.dataTask(with: req).resume()
    }
}

#if os(iOS)
extension ErrorReporter: MXMetricManagerSubscriber {
    // MetricKit: crash diagnostics from the run before, delivered once.
    func didReceive(_ payloads: [MXDiagnosticPayload]) {
        for p in payloads {
            for c in p.crashDiagnostics ?? [] {
                let type = c.exceptionType.map { "EXC \($0)" } ?? c.signal.map { "Signal \($0)" } ?? "Crash"
                var message = c.terminationReason ?? ""
                if let reason = c.exceptionReason { message = "\(reason.exceptionName): \(reason.composedMessage)" }
                send(ErrorReport(type: type, message: message, fatal: true, frames: Self.frames(c.callStackTree)))
            }
        }
    }

    /// The crashed thread's frames from MetricKit's call stack tree (its
    /// JSON: callStacks → threadAttributed → callStackRootFrames → subFrames).
    static func frames(_ tree: MXCallStackTree) -> [ErrorReport.Frame] {
        guard let obj = try? JSONSerialization.jsonObject(with: tree.jsonRepresentation()) as? [String: Any],
              let stacks = obj["callStacks"] as? [[String: Any]] else { return [] }
        let stack = stacks.first { ($0["threadAttributed"] as? Bool) == true } ?? stacks.first
        var out: [ErrorReport.Frame] = []
        var level = (stack?["callStackRootFrames"] as? [[String: Any]])?.first
        while let f = level, out.count < 80 {
            let module = f["binaryName"] as? String
            let address = (f["address"] as? NSNumber).map { String(format: "0x%llx", $0.uint64Value) }
            let offset = (f["offsetIntoBinaryTextSegment"] as? NSNumber).map { "+\($0)" } ?? ""
            out.append(ErrorReport.Frame(function: (module ?? "?") + offset, module: module, address: address))
            level = (f["subFrames"] as? [[String: Any]])?.first
        }
        return out
    }
}
#endif
