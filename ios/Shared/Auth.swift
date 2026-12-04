#if os(iOS)
import AuthenticationServices
import CryptoKit
#endif
import Foundation
import UIKit
import MovieNightKit

/// Signing in: three ways to the same device token (mn_app_...). Shared
/// by the iPhone app and the Apple TV app (ios/Shared/); a TV has no
/// browser, so it signs in by code or password only.
///
/// - The browser: Movie Night's own page (/app/connect, behind the site's
///   sign-in, so OIDC or the password page) opens in a private sign-in
///   sheet; the person confirms, the page hands back a one-time code on
///   movienight://auth, and the app swaps it for its own token, proving with
///   a PKCE verifier that it is the app that asked.
/// - A username and password typed in the app (POST /api/v1/auth/password),
///   where the install has PASSWORD_SIGNIN on (GET /api/v1/auth/methods).
/// - A code, as a TV signs in: the phone shows a code and its QR code,
///   someone signed in enters or scans it elsewhere (the website's /link, or
///   another phone's Sign in a TV), and the phone is in.
enum Auth {
    /// The name this phone or TV shows under the account's signed-in
    /// devices: "Movie Night on iPhone", "Movie Night on Apple TV".
    static var deviceName: String {
        // The system gives apps only the model's name ("iPhone", "Apple
        // TV"), never the person's own name for the device.
        "Movie Night on \(UIDevice.current.model)"
    }

    /// What the server at `server` offers, or nil when it can't be told (no
    /// answer, not a Movie Night): the screen then offers the browser
    /// sign-in, which every version has.
    static func methods(_ api: API, server: String) async -> SignInMethods? {
        try? await api.open("GET", server: server, "/api/v1/auth/methods", Optional<Blank>.none)
    }

    // ------------------------------------------------------------ password

    /// Where this phone keeps a server's known-device card: one per server
    /// (a card only means something to the server that signed it).
    private static func cardKey(_ server: String) -> String {
        let host = server.replacingOccurrences(of: #"^https?://"#, with: "", options: .regularExpression)
        return "known_device." + host.replacingOccurrences(of: #"[^A-Za-z0-9._-]"#, with: "_", options: .regularExpression)
    }

    /// The password sign-in. Each refusal is the server's own sentence (a
    /// wrong pair, "Too many tries. Wait 5 minutes.", password sign-in off).
    /// The card the last password sign-in returned goes with it: with it,
    /// the owner's wrong passwords on this phone count apart from a
    /// stranger's, so someone guessing elsewhere can't shut this phone out.
    static func password(_ api: API, server: String, username: String, password: String) async throws -> AppToken {
        struct In: Encodable { var username, password, device: String; var knownDevice: String? }
        let token: AppToken = try await api.open("POST", server: server, "/api/v1/auth/password",
                                                 In(username: username, password: password, device: deviceName, knownDevice: Keychain.get(cardKey(server))))
        if let card = token.knownDevice { Keychain.set(cardKey(server), card) }
        return token
    }

    #if os(iOS)
    // ------------------------------------------------------------ browser

    /// The browser sign-in, in a private sheet (no cookies shared with
    /// Safari: signing out of the app really signs out, and the next sign-in
    /// can be someone else). nil when the person closed the sheet.
    @MainActor
    static func browser(_ api: API, server: String, anchor: ASPresentationAnchor) async throws -> AppToken? {
        let verifier = base64url(Data((0..<48).map { _ in UInt8.random(in: 0...255) }))
        let challenge = base64url(Data(SHA256.hash(data: Data(verifier.utf8))))
        let redirect = "movienight://auth"
        var comps = URLComponents(string: API.normalize(server) + "/app/connect")
        comps?.queryItems = [
            URLQueryItem(name: "challenge", value: challenge),
            URLQueryItem(name: "redirect", value: redirect),
            URLQueryItem(name: "device", value: deviceName),
        ]
        guard let url = comps?.url else { throw APIError(400, "That address doesn't look right") }
        let back: URL? = try await withCheckedThrowingContinuation { cont in
            let session = ASWebAuthenticationSession(url: url, callbackURLScheme: "movienight") { url, error in
                current = nil
                if let e = error as? ASWebAuthenticationSessionError, e.code == .canceledLogin { cont.resume(returning: nil); return }
                if let error { cont.resume(throwing: error); return }
                cont.resume(returning: url)
            }
            session.prefersEphemeralWebBrowserSession = true
            let provider = AnchorProvider(anchor: anchor)
            session.presentationContextProvider = provider
            // Kept alive until it ends (nothing else holds the session).
            current = (session, provider)
            if !session.start() { cont.resume(throwing: APIError(0, "The sign-in page didn't open")) }
        }
        guard let back else { return nil }
        let items = URLComponents(url: back, resolvingAgainstBaseURL: false)?.queryItems ?? []
        guard let code = items.first(where: { $0.name == "code" })?.value, !code.isEmpty else {
            if items.first(where: { $0.name == "error" })?.value == "cancelled" { return nil }
            throw APIError(400, "Sign-in didn't finish. Try again.")
        }
        struct In: Encodable { var code, verifier: String }
        return try await api.open("POST", server: server, "/api/v1/app/token", In(code: code, verifier: verifier))
    }

    nonisolated(unsafe) private static var current: (ASWebAuthenticationSession, AnchorProvider)?

    private static func base64url(_ data: Data) -> String {
        data.base64EncodedString().replacingOccurrences(of: "+", with: "-").replacingOccurrences(of: "/", with: "_")
            .replacingOccurrences(of: "=", with: "")
    }
    #endif

    // ------------------------------------------------------------ code

    struct DeviceIn: Encodable { var device: String }
    struct PollIn: Encodable { var poll: String }

    /// A code to show (5 minutes, one use) and the secret this phone polls with.
    static func startCode(_ api: API, server: String) async throws -> PairStart {
        try await api.open("POST", server: server, "/api/v1/app/pair", DeviceIn(device: deviceName))
    }

    /// nil while nobody has entered the code; the token once someone has.
    /// A code that ran out or was used throws 410: a new one is asked for.
    static func pollCode(_ api: API, server: String, poll: String) async throws -> AppToken? {
        let got: PairPoll = try await api.open("POST", server: server, "/api/v1/app/pair/poll", PollIn(poll: poll))
        guard got.status == "ok", let token = got.token else { return nil }
        return AppToken(token: token, user: got.user ?? "", deviceId: got.deviceId, knownDevice: nil)
    }
}

#if os(iOS)
/// Where the sign-in sheet shows (the app's window).
final class AnchorProvider: NSObject, ASWebAuthenticationPresentationContextProviding {
    let anchor: ASPresentationAnchor
    init(anchor: ASPresentationAnchor) { self.anchor = anchor }
    func presentationAnchor(for session: ASWebAuthenticationSession) -> ASPresentationAnchor { anchor }
}

extension UIApplication {
    /// The app's key window, for sheets UIKit presents (sign-in, AirPlay).
    var presentingWindow: UIWindow? {
        connectedScenes.compactMap { $0 as? UIWindowScene }.flatMap(\.windows).first { $0.isKeyWindow }
            ?? connectedScenes.compactMap { $0 as? UIWindowScene }.flatMap(\.windows).first
    }
}
#endif
