import XCTest
@testable import MovieNightKit

final class WordsTests: XCTestCase {
    func testWhatARequestAskedFor() {
        XCTAssertNil(Words.askedFor(seasons: [], episodes: []))
        XCTAssertEqual(Words.askedFor(seasons: [2], episodes: []), "Season 2")
        XCTAssertEqual(Words.askedFor(seasons: [3, 2], episodes: []), "Seasons 2, 3")
        XCTAssertEqual(Words.askedFor(seasons: [], episodes: [.init(season: 1, episode: 4), .init(season: 1, episode: 3)]), "S1 E3, E4")
        XCTAssertEqual(Words.askedFor(seasons: [2], episodes: [.init(season: 3, episode: 1), .init(season: 1, episode: 3)]),
                       "Season 2 · S1 E3 · S3 E1")
    }

    func testTitleCounts() {
        XCTAssertEqual(Words.titles(0), "0 titles")
        XCTAssertEqual(Words.titles(1), "1 title")
        XCTAssertEqual(Words.titles(1001), "1001 titles")
    }

    func testClockAndRuntime() {
        XCTAssertEqual(Words.clock(0), "0:00")
        XCTAssertEqual(Words.clock(125.9), "2:05")
        XCTAssertEqual(Words.clock(3723), "1:02:03")
        XCTAssertEqual(Words.clock(.nan), "0:00")
        XCTAssertEqual(Words.runtime(54), "54 min")
        XCTAssertEqual(Words.runtime(120), "2 h")
        XCTAssertEqual(Words.runtime(124), "2 h 4 min")
        XCTAssertNil(Words.runtime(0))
        XCTAssertEqual(Words.signedSeconds(0.3), "+0.3 s")
        XCTAssertEqual(Words.signedSeconds(-1.25), "\u{2212}1.2 s")
        XCTAssertEqual(Words.signedSeconds(0), "0.0 s")
    }

    func testBadgesAndTitleLines() {
        XCTAssertEqual(Words.resolutionBadge(width: 1920, height: 800), "1080p")
        XCTAssertEqual(Words.resolutionBadge(width: 3840, height: 1600), "4K")
        XCTAssertEqual(Words.channels(6), "5.1")
        XCTAssertEqual(Words.audioCodecName("eac3"), "Dolby Digital+")
        XCTAssertEqual(Words.titleLines("Show · S01E02 · Pilot · Part 2"), Words.TitleLines(title: "Show", code: "S01E02", episode: "Pilot · Part 2"))
        XCTAssertEqual(Words.titleLines("The Martian").title, "The Martian")
        XCTAssertEqual(Words.trackLabel("English - Default - SUBRIP"), "English")
    }

    func testUntil() {
        let now = Date(timeIntervalSince1970: 1_000_000)
        let f = ISO8601DateFormatter()
        XCTAssertEqual(Words.until(f.string(from: now.addingTimeInterval(30)), now: now), "almost done")
        XCTAssertEqual(Words.until(f.string(from: now.addingTimeInterval(25 * 60)), now: now), "25 min left")
        XCTAssertEqual(Words.until(f.string(from: now.addingTimeInterval(3 * 3600)), now: now), "3 h left")
        XCTAssertEqual(Words.until(nil, now: now), "")
    }

    func testPairCodes() {
        XCTAssertEqual(PairCode.format("abcd 2345"), "ABCD-2345")
        XCTAssertEqual(PairCode.format("ab-c"), "ABC")
        XCTAssertTrue(PairCode.complete("abcd2345"))
        XCTAssertFalse(PairCode.complete("abcd234"))
        XCTAssertEqual(PairCode.linkURL(server: "movienight.example.com/", code: "ABCD-2345"), "https://movienight.example.com/link?code=ABCD2345")
        XCTAssertEqual(PairCode.fromScan("https://movienight.example.com/link?code=ABCD2345"), "ABCD-2345")
        XCTAssertEqual(PairCode.fromScan("movienight://link?code=abcd-2345"), "ABCD-2345")
        XCTAssertEqual(PairCode.fromScan("ABCD2345"), "ABCD-2345")
        XCTAssertNil(PairCode.fromScan("https://example.com/"))
    }

    private func upNext(_ json: String) throws -> UpNextItem {
        try API.decoder.decode(UpNextItem.self, from: Data(json.utf8))
    }

    func testUpNextActions() throws {
        let playable = try upNext(#"{"key":"tv:1","title":"A","season":2,"episode":3,"playable":true}"#)
        XCTAssertEqual(UpNextAction.of(playable, profile: nil), .play)
        let waiting = try upNext(#"{"key":"tv:1","title":"A","season":2,"episode":3,"playable":false,"new":true}"#)
        XCTAssertTrue(waiting.isNew)
        XCTAssertEqual(UpNextAction.of(waiting, profile: nil), .request(season: 2))
        let kid = try API.decoder.decode(Profile.self, from: Data(#"{"id":2,"name":"Kid","kid":true,"requests":"off"}"#.utf8))
        if case let .status(_, label, _, _) = UpNextAction.of(waiting, profile: kid) { XCTAssertEqual(label, "Not in the library") } else { XCTFail() }
        var live = TitleState()
        live.request = "approval"
        if case let .status(_, label, _, _) = UpNextAction.of(waiting, live: live, profile: kid) { XCTAssertEqual(label, "Asked a grown-up") } else { XCTFail() }
        let downloading = try upNext(#"{"key":"tv:1","title":"A","season":2,"playable":false,"request":"processing","download":{"percent":62}}"#)
        if case let .status(_, label, spoken, percent) = UpNextAction.of(downloading, profile: nil) {
            XCTAssertEqual(label, "62%")
            XCTAssertEqual(spoken, "Downloading 62%")
            XCTAssertEqual(percent, 62)
        } else { XCTFail() }
    }

    func testRequestButton() {
        var s = TitleState()
        XCTAssertEqual(RequestButton.of(s, profile: nil), .request)
        s.request = "pending"
        XCTAssertEqual(RequestButton.of(s, profile: nil), .status(symbol: "clock", label: "Requested · waiting for a release"))
        XCTAssertTrue(RequestButton.isWaiting(s))
        s.inLibrary = true
        XCTAssertEqual(RequestButton.of(s, profile: nil), .play)
    }

    func testErrorReportScrubsTokensAndQueries() throws {
        let r = ErrorReport(type: "APIError", message: "GET https://x.example/api/v1/search?q=secret failed with Bearer mn_app_abcdefghijklmnop", fatal: false)
        XCTAssertFalse(r.message.contains("secret"))
        XCTAssertFalse(r.message.contains("abcdefghijklmnop"))
        let env = r.envelope(server: "https://movienight.example.com", release: "movienight-ios@1.1.0+7", osVersion: "18.1", model: "iPhone15,2")
        let lines = String(decoding: env, as: UTF8.self).split(separator: "\n")
        XCTAssertEqual(lines.count, 3)
        let header = try JSONSerialization.jsonObject(with: Data(lines[0].utf8)) as? [String: Any]
        XCTAssertEqual(header?["dsn"] as? String, "https://public@movienight.example.com/0")
        let item = try JSONSerialization.jsonObject(with: Data(lines[1].utf8)) as? [String: Any]
        XCTAssertEqual(item?["length"] as? Int, lines[2].utf8.count)
        let event = try JSONSerialization.jsonObject(with: Data(lines[2].utf8)) as? [String: Any]
        XCTAssertNil(event?["user"])
        XCTAssertEqual(event?["release"] as? String, "movienight-ios@1.1.0+7")
    }
}
