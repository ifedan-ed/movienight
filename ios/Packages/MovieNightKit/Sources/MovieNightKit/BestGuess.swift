import Foundation

/// Search's "Best guess" row on the Apple TV, as plain rules (Foundation
/// only), so they are tested without a TV (BestGuessTests, on Linux too).
///
/// The row is the AI's guess for a described plot (GET /api/v1/search/ai),
/// as the iPhone app and the website show it. The server decides when the
/// words look like a description and says so in the normal results
/// (`SearchOut.ai`: four or more words and no title matching them closely),
/// so the TV asks exactly when the phone does. What a TV adds: the guess
/// never holds up the normal results. It is asked only after they are on
/// screen, and its row appears when it arrives.
public enum BestGuess {
    /// Typed words are asked about only after this long without a change,
    /// on top of the normal search's pause: tvOS's keyboard is typed letter
    /// by letter with the remote, and each pause would otherwise ask the AI
    /// about half a word.
    public static let typedPauseMs = 1200

    /// How long to wait before asking: words dictated with the Siri Remote
    /// (or sent whole from a paired phone's keyboard) are asked about at once.
    public static func pauseMs(said: Bool) -> Int { said ? 0 : typedPauseMs }

    /// Whether a change of the words came in one go (more than one
    /// character at once): dictation or a paired phone's keyboard, rather
    /// than a letter typed on the TV's keyboard.
    public static func inOneGo(before: String, after: String) -> Bool { after.count - before.count > 1 }

    /// Where the row goes when it arrives: on top while the person is still
    /// at the keyboard (the usual case, since the AI answers in a second or
    /// two); after the title rows when they have already gone into the
    /// results, so nothing moves under the focus.
    public static func onTop(inResults: Bool) -> Bool { !inResults }

    /// The result rows in their order on screen: "guess", "library",
    /// "tmdb", "people" (each only when it has something). Below, the guess
    /// still comes before People: it names titles, as the rows above it do.
    public static func rows(guess: Bool, onTop: Bool, library: Bool, tmdb: Bool, people: Bool) -> [String] {
        var rows: [String] = []
        if guess && onTop { rows.append("guess") }
        if library { rows.append("library") }
        if tmdb { rows.append("tmdb") }
        if guess && !onTop { rows.append("guess") }
        if people { rows.append("people") }
        return rows
    }
}
