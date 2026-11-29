import AVFoundation
import XCTest

/// Exact seeks on a real stream of the media service: where AVPlayer lands
/// after a zero-tolerance seek, against where it was asked to go. The
/// stream's address (a play's ticket, valid 6 hours) comes from
/// LIVE_HLS_URL (TEST_RUNNER_LIVE_HLS_URL for xcodebuild); without it the
/// test is skipped. HLSClockTests shows that AVPlayer's time is the file's
/// own time; this one shows whether a seek lands where it was asked to
/// when the playlist's six-second grid and the real segments disagree by
/// many seconds (a remux's first run drifts by about 4 s a segment).
final class HLSLiveSeekTests: XCTestCase {
    func testSeeksLandWhereAsked() async throws {
        guard let raw = ProcessInfo.processInfo.environment["LIVE_HLS_URL"], let url = URL(string: raw), !raw.isEmpty else {
            throw XCTSkip("LIVE_HLS_URL is not set")
        }
        let item = AVPlayerItem(url: url)
        let player = AVPlayer(playerItem: item)
        player.isMuted = true
        let deadline = Date().addingTimeInterval(90)
        while item.status != .readyToPlay && Date() < deadline {
            if item.status == .failed { XCTFail("failed: \(String(describing: item.error))"); return }
            try await Task.sleep(nanoseconds: 200_000_000)
        }
        print("MN-LIVE ready duration=\(item.duration.seconds)")
        var worst = 0.0
        for target in [30.0, 100.0, 615.0, 1210.0, 1213.0, 3001.5, 5000.0, 4990.0, 20.0, 7000.0] {
            player.pause()
            let done = await player.seek(to: CMTime(seconds: target, preferredTimescale: 600), toleranceBefore: .zero, toleranceAfter: .zero)
            let landed = player.currentTime().seconds
            player.play()
            try await Task.sleep(nanoseconds: 4_000_000_000)
            let played = player.currentTime().seconds
            player.pause()
            worst = max(worst, abs(landed - target))
            print(String(format: "MN-LIVE seek %.1f done=%@ landed=%.3f off=%+.3f after4s=%.3f", target, done ? "yes" : "no", landed, landed - target, played))
        }
        print(String(format: "MN-LIVE worst %.3f", worst))
        XCTAssertLessThan(worst, 0.1)
    }
}
