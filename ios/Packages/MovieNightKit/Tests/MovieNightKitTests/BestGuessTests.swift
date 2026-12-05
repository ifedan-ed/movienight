import XCTest
@testable import MovieNightKit

/// Search's "Best guess" row: when it is asked, where it goes, and the
/// server's answers as it sends them (internal/rw/search).
final class BestGuessTests: XCTestCase {
    /// Dictated words are asked about at once; typed ones after a pause.
    func testDictatedWordsAreAskedAtOnceTypedOnesAfterAPause() {
        XCTAssertEqual(BestGuess.pauseMs(said: true), 0)
        XCTAssertEqual(BestGuess.pauseMs(said: false), BestGuess.typedPauseMs)
        XCTAssertGreaterThanOrEqual(BestGuess.typedPauseMs, 1000)
    }

    /// A letter typed is not "in one go"; dictation is.
    func testWordsPutInWholeCountAsSaid() {
        XCTAssertFalse(BestGuess.inOneGo(before: "kids with", after: "kids with "))
        XCTAssertFalse(BestGuess.inOneGo(before: "kids with", after: "kids wit"))
        XCTAssertFalse(BestGuess.inOneGo(before: "", after: "k"))
        XCTAssertTrue(BestGuess.inOneGo(before: "", after: "kids with a treasure map"))
        XCTAssertTrue(BestGuess.inOneGo(before: "kids", after: "kids with a map"))
    }

    /// On top while at the keyboard; after the title rows (before People)
    /// once in the results.
    func testTheRowGoesOnTopUnlessTheFocusIsInTheResults() {
        XCTAssertTrue(BestGuess.onTop(inResults: false))
        XCTAssertFalse(BestGuess.onTop(inResults: true))
        XCTAssertEqual(BestGuess.rows(guess: true, onTop: true, library: true, tmdb: true, people: true), ["guess", "library", "tmdb", "people"])
        XCTAssertEqual(BestGuess.rows(guess: true, onTop: false, library: true, tmdb: true, people: true), ["library", "tmdb", "guess", "people"])
        XCTAssertEqual(BestGuess.rows(guess: false, onTop: true, library: true, tmdb: false, people: true), ["library", "people"])
        XCTAssertEqual(BestGuess.rows(guess: true, onTop: false, library: false, tmdb: false, people: false), ["guess"])
    }

    func testTheServersAnswersDecode() throws {
        let hint = try API.decoder.decode(SearchOut.self, from: Data(#"{"library":[],"tmdb":[],"people":[],"ai":true,"first":"tmdb","more":{}}"#.utf8))
        XCTAssertTrue(hint.ai)
        let g = try API.decoder.decode(AiGuessOut.self, from: Data(#"""
            {"enabled":true,"matches":[{"card":{"key":"movie:286217","media_type":"movie","tmdb_id":286217,"title":"The Martian",
             "year":2015,"poster":"/p.jpg","in_library":true,"watched":0},"why":"stranded on Mars, grows potatoes"}],"note":null}
            """#.utf8))
        XCTAssertEqual(g.matches.first?.card.title, "The Martian")
        XCTAssertEqual(g.matches.first?.why, "stranded on Mars, grows potatoes")
        let none = try API.decoder.decode(AiGuessOut.self, from: Data(#"{"enabled":true,"matches":[],"note":"The AI had no guess for this description."}"#.utf8))
        XCTAssertTrue(none.matches.isEmpty)
        XCTAssertEqual(none.note, "The AI had no guess for this description.")
    }
}
