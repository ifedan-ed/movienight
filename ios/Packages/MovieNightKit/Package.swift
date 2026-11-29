// swift-tools-version:5.9
//
// The code the iPhone app shares with an Apple TV (tvOS) app to come:
//
// - MovieNightKit: the API's models and client, the sign-in rules, the
//   outbox and cache, the subtitle parsers and timing rules, fMP4 times,
//   the words and numbers the player shows. Foundation only (no UIKit,
//   SwiftUI or AVFoundation), so its tests run on a Mac, in the app's test
//   target on EAS, and on Linux in a Swift container on the server, where
//   the app itself can't be built (ios/README.md, "Testing").
// - MovieNightPlayback: the player's engine (PlayerModel: the watch API,
//   AVPlayer, exact seeks, the app's own subtitle lines, reports, the lock
//   screen's controls) and the codec caps. AVFoundation and UIKit, which
//   iOS and tvOS both have; no SwiftUI, so each app draws its own controls
//   on the same engine (a remote's panel on a TV, touch on a phone).
//
// An Apple TV target adds this package as the iPhone target does
// (project.yml) and brings its own screens.
import PackageDescription

var products: [Product] = [.library(name: "MovieNightKit", targets: ["MovieNightKit"])]
var targets: [Target] = [
    .target(name: "MovieNightKit"),
    .testTarget(name: "MovieNightKitTests", dependencies: ["MovieNightKit"], resources: [.copy("Fixtures")]),
]
#if !os(Linux)
// AVFoundation: Apple platforms only (the Linux test run builds the Kit alone).
products.append(.library(name: "MovieNightPlayback", targets: ["MovieNightPlayback"]))
targets.append(.target(name: "MovieNightPlayback", dependencies: ["MovieNightKit"]))
#endif

let package = Package(
    name: "MovieNightKit",
    platforms: [.iOS(.v17), .tvOS(.v17), .macOS(.v14)],
    products: products,
    targets: targets
)
