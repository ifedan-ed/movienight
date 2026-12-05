import Foundation
import Observation
import SwiftUI
import UIKit
import MovieNightKit

/// Where the TV app is: no address yet or signed out, asking whether to
/// show "Who's watching?", showing it, or in.
enum TVPhase: Equatable {
    case starting
    case signedOut
    case checkingProfiles
    case picking(closable: Bool)
    case ready
}

/// A short word over the screen ("Added to your watchlist").
struct Toast: Identifiable, Equatable {
    let id = UUID()
    var text: String
    var error: Bool
}

/// The Apple TV app's one shared model: the server's address, the sign-in,
/// the API, "Who's watching?", the toasts and what the player is asked to
/// play. Screens read it from the environment; nothing else holds the token.
///
/// Leaner than the iPhone's AppModel on purpose: a TV stays on the home
/// network, so there is no outbox of changes waiting for a connection (a
/// change either reaches the server or says it didn't), no push
/// notifications and no time zone to report (the phone does that). The
/// sign-in rules, the Keychain and the error reports are the iPhone's own
/// code (ios/Shared/).
@MainActor
@Observable
final class TVModel {
    let api: API
    let images: ImageStore
    /// Each screen's last answer, shown at once on the next start while the
    /// fresh one loads (Loader). In the caches folder: all a TV app may keep.
    let cache: ResponseCache

    private(set) var phase: TVPhase = .starting
    /// The server's address ("https://..."), "" until one is typed.
    private(set) var server: String
    /// The account this TV was last signed in to, kept through a sign-out:
    /// the next sign-in code tells its grown-ups' phones that this TV wants
    /// in (AppPairStartIn.user). Nothing else is kept of it.
    private(set) var lastUser: String
    /// /api/v1/me: the profile in use (a kid's rules) and what the install offers.
    private(set) var me: MeOut?
    /// The tabs and their pages are made again (fresh) after a profile switch.
    private(set) var generation = 0
    /// Bumped when the player closes: the page behind it asks again for
    /// what the play changed (the resume point, a watch recorded at the end).
    private(set) var refreshTick = 0
    /// Why the server signed this TV out, shown once on the sign-in screen.
    var signOutNote: String?
    var toast: Toast?
    var play: PlayRequest?

    init() {
        let caches = FileManager.default.urls(for: .cachesDirectory, in: .userDomainMask)[0]
        #if E2E
        TVModel.applyTestLaunch()
        #endif
        let server = Keychain.get("server") ?? ""
        let token = Keychain.get("token")
        self.server = server
        lastUser = Keychain.get("user") ?? ""
        let config = URLSessionConfiguration.default
        config.timeoutIntervalForRequest = API.timeout
        config.waitsForConnectivity = false
        api = API(server: server, token: token, transport: URLSessionTransport(session: URLSession(configuration: config)))
        images = ImageStore(dir: caches.appendingPathComponent("img", isDirectory: true))
        cache = ResponseCache(dir: caches.appendingPathComponent("api", isDirectory: true))
        api.onSignedOut = { [weak self] reason in
            Task { @MainActor in self?.forget(reason: reason) }
        }
        if token == nil || server.isEmpty {
            phase = .signedOut
        } else {
            phase = .checkingProfiles
            Task { await checkProfiles() }
        }
        if !server.isEmpty { ErrorReporter.shared.resume(server: server) }
    }

    var isSignedIn: Bool { api.token != nil }

    // ------------------------------------------------------------ signing in

    /// The address typed on the first screen (already checked by
    /// ServerAddress.problem). Kept at once, so the code screen and the
    /// next start use it.
    func useServer(_ input: String) {
        let srv = API.normalize(input)
        server = srv
        Keychain.set("server", srv)
        api.configure(server: srv, token: nil)
        // Whether this server takes the app's error reports (and keeps
        // them on for the next start): asked once per address.
        Task {
            let methods = await Auth.methods(api, server: srv)
            ErrorReporter.shared.set(server: srv, on: methods?.errorReports?.app == true)
        }
    }

    func signedIn(_ token: AppToken) {
        Keychain.set("token", token.token)
        Keychain.set("device", token.deviceId.map(String.init))
        if !token.user.isEmpty {
            lastUser = token.user
            Keychain.set("user", token.user)
        }
        api.configure(server: server, token: token.token)
        cache.clear()
        signOutNote = nil
        say("Signed in as \(token.user)")
        phase = .checkingProfiles
        Task { await checkProfiles() }
    }

    /// Signs this TV out on the server too (POST /api/v1/app/sign-out: the
    /// token this call carries), then forgets it. With no answer in a few
    /// seconds it is forgotten here all the same; the server lets it lapse.
    func signOut() async {
        let _: Blank? = try? await withTimeout(seconds: 5) { [api] in
            try await api.post("/api/v1/app/sign-out") as Blank
        }
        forget(reason: nil)
    }

    /// Forgets the token here only (the server already refused it, or the
    /// sign-out above). The address and the account's name stay; the token,
    /// the cached answers and the pictures in memory go.
    func forget(reason: String?) {
        guard api.token != nil || phase != .signedOut else { return }
        api.configure(server: server, token: nil)
        Keychain.remove("token")
        Keychain.remove("device")
        cache.clear()
        images.clearMemory()
        me = nil
        play = nil
        signOutNote = reason
        phase = .signedOut
    }

    // ------------------------------------------------------------ profiles

    /// Once per start and after each sign-in: an account with more than one
    /// profile asks "Who's watching?". With no answer in 4 s (the server is
    /// down) the app carries on as the profile it was on.
    func checkProfiles() async {
        do {
            let p: ProfilesOut = try await api.get("/api/v1/profiles", timeout: 4)
            phase = p.items.count > 1 ? .picking(closable: false) : .ready
        } catch {
            if api.token == nil { return }
            phase = .ready
        }
        if phase == .ready { await loadMe() }
    }

    func openPicker() { phase = .picking(closable: true) }
    func closePicker() { phase = .ready }

    /// Puts this TV on `profile` (its PIN when it has one). A refusal (a
    /// wrong PIN) is thrown in the server's words for the pad to show.
    func select(_ profile: Profile, pin: String) async throws {
        struct PinIn: Encodable { var pin: String }
        let _: Blank = try await api.post("/api/v1/profiles/\(profile.id)/select", PinIn(pin: pin))
        if !profile.active {
            // Everything shown was the other profile's.
            cache.clear()
            me = nil
            generation += 1
        }
        phase = .ready
        await loadMe()
    }

    func loadMe() async {
        if let fresh: MeOut = try? await api.get("/api/v1/me") { me = fresh }
    }

    /// The player closed: the pages ask for their state again, once the
    /// player's last report has had a moment to land.
    func playerClosed() {
        Task {
            try? await Task.sleep(nanoseconds: 1_200_000_000)
            refreshTick += 1
        }
    }

    // ------------------------------------------------------------ words

    func say(_ text: String, error: Bool = false) {
        toast = Toast(text: text, error: error)
    }

    func fail(_ error: Error) {
        say((error as? APIError)?.message ?? error.localizedDescription, error: true)
    }

    /// The kid's rules of the profile in use: may it ask for titles at all.
    var canRequest: Bool { UpNextAction.canRequest(me?.profile) }

    // ------------------------------------------------------------ test builds

    #if E2E
    /// Test builds only (the walkthrough, MovieNightTVUITests): the test
    /// starts the app with MN_E2E_RESET=1 to begin signed out, as a new TV
    /// does, and MN_E2E_SERVER for the address the test would otherwise
    /// type with the remote. The sign-in itself is the real one: the test
    /// enters the code the screen shows, as a phone does. MN_E2E_TOKEN
    /// starts signed in, for the made-up catalogue's static server only.
    private static func applyTestLaunch() {
        let env = ProcessInfo.processInfo.environment
        if env["MN_E2E_RESET"] == "1" {
            for key in ["token", "device", "user", "server"] { Keychain.remove(key) }
        }
        if let s = env["MN_E2E_SERVER"], !s.isEmpty { Keychain.set("server", API.normalize(s)) }
        // The store screenshots' made-up catalogue (mobile/store-demo) is
        // static files with no sign-in: the test hands its token over.
        if let t = env["MN_E2E_TOKEN"], !t.isEmpty { Keychain.set("token", t) }
    }
    #endif
}

/// Runs `work`, giving up (nil) after `seconds`.
func withTimeout<T: Sendable>(seconds: Double, _ work: @escaping @Sendable () async throws -> T) async throws -> T? {
    try await withThrowingTaskGroup(of: T?.self) { group in
        group.addTask { try await work() }
        group.addTask {
            try await Task.sleep(nanoseconds: UInt64(seconds * 1_000_000_000))
            return nil
        }
        let first = try await group.next() ?? nil
        group.cancelAll()
        return first
    }
}
