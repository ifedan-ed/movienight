import AVFoundation
import CoreVideo
import XCTest

/// How AVPlayer places the media service's HLS on its timeline, measured.
///
/// The stream is a test clip remuxed exactly as the media service remuxes
/// (engine/ffargs.go), with a keyframe every 5 s, so its segments start
/// seconds away from the playlist's 6-second grid, and segments 10 and up
/// come from a second ffmpeg run (as after a seek far ahead), overlapping
/// segment 9. Every frame carries its own number as 16 black or white
/// squares along the top, so the frame on screen tells its time on the
/// file's clock (number / 25). Each step prints the player's time beside
/// the frame's own time: their difference is what the subtitles would be
/// off by if they followed the player's time as it is.
///
/// Measured on EAS (2026-11-29, iOS simulator): AVPlayer places every
/// segment by its own timestamps (tfdt), not by the playlist, so its time
/// is the file's own time within a frame, after every seek, forwards and
/// back, across the second run's overlapping segments. Unlike Media3 and
/// hls.js, nothing has to be corrected; this test keeps it so. The stream
/// is made by ios/scripts/clock-test-stream.sh; without it (offline) the
/// test is skipped.
final class HLSClockTests: XCTestCase {
    static let url = URL(string: "https://movienight.example.com/store-demo/hlstest/index.m3u8")!

    func testPlayerTimeAgainstTheFramesOwnTime() async throws {
        let item = AVPlayerItem(url: Self.url)
        let output = AVPlayerItemVideoOutput(pixelBufferAttributes: [kCVPixelBufferPixelFormatTypeKey as String: kCVPixelFormatType_32BGRA])
        item.add(output)
        let player = AVPlayer(playerItem: item)
        player.isMuted = true
        player.automaticallyWaitsToMinimizeStalling = true

        if (try? await URLSession.shared.data(from: Self.url))?.1 == nil { throw XCTSkip("the test stream isn't reachable") }
        let deadline = Date().addingTimeInterval(40)
        while item.status != .readyToPlay && Date() < deadline {
            if item.status == .failed { XCTFail("failed: \(String(describing: item.error))"); return }
            try await Task.sleep(nanoseconds: 200_000_000)
        }
        print("MN-HLS ready status=\(item.status.rawValue) duration=\(item.duration.seconds)")
        player.play()
        try await Task.sleep(nanoseconds: 3_000_000_000)
        player.pause()
        try await Task.sleep(nanoseconds: 500_000_000)
        measure("start+3s", player, output)

        for target in [31.0, 95.0, 20.0, 61.0, 7.0, 130.0, 44.0] {
            player.pause()
            let done = await player.seek(to: CMTime(seconds: target, preferredTimescale: 600), toleranceBefore: .zero, toleranceAfter: .zero)
            try await Task.sleep(nanoseconds: 1_500_000_000)
            measure("seek \(target) done=\(done)", player, output)
            player.play()
            try await Task.sleep(nanoseconds: 3_000_000_000)
            player.pause()
            try await Task.sleep(nanoseconds: 500_000_000)
            measure("seek \(target) +3s", player, output)
        }
        if let log = item.accessLog() {
            for e in log.events { print("MN-HLS access uri=\(e.uri ?? "-") seg=\(e.numberOfMediaRequests)") }
        }
    }

    private func measure(_ label: String, _ player: AVPlayer, _ output: AVPlayerItemVideoOutput) {
        let t = player.currentTime()
        var shown = CMTime.invalid
        guard let pb = output.copyPixelBuffer(forItemTime: t, itemTimeForDisplay: &shown) else {
            print("MN-HLS \(label): player=\(fmt(t.seconds)) no frame")
            return
        }
        let n = Self.frameNumber(pb)
        let file = Double(n) / 25
        print("MN-HLS \(label): player=\(fmt(t.seconds)) shownItemTime=\(fmt(shown.seconds)) frame=\(n) fileTime=\(fmt(file)) diff(file-player)=\(fmt(file - t.seconds))")
        // Within two frames at 25 fps: the picture on screen is the frame
        // at the player's time (the output hands the one just shown).
        XCTAssertLessThan(abs(file - t.seconds), 0.085, label)
    }

    private func fmt(_ v: Double) -> String { String(format: "%.3f", v) }

    /// The frame's number from its 16 squares (40 px each across a 640-px
    /// wide picture, scaled to the buffer's width), least significant first.
    static func frameNumber(_ pb: CVPixelBuffer) -> Int {
        CVPixelBufferLockBaseAddress(pb, .readOnly)
        defer { CVPixelBufferUnlockBaseAddress(pb, .readOnly) }
        guard let base = CVPixelBufferGetBaseAddress(pb) else { return -1 }
        let width = CVPixelBufferGetWidth(pb), height = CVPixelBufferGetHeight(pb)
        let row = CVPixelBufferGetBytesPerRow(pb)
        let p = base.assumingMemoryBound(to: UInt8.self)
        let y = Int(Double(height) * 20 / 360)
        var n = 0
        for bit in 0..<16 {
            let x = Int(Double(width) * (Double(bit) * 40 + 20) / 640)
            let o = y * row + x * 4
            let lum = (Int(p[o]) + Int(p[o + 1]) + Int(p[o + 2])) / 3
            if lum > 190 { n |= 1 << bit }
        }
        return n
    }
}
