import CoreImage
import UIKit
import XCTest
import MovieNightKit
@testable import MovieNightTV

/// What the Apple TV app adds over the shared package, on an Apple TV
/// simulator: the sign-in QR code, the pictures it ships, and the sign-in
/// name this TV shows under the account's devices. The screens' rules
/// (the address, the PIN pad, the player's menus) are the package's and
/// tested there (MovieNightKitTests, run by this scheme too).
final class TVAppTests: XCTestCase {
    /// The QR code reads back as the /link address it was made from.
    func testTheSignInQRCodeCarriesTheLinkAddress() throws {
        let link = PairCode.linkURL(server: "https://movienight.example.com", code: "ABCD-2345")
        XCTAssertEqual(link, "https://movienight.example.com/link?code=ABCD2345")
        let image = try XCTUnwrap(QRCode.image(link))
        XCTAssertEqual(image.size.width, image.size.height)
        // At least a version 3 code (29 modules) for an address this long.
        XCTAssertGreaterThanOrEqual(image.size.width, 29)
        let detector = try XCTUnwrap(CIDetector(ofType: CIDetectorTypeQRCode, context: nil, options: [CIDetectorAccuracy: CIDetectorAccuracyHigh]))
        // Scaled up with a quiet zone, as a phone's camera sees it on screen.
        let size = CGSize(width: 600, height: 600)
        let framed = UIGraphicsImageRenderer(size: size).image { ctx in
            UIColor.white.setFill()
            ctx.fill(CGRect(origin: .zero, size: size))
            ctx.cgContext.interpolationQuality = .none
            image.draw(in: CGRect(x: 60, y: 60, width: 480, height: 480))
        }
        let found = detector.features(in: try XCTUnwrap(CIImage(image: framed))).compactMap { ($0 as? CIQRCodeFeature)?.messageString }
        XCTAssertEqual(found, [link])
    }

    /// The pictures the screens name are in the app.
    func testThePicturesTheScreensNameAreThere() {
        XCTAssertNotNil(UIImage(named: "SignInIcon"))
        XCTAssertNotNil(UIColor(named: "AccentColor"))
    }

    /// The name under the account's signed-in devices says it is a TV.
    func testTheDeviceNameSaysAppleTV() {
        XCTAssertEqual(Auth.deviceName, "Movie Night on Apple TV")
    }
}
