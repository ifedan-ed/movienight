import Foundation
import Network
import Observation
import SwiftUI
import UIKit
import MovieNightKit

/// Where the app is: signed out, asking whether to show "Who's watching?",
/// showing it, or in.
enum Phase: Equatable {
    case starting
    case signedOut
    case checkingProfiles
    case picking(closable: Bool)
    case ready
}

/// A short word at the bottom of the screen ("Added to your watchlist").
struct Toast: Identifiable, Equatable {
    let id = UUID()
    var text: String
    var error: Bool
}

/// The app's one shared model: the sign-in, the API, the outbox and cache,
/// "Who's watching?", the toasts and what the player is asked to play.
/// Screens read it from the environment; nothing else holds the token.
@MainActor
@Observable
final class AppModel {
    static let defaultServer = "https://movienight.example.com"

    let api: API
    let outbox: Outbox
    let cache: ResponseCache
    let titles = TitleStates()
    let images: ImageStore

    private(set) var phase: Phase = .starting
    private(set) var server: String
    private(set) var deviceId: Int?
    /// Why the server signed this phone out, or changes lost with it, shown
    /// once on the sign-in screen.
    var signOutNote: String?
    var toast: Toast?
    var play: PlayRequest?
    /// Changes made here that the server doesn't have yet.
    private(set) var waiting = 0
    private(set) var online = true
    /// A link opened from outside (movienight://title/movie/1), for the tabs.
    var pendingLink: DeepLink?
    /// The tabs and their pages are made again (fresh) after a profile switch.
    private(set) var generation = 0
    /// /api/v1/me, kept for the screens that need the profile (kid's rules)
    /// and the install's limits.
    private(set) var me: MeOut?

    private let monitor = NWPathMonitor()
    private var refreshTimer: Timer?

    init() {
        let caches = FileManager.default.urls(for: .cachesDirectory, in: .userDomainMask)[0]
        let support = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask)[0]
        let server = Keychain.get("server") ?? AppModel.defaultServer
        let token = Keychain.get("token")
        self.server = server
        deviceId = Keychain.get("device").flatMap(Int.init)
        let config = URLSessionConfiguration.default
        config.timeoutIntervalForRequest = API.timeout
        config.waitsForConnectivity = false
        let api = API(server: server, token: token, transport: URLSessionTransport(session: URLSession(configuration: config)))
        self.api = api
        cache = ResponseCache(dir: caches.appendingPathComponent("api", isDirectory: true))
        images = ImageStore(dir: caches.appendingPathComponent("img", isDirectory: true))
        let onlineFlag = OnlineFlag()
        outbox = Outbox(api: api, file: support.appendingPathComponent("outbox.json"), isOnline: { onlineFlag.value })
        self.onlineFlag = onlineFlag

        api.onSignedOut = { [weak self] reason in
            Task { @MainActor in self?.forget(reason: reason) }
        }
        let box = outbox
        Task { [weak self] in await box.setHandlers(
            refused: { [weak self] text in Task { @MainActor in self?.say(text, error: true) } },
            synced: { [weak self] in Task { @MainActor in self?.refreshTick += 1 } },
            count: { [weak self] n in Task { @MainActor in self?.waiting = n } }
        ) }

        monitor.pathUpdateHandler = { [weak self] path in
            let now = path.status == .satisfied
            onlineFlag.value = now
            Task { @MainActor in self?.setOnline(now) }
        }
        monitor.start(queue: DispatchQueue(label: "net"))

        if token == nil {
            // Left from someone signed out before (the app closed mid sign-out).
            Task {
                let lost = await outbox.clear()
                if lost > 0 { self.signOutNote = Words.lostChanges(lost) }
            }
            phase = .signedOut
        } else {
            phase = .checkingProfiles
            Task { await checkProfiles() }
        }
        ErrorReporter.shared.resume(server: server)
        PushRegistrar.shared.attach(self)
    }

    private let onlineFlag: OnlineFlag

    /// Bumped to make the screens on show fetch again (back online, back to
    /// the front, every minute, after the outbox emptied).
    private(set) var refreshTick = 0

    var isSignedIn: Bool { api.token != nil }

    // ------------------------------------------------------------ signing in

    func signedIn(server: String, token: AppToken) {
        let srv = API.normalize(server)
        Keychain.set("server", srv)
        Keychain.set("token", token.token)
        Keychain.set("device", token.deviceId.map(String.init))
        self.server = srv
        deviceId = token.deviceId
        api.configure(server: srv, token: token.token)
        cache.clear()
        titles.clear()
        say("Signed in as \(token.user)")
        phase = .checkingProfiles
        Task { await checkProfiles() }
        PushRegistrar.shared.signedIn(model: self)
    }

    /// Signs this phone out on the server too (POST /api/v1/app/sign-out:
    /// the token this call carries, on any profile, a kid's included), then
    /// forgets the token. Offline, it is forgotten here all the same; the
    /// server lets it lapse.
    func signOut() async {
        await PushRegistrar.shared.signingOut(api: api)
        let _: Blank? = try? await api.post("/api/v1/app/sign-out")
        forget(reason: nil)
    }

    /// Forgets the token here only: used when the server already refused
    /// it. Nothing of the person stays for whoever signs in next: not the
    /// token, the changes waiting to go, the cache or the title states.
    /// Changes still waiting are lost with it, and the sign-in screen says
    /// how many (never without a word).
    func forget(reason: String?) {
        guard api.token != nil || phase != .signedOut else { return }
        api.configure(server: server, token: nil)
        Keychain.remove("token")
        Keychain.remove("device")
        deviceId = nil
        cache.clear()
        titles.clear()
        images.clearMemory()
        me = nil
        play = nil
        PlayerPrefs.clear()
        signOutNote = reason
        phase = .signedOut
        Task {
            let lost = await outbox.clear()
            if lost > 0 { signOutNote = [signOutNote, Words.lostChanges(lost)].compactMap { $0 }.joined(separator: " ") }
        }
    }

    // ------------------------------------------------------------ profiles

    /// Once per start and after each sign-in: an account with more than one
    /// profile asks "Who's watching?". With no answer in 4 s (offline) the
    /// app carries on as the profile it was on.
    func checkProfiles() async {
        do {
            let p: ProfilesOut = try await api.get("/api/v1/profiles", timeout: 4)
            phase = p.items.count > 1 ? .picking(closable: false) : .ready
        } catch {
            if api.token == nil { return }
            phase = .ready
        }
        if phase == .ready { await afterReady() }
    }

    func openPicker() { phase = .picking(closable: true) }
    func closePicker() { phase = .ready }

    /// Puts this device on `profile`. Changes made as the profile in use go
    /// first: sent after the switch they would land on the new profile
    /// (the server reads the profile from the device's sign-in).
    func select(_ profile: Profile, pin: String) async throws {
        if !profile.active {
            await outbox.flush()
            let n = await outbox.waiting
            if n > 0 {
                throw APIError(409, n == 1 ? "1 change hasn't reached Movie Night yet. Try again when this phone is online."
                    : "\(n) changes haven't reached Movie Night yet. Try again when this phone is online.")
            }
        }
        struct PinIn: Encodable { var pin: String }
        let _: Blank = try await api.post("/api/v1/profiles/\(profile.id)/select", PinIn(pin: pin))
        if !profile.active {
            // Everything kept was the other profile's.
            cache.clear()
            titles.clear()
            PlayerPrefs.clear()
            me = nil
            generation += 1
        }
        phase = .ready
        await afterReady()
    }

    /// In: /me for the profile's rules, the phone's time zone, push.
    private func afterReady() async {
        await loadMe()
        await reportTimeZone()
        PushRegistrar.shared.signedIn(model: self)
        startRefreshing()
        if let link = pendingLink, case .play = link { open(link) }
    }

    func loadMe() async {
        if let fresh: MeOut = try? await api.get("/api/v1/me") { me = fresh }
    }

    /// This person's days (history, "this year", digests) follow the
    /// phone's time zone, unless they picked one in Profile.
    private func reportTimeZone() async {
        guard let me, me.timeZoneMode != "manual" else { return }
        let zone = TimeZone.current.identifier
        guard zone != me.timeZone else { return }
        struct ZoneIn: Encodable { var timeZone: String }
        if (try? await api.put("/api/v1/me/time-zone", ZoneIn(timeZone: zone)) as Blank) != nil {
            await loadMe()
            refreshTick += 1
        }
    }

    // ------------------------------------------------------------ staying in step

    private func setOnline(_ now: Bool) {
        let back = now && !online
        online = now
        if back { resync() }
    }

    /// What's waiting goes first, then what's on screen is fetched again.
    func resync() {
        guard online, isSignedIn else { return }
        Task {
            await outbox.flush()
            refreshTick += 1
        }
    }

    private func startRefreshing() {
        refreshTimer?.invalidate()
        refreshTimer = Timer.scheduledTimer(withTimeInterval: 60, repeats: true) { [weak self] _ in
            Task { @MainActor in
                guard let self, UIApplication.shared.applicationState == .active, self.play == nil else { return }
                self.resync()
            }
        }
    }

    // ------------------------------------------------------------ changes

    /// Sends a change through the outbox (kept on the phone until the server has it).
    func send<B: Encodable & Sendable>(_ method: String, _ path: String, _ body: B, key: String? = nil) {
        Task { await outbox.send(method, path, body, key: key) }
    }

    func send(_ method: String, _ path: String) {
        Task { await outbox.send(method, path) }
    }

    func say(_ text: String, error: Bool = false) {
        toast = Toast(text: text, error: error)
        if error { UINotificationFeedbackGenerator().notificationOccurred(.error) }
    }

    func fail(_ error: Error) {
        say((error as? APIError)?.message ?? error.localizedDescription, error: true)
    }

    // ------------------------------------------------------------ links

    func open(_ link: DeepLink) {
        if case let .play(media, id, season, episode) = link {
            guard phase == .ready else { pendingLink = link; return }
            pendingLink = nil
            play = PlayRequest(media: media, tmdbId: id, season: season, episode: episode)
            return
        }
        pendingLink = link
    }

    #if E2E
    /// Test builds only: movienight://e2e-signin?token=&server= signs in as
    /// the walkthrough's account without a sign-in screen.
    func e2eSignIn(token: String, server: String?) {
        signedIn(server: server ?? self.server, token: AppToken(token: token, user: "test", deviceId: nil, knownDevice: nil))
    }
    #endif
}

/// Whether the phone is online, readable from the outbox's actor.
final class OnlineFlag: @unchecked Sendable {
    private let lock = NSLock()
    private var _value = true
    var value: Bool {
        get { lock.withLock { _value } }
        set { lock.withLock { _value = newValue } }
    }
}

/// A person's own state of titles, changed by taps anywhere in the app
/// (a watchlist tap on a title page shows on its poster in a row at once).
/// A tap's state wins over what a cached answer said, until the next fresh
/// answer replaces it.
@MainActor
@Observable
final class TitleStates {
    private var states: [String: TitleState] = [:]

    func state(_ key: String, fallback: TitleState? = nil) -> TitleState {
        states[key] ?? fallback ?? TitleState()
    }

    func set(_ key: String, _ change: (inout TitleState) -> Void, base: TitleState? = nil) {
        var s = states[key] ?? base ?? TitleState()
        change(&s)
        states[key] = s
    }

    /// A request's answer or status: only its own fields (the rest of the
    /// answer is empty, not "off").
    func setRequest(_ key: String, _ r: TitleState, base: TitleState?) {
        set(key, { s in
            s.inLibrary = r.inLibrary
            s.request = r.request
            s.progress = r.progress
            s.requestedAt = r.requestedAt
        }, base: base)
    }

    /// A fresh answer from the server: it is the truth now.
    func remember(_ key: String, _ s: TitleState) { states[key] = s }

    func clear() { states = [:] }
}

extension Card {
    /// The state a card carries, for the badges until a tap changes it.
    var titleState: TitleState {
        var s = TitleState()
        s.inLibrary = inLibrary
        s.watchlist = watchlist
        s.favorite = favorite
        s.watched = watched
        s.rating = rating
        s.request = request
        s.progress = progress
        return s
    }
}
