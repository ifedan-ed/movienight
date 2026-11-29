import SwiftUI
import UIKit
import MovieNightKit

@main
struct MovieNightApp: App {
    @UIApplicationDelegateAdaptor(AppDelegate.self) private var delegate
    @State private var model = AppModel()

    var body: some Scene {
        WindowGroup {
            RootView()
                .environment(model)
                .onAppear { delegate.model = model }
        }
    }
}

/// The app delegate: which way the screen may turn (portrait for the app,
/// landscape for the player), and the notifications' device token.
final class AppDelegate: NSObject, UIApplicationDelegate {
    weak var model: AppModel?
    /// Set by the player while it shows.
    static var orientations: UIInterfaceOrientationMask = .portrait

    func application(_ application: UIApplication, didFinishLaunchingWithOptions launchOptions: [UIApplication.LaunchOptionsKey: Any]? = nil) -> Bool {
        ErrorReporter.shared.install()
        PushRegistrar.shared.install()
        return true
    }

    func application(_ application: UIApplication, supportedInterfaceOrientationsFor window: UIWindow?) -> UIInterfaceOrientationMask {
        // An iPad turns any way, as iPad apps do.
        UIDevice.current.userInterfaceIdiom == .pad ? .all : AppDelegate.orientations
    }

    func application(_ application: UIApplication, didRegisterForRemoteNotificationsWithDeviceToken deviceToken: Data) {
        PushRegistrar.shared.gotToken(deviceToken)
    }

    func application(_ application: UIApplication, didFailToRegisterForRemoteNotificationsWithError error: Error) {
        PushRegistrar.shared.failed(error)
    }
}
