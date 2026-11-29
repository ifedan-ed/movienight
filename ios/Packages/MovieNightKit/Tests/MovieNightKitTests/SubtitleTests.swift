import XCTest
@testable import MovieNightKit

final class SubtitleTests: XCTestCase {
    func testWebVTTTimesTagsAndTop() {
        let vtt = """
        WEBVTT

        NOTE a note --> not a cue

        1
        00:00:01.500 --> 00:00:04.000
        Hello <i>there</i> &amp; you

        00:01:02.250 --> 00:01:03.000 line:0 align:center
        <v Bob>Sign at the top
        """
        let cues = SubtitleParser.parse(Data(vtt.utf8))
        XCTAssertEqual(cues.count, 2)
        XCTAssertEqual(cues[0].start, 1.5, accuracy: 0.0001)
        XCTAssertEqual(cues[0].end, 4.0, accuracy: 0.0001)
        XCTAssertEqual(cues[0].plainText, "Hello there & you")
        XCTAssertEqual(cues[0].runs.map(\.italic), [false, true, false])
        XCTAssertFalse(cues[0].top)
        XCTAssertEqual(cues[1].start, 62.25, accuracy: 0.0001)
        XCTAssertTrue(cues[1].top)
        XCTAssertEqual(cues[1].plainText, "Sign at the top")
    }

    func testSubRipWithWindowsLinesAndLatin1() {
        let srt = "1\r\n00:00:02,000 --> 00:00:03,500\r\n{\\an8}Caf\u{E9}\r\n<b>two</b>\r\n\r\n2\r\n00:00:05,000 --> 00:00:06,000\r\nnext\r\n"
        let latin1 = srt.data(using: .windowsCP1252)!
        let cues = SubtitleParser.parse(latin1)
        XCTAssertEqual(cues.count, 2)
        XCTAssertEqual(cues[0].plainText, "Caf\u{E9}\ntwo")
        XCTAssertTrue(cues[0].top)
        XCTAssertEqual(cues[0].runs.last?.bold, true)
        XCTAssertEqual(cues[1].start, 5, accuracy: 0.0001)
    }

    func testASSStylesOverridesAndLayers() {
        let ass = """
        [Script Info]
        Title: x

        [V4+ Styles]
        Format: Name, Fontname, Fontsize, Bold, Italic, Alignment
        Style: Default,Arial,20,0,0,2
        Style: Sign,Arial,20,0,1,8

        [Events]
        Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text
        Dialogue: 0,0:00:01.00,0:00:02.50,Default,,0,0,0,,Hi, {\\i1}you{\\i0}\\Nthere
        Dialogue: 1,0:00:01.00,0:00:02.50,Default,,0,0,0,,Hi, {\\i1}you{\\i0}\\Nthere
        Dialogue: 0,0:00:03.00,0:00:04.00,Sign,,0,0,0,,A sign
        Dialogue: 0,0:00:05.00,0:00:06.00,Default,,0,0,0,,{\\p1}m 0 0 l 10 10{\\p0}
        """
        let cues = SubtitleParser.parse(Data(ass.utf8))
        XCTAssertEqual(cues.count, 2, "a repeated layer shows once, a drawing not at all")
        XCTAssertEqual(cues[0].plainText, "Hi, you\nthere")
        XCTAssertEqual(cues[0].runs.map(\.italic), [false, true, false])
        XCTAssertEqual(cues[0].end, 2.5, accuracy: 0.0001)
        XCTAssertTrue(cues[1].top)
        XCTAssertTrue(cues[1].runs[0].italic)
    }

    func testCueIndexWithDelayAndOverlaps() {
        let cues = [
            Cue(start: 1, end: 3, runs: [CueRun("a")]),
            Cue(start: 2, end: 10, runs: [CueRun("long")]),
            Cue(start: 4, end: 5, runs: [CueRun("b")]),
        ]
        let index = CueIndex(cues)
        XCTAssertEqual(index.active(at: 0.5).map(\.plainText), [])
        XCTAssertEqual(index.active(at: 2.5).map(\.plainText), ["a", "long"])
        XCTAssertEqual(index.active(at: 4.5).map(\.plainText), ["long", "b"])
        // A positive delay shows the lines later: at 3.4 with +1 s it is 2.4.
        XCTAssertEqual(index.active(at: 3.4, delay: 1).map(\.plainText), ["a", "long"])
        XCTAssertEqual(index.active(at: 11).map(\.plainText), [])
    }
}
