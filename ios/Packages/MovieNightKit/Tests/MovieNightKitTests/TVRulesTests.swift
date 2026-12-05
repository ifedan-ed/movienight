import XCTest
@testable import MovieNightKit

/// The rules the Apple TV app's screens follow (and the iPhone's player
/// can share): the address typed with a remote, the PIN pad, and what the
/// player's menus list. Plain values in, plain values out, so they run on
/// Linux in the Swift image as well as on a simulator.
final class TVRulesTests: XCTestCase {
    // ---------------------------------------------------------------- address

    func testAnAddressIsTakenWithOrWithoutHttps() {
        XCTAssertNil(ServerAddress.problem("movienight.example.com"))
        XCTAssertNil(ServerAddress.problem("  https://movienight.example.com/  "))
        XCTAssertNil(ServerAddress.problem("HTTPS://Movienight.example.com"))
        XCTAssertEqual(API.normalize("movienight.example.com"), "https://movienight.example.com")
    }

    func testPlainHttpAndOtherSchemesAreRefusedWithTheReason() {
        XCTAssertEqual(ServerAddress.problem("http://movienight.example.com"),
                       "Use the https:// address. Plain http:// would send your sign-in unprotected.")
        XCTAssertEqual(ServerAddress.problem("ftp://movienight.example.com"), "Use the https:// address")
        XCTAssertEqual(ServerAddress.problem(""), "Type your Movie Night address")
        XCTAssertEqual(ServerAddress.problem("movie night.example.com"), "An address has no spaces")
    }

    func testTheAddressUnderTheCodeHasNoScheme() {
        XCTAssertEqual(ServerAddress.display("https://movienight.example.com"), "movienight.example.com")
        XCTAssertEqual(ServerAddress.display("movienight.example.com"), "movienight.example.com")
    }

    // ---------------------------------------------------------------- PIN pad

    func testThePinPadTakesFourDigitsAndSaysWhenItIsWhole() {
        var pad = PinPad()
        XCTAssertFalse(pad.press(1))
        XCTAssertFalse(pad.press(2))
        XCTAssertFalse(pad.press(3))
        XCTAssertTrue(pad.press(4))
        XCTAssertTrue(pad.isComplete)
        // A fifth press is ignored; the PIN stays the four typed.
        XCTAssertFalse(pad.press(5))
        XCTAssertEqual(pad.digits, "1234")
        pad.delete()
        XCTAssertEqual(pad.digits, "123")
        XCTAssertFalse(pad.isComplete)
        pad.clear()
        XCTAssertEqual(pad.digits, "")
        // Delete on nothing, and a key that isn't a digit, change nothing.
        pad.delete()
        XCTAssertFalse(pad.press(12))
        XCTAssertEqual(pad.digits, "")
    }

    // ---------------------------------------------------------------- menus

    private func watch(_ json: String) throws -> WatchOut {
        try API.decoder.decode(WatchOut.self, from: Data(json.utf8))
    }

    func testSubtitlesListOffTheFilesTracksThenOnlineOnesWithTheChoiceTicked() throws {
        let w = try watch(#"""
        {"ticket":"t","mode":"hls","url":"/s","title":"A",
         "subtitles":[{"index":3,"label":"English - Default - SUBRIP","language":"eng","url":"/sub/3"},
                      {"index":4,"label":"English SDH","language":"eng","hearing_impaired":true,"url":"/sub/4"},
                      {"index":5,"label":"PGS","language":"fre"}]}
        """#)
        let online = try API.decoder.decode([OnlineSubtitle].self, from: Data(#"[{"id":12,"label":"English · OpenSubtitles","language":"en","url":"/o/12","source":"opensubtitles"}]"#.utf8))
        let list = PlayerChoices.subtitles(w, online: online, current: .online(12))
        XCTAssertEqual(list.map(\.id), ["off", "t3", "t4", "t5", "o12"])
        XCTAssertEqual(list.map(\.label), ["Off", "English", "English", "French", "English"])
        XCTAssertEqual(list[2].detail, "HI")
        XCTAssertEqual(list[3].detail, "Burnt in")
        XCTAssertEqual(list[4].detail, "OpenSubtitles")
        XCTAssertEqual(list.filter(\.selected).map(\.id), ["o12"])
        XCTAssertEqual(PlayerChoices.subtitles(w, online: [], current: nil).filter(\.selected).map(\.id), ["off"])
    }

    func testAudioIsListedOnlyWithMoreThanOneTrack() throws {
        let one = try watch(#"{"ticket":"t","mode":"direct","url":"/f","title":"A","audio":[{"index":1,"label":"English","codec":"aac","channels":2}]}"#)
        XCTAssertTrue(PlayerChoices.audio(one, current: 1).isEmpty)
        let two = try watch(#"""
        {"ticket":"t","mode":"hls","url":"/f","title":"A","audio":[
          {"index":1,"label":"English","language":"eng","codec":"eac3","channels":6},
          {"index":2,"label":"Commentary","codec":"aac","channels":2}]}
        """#)
        let list = PlayerChoices.audio(two, current: nil)
        XCTAssertEqual(list.map(\.label), ["English", "Commentary"])
        XCTAssertEqual(list.map(\.detail), ["Dolby Digital+ 5.1", "AAC 2.0"])
        // No index from the server: the first track is the one playing.
        XCTAssertEqual(list.filter(\.selected).map(\.value), [1])
        XCTAssertEqual(PlayerChoices.audio(two, current: 2).filter(\.selected).map(\.value), [2])
    }

    func testSpeedsAndChapters() throws {
        let speeds = PlayerChoices.speeds([0.75, 1, 1.25, 2], current: 1.25)
        XCTAssertEqual(speeds.map(\.label), ["0.75×", "Normal", "1.25×", "2×"])
        XCTAssertEqual(speeds.filter(\.selected).map(\.value), [1.25])
        let w = try watch(#"{"ticket":"t","mode":"hls","url":"/f","title":"A","chapters":[{"start_s":0,"name":"Opening"},{"start_s":600},{"start_s":1200,"name":"End"}]}"#)
        let chapters = PlayerChoices.chapters(w, position: 900)
        XCTAssertEqual(chapters.map(\.label), ["Opening", "Chapter 2", "End"])
        XCTAssertEqual(chapters.map(\.detail), ["0:00", "10:00", "20:00"])
        XCTAssertEqual(chapters.filter(\.selected).map(\.id), ["c1"])
    }

    func testUpNextSkipAndEndsAt() throws {
        let n = WatchNext(season: 2, episode: 1, title: "Pilot")
        XCTAssertEqual(PlayerChoices.upNextLine(n, left: 7.2), "S2 E1 · in 8 s")
        XCTAssertEqual(PlayerChoices.upNextLine(n, left: 0), "S2 E1 · in 0 s")
        XCTAssertEqual(PlayerChoices.skipLabel("intro"), "Skip Intro")
        XCTAssertNil(PlayerChoices.skipLabel("credits"))
        let noon = try XCTUnwrap(ISO8601DateFormatter().date(from: "2026-12-04T12:00:00Z"))
        let utc = try XCTUnwrap(TimeZone(identifier: "UTC"))
        let gb = Locale(identifier: "en_GB")
        XCTAssertEqual(PlayerChoices.endsAt(position: 600, duration: 4200, speed: 1, now: noon, locale: gb, timeZone: utc), "Ends at 13:00")
        // At double speed the hour left takes half an hour.
        XCTAssertEqual(PlayerChoices.endsAt(position: 600, duration: 4200, speed: 2, now: noon, locale: gb, timeZone: utc), "Ends at 12:30")
        XCTAssertNil(PlayerChoices.endsAt(position: 0, duration: 0, speed: 1))
    }
}

extension TVRulesTests {
    func testARequestsStatusWords() throws {
        func card(_ json: String) throws -> Card { try API.decoder.decode(Card.self, from: Data(json.utf8)) }
        XCTAssertEqual(Words.requestStatus(try card(#"{"key":"m:1","media_type":"movie","tmdb_id":1,"title":"A","request":"pending","request_status":"declined"}"#)), "Declined")
        XCTAssertEqual(Words.requestStatus(try card(#"{"key":"m:1","media_type":"movie","tmdb_id":1,"title":"A","request":"processing","progress":{"percent":42}}"#)), "Downloading 42%")
        XCTAssertEqual(Words.requestStatus(try card(#"{"key":"m:1","media_type":"movie","tmdb_id":1,"title":"A","request":"approval"}"#)), "Asked a grown-up")
        XCTAssertEqual(Words.requestStatus(try card(#"{"key":"m:1","media_type":"movie","tmdb_id":1,"title":"A","in_library":true}"#)), "In your library")
    }
}

extension TVRulesTests {
    func testResumeOnlyPartWayAndOnlyForTheEpisodePlayStarts() throws {
        func detail(_ resume: String, media: String = "movie") throws -> TitleDetail {
            try API.decoder.decode(TitleDetail.self, from: Data(#"{"key":"k","media_type":"\#(media)","tmdb_id":1,"title":"A","director_label":"Director","state":{},"tmdb_url":"u","resume":\#(resume)}"#.utf8))
        }
        XCTAssertEqual(ResumeRule.of(try detail(#"{"position_s":600,"duration_s":6000,"state":"paused"}"#), next: nil)?.positionS, 600)
        XCTAssertNil(ResumeRule.of(try detail(#"{"position_s":20,"duration_s":6000,"state":"paused"}"#), next: nil))
        XCTAssertNil(ResumeRule.of(try detail(#"{"position_s":5800,"duration_s":6000,"state":"paused"}"#), next: nil))
        let show = try detail(#"{"position_s":600,"duration_s":1500,"season":1,"episode":8,"state":"paused"}"#, media: "tv")
        let decoder = API.decoder
        let e8 = try decoder.decode(NextEpisode.self, from: Data(#"{"season":1,"episode":8,"label":"S1 E8"}"#.utf8))
        let e9 = try decoder.decode(NextEpisode.self, from: Data(#"{"season":1,"episode":9,"label":"S1 E9"}"#.utf8))
        XCTAssertEqual(ResumeRule.of(show, next: e8)?.positionS, 600)
        XCTAssertNil(ResumeRule.of(show, next: e9))
    }
}

extension TVRulesTests {
    func testSubtitleSitesByTheirOwnNames() {
        XCTAssertEqual(PlayerChoices.sourceName("opensubtitles"), "OpenSubtitles")
        XCTAssertEqual(PlayerChoices.sourceName("subdl"), "SubDL")
        XCTAssertEqual(PlayerChoices.sourceName("newsite"), "newsite")
        XCTAssertNil(PlayerChoices.sourceName(""))
    }
}
