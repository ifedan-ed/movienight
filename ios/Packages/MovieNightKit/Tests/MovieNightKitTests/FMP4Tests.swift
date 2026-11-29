import XCTest
@testable import MovieNightKit

/// The fixtures are a test clip remuxed exactly as the media service does
/// it (engine/ffargs.go: -copyts -start_at_zero, fMP4, frag_discont), with a
/// keyframe every 5 s: segment 1 (the playlist's 6 s) really starts at 10 s,
/// and segment 10 (60 s), from a second ffmpeg run started there, at 55 s.
final class FMP4Tests: XCTestCase {
    private func fixture(_ name: String) throws -> Data {
        let url = try XCTUnwrap(Bundle.module.url(forResource: name, withExtension: nil, subdirectory: "Fixtures"))
        return try Data(contentsOf: url)
    }

    func testTracksOfInitSegment() throws {
        let tracks = FMP4.tracks(initSegment: try fixture("hls-init.mp4"))
        XCTAssertEqual(tracks.map(\.handler), ["vide", "soun"])
        XCTAssertEqual(tracks.map(\.timescale), [16000, 44100])
    }

    func testSegmentStartsFromTheirHeadOnly() throws {
        let tracks = FMP4.tracks(initSegment: try fixture("hls-init.mp4"))
        let one = try XCTUnwrap(FMP4.videoStart(segment: try fixture("hls-seg1-head.m4s"), tracks: tracks))
        let ten = try XCTUnwrap(FMP4.videoStart(segment: try fixture("hls-seg10-head.m4s"), tracks: tracks))
        // 10 s plus the first frame's composition offset (B-frames).
        XCTAssertEqual(one, 10.0, accuracy: 0.25)
        XCTAssertEqual(ten, 55.0, accuracy: 0.25)
    }

    func testCutShortOrGarbageIsNil() {
        XCTAssertTrue(FMP4.tracks(initSegment: Data([0, 0, 0, 1, 1])).isEmpty)
        XCTAssertNil(FMP4.videoStart(segment: Data(repeating: 7, count: 100), tracks: []))
    }
}
