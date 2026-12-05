import SwiftUI
import MovieNightKit

/// The Apple TV app: the same Movie Night account, rows and player as the
/// iPhone app, with screens made for the Siri Remote and the TV's focus.
/// It is the tvOS side of the same App Store app (bundle id
/// com.example.movienight on both), so one purchase covers the iPhone and
/// the TV. ios/README.md, "Apple TV", has the layout and how it is built.
@main
struct MovieNightTVApp: App {
    @State private var model: TVModel

    init() {
        // The crash handler first, so a crash while the model starts is kept.
        ErrorReporter.shared.install()
        _model = State(initialValue: TVModel())
    }

    var body: some Scene {
        WindowGroup {
            TVRoot()
                .environment(model)
                // A TV app is dark, as the TV's own apps are: pictures and
                // films look their best on black.
                .preferredColorScheme(.dark)
        }
    }
}
