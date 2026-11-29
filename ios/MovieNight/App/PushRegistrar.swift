import Foundation
import UIKit
import UserNotifications
import MovieNightKit

/// Notifications, sent by the Movie Night server straight to Apple (APNs,
/// server/internal/push), never through a push service in between:
///
/// - ready: a request arrived (opens the title);
/// - asked: a kid asked for a title, with Request it and Say no on the
///   notification itself (POST /api/v1/approvals/{id});
/// - episodes: a new episode of a show being watched (opens it);
/// - tv: a TV wants to sign in to the account, with Sign it in (enters the
///   TV's code, POST /api/v1/me/devices/pair; opening the notification
///   instead shows Sign in a TV with the code filled in).
///
/// Once signed in, the app asks for permission once, then registers the
/// token Apple gives it with the server (PUT /api/v1/me/push), under this
/// phone's sign-in: signing the phone out removes it with the sign-in. What
/// each profile is told is set in Profile → Notifications.
@MainActor
final class PushRegistrar: NSObject, UNUserNotificationCenterDelegate {
    static let shared = PushRegistrar()
    private weak var model: AppModel?
    private var token: String?

    // The buttons on a notification, by its category.
    private enum Action {
        static let approve = "MN_APPROVE"
        static let decline = "MN_DECLINE"
        static let signInTV = "MN_SIGN_IN_TV"
    }

    /// The app's model, as soon as it exists: a tap on a notification can
    /// start the app, before any screen.
    func attach(_ model: AppModel) { self.model = model }

    /// At launch: the buttons and the delegate (taps on notifications).
    func install() {
        let center = UNUserNotificationCenter.current()
        center.delegate = self
        center.setNotificationCategories([
            UNNotificationCategory(identifier: "MN_APPROVAL", actions: [
                UNNotificationAction(identifier: Action.approve, title: "Request it", options: [.authenticationRequired]),
                UNNotificationAction(identifier: Action.decline, title: "Say no", options: [.destructive, .authenticationRequired]),
            ], intentIdentifiers: []),
            UNNotificationCategory(identifier: "MN_TV", actions: [
                UNNotificationAction(identifier: Action.signInTV, title: "Sign it in", options: [.authenticationRequired]),
            ], intentIdentifiers: []),
        ])
    }

    /// Signed in, on a profile: permission (asked once), then the token.
    func signedIn(model: AppModel) {
        self.model = model
        Task {
            let center = UNUserNotificationCenter.current()
            var status = await center.notificationSettings().authorizationStatus
            if status == .notDetermined {
                _ = try? await center.requestAuthorization(options: [.alert, .sound, .badge])
                status = await center.notificationSettings().authorizationStatus
            }
            guard status == .authorized || status == .provisional || status == .ephemeral else { return }
            UIApplication.shared.registerForRemoteNotifications()
            if let token { await register(token) }
        }
    }

    /// Signing out: this phone's token goes (the server would drop it with
    /// the sign-in anyway; this says so at once).
    func signingOut(api: API) async {
        try? await api.delete("/api/v1/me/push")
    }

    nonisolated func gotToken(_ data: Data) {
        let hex = data.map { String(format: "%02x", $0) }.joined()
        Task { @MainActor in
            self.token = hex
            await self.register(hex)
        }
    }

    nonisolated func failed(_ error: Error) {
        // A simulator, or no network at launch: nothing to register; the
        // next start tries again.
    }

    private func register(_ hex: String) async {
        guard let model, model.isSignedIn else { return }
        struct In: Encodable { var token: String; var platform: String; var sandbox: Bool }
        #if DEBUG
        let sandbox = true // a development build's token is for Apple's sandbox
        #else
        let sandbox = false
        #endif
        let _: Blank? = try? await model.api.put("/api/v1/me/push", In(token: hex, platform: "ios", sandbox: sandbox))
    }

    // ------------------------------------------------------------ taps

    /// A notification while the app is open: shown as a banner all the same.
    nonisolated func userNotificationCenter(_ center: UNUserNotificationCenter, willPresent notification: UNNotification) async -> UNNotificationPresentationOptions {
        [.banner, .sound, .list]
    }

    /// A tap on a notification or one of its buttons.
    nonisolated func userNotificationCenter(_ center: UNUserNotificationCenter, didReceive response: UNNotificationResponse) async {
        let info = response.notification.request.content.userInfo
        let action = response.actionIdentifier
        let link = info["link"] as? String
        let approval = (info["approval_id"] as? NSNumber)?.intValue
        let code = info["code"] as? String
        await MainActor.run { self.handle(action: action, link: link, approval: approval, code: code) }
    }

    private func handle(action: String, link: String?, approval: Int?, code: String?) {
        guard let model else { return }
        switch action {
        case Action.approve, Action.decline:
            guard let approval else { return }
            struct In: Encodable { var approve: Bool }
            Task {
                do {
                    let _: Blank = try await model.api.post("/api/v1/approvals/\(approval)", In(approve: action == Action.approve))
                    model.say(action == Action.approve ? "Requested" : "Declined")
                } catch { model.fail(error) }
            }
        case Action.signInTV:
            guard let code else { return }
            struct In: Encodable { var code: String }
            Task {
                do {
                    let r: PairConfirm = try await model.api.post("/api/v1/me/devices/pair", In(code: code))
                    model.say("Signed in \(r.device)")
                } catch { model.fail(error) }
            }
        default:
            if let link, let url = URL(string: link), let target = DeepLink(url: url) { model.open(target) }
        }
    }
}
