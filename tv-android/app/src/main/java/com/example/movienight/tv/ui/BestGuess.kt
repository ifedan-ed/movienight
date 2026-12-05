package com.example.movienight.tv.ui

/**
 * Search's "Best guess" row as plain rules (no Compose), so the unit tests
 * check them without a TV (BestGuessTest).
 *
 * The row is the AI's guess for a described plot (GET /api/v1/search/ai),
 * as the phone app and the website show it. The server decides when the
 * words look like a description and says so in the normal results (`ai`:
 * four or more words and no title matching them closely), so the TV asks
 * exactly when the phone does. The rule that matters on a TV: the guess
 * never holds up the normal results. It is asked only after they are on
 * screen, on its own connection slot (Api.slow), and its row appears when
 * it arrives.
 */
object BestGuess {
    /** Typed words (the on-screen keys, a keyboard) are asked about only
     * after this long without a change, on top of the normal search's
     * pause: typing a description with a remote pauses between letters,
     * and each pause would otherwise ask the AI about half a word. */
    const val TYPED_PAUSE_MS = 1200L

    /** How long to wait before asking: words said into the mic (or put
     * in whole by the TV's keyboard) are asked about at once. */
    fun pauseMs(said: Boolean): Long = if (said) 0L else TYPED_PAUSE_MS

    /** Whether a change of the words came in one go (more than one
     * character at once): the TV's keyboard putting in what was dictated
     * or pasted into it, rather than a letter typed. */
    fun inOneGo(before: String, after: String): Boolean = after.length - before.length > 1

    /** Where the row goes when it arrives: on top while the person is still
     * at the keys (the usual case, since the AI answers in a second or
     * two); after the title rows when they have already gone into the
     * results, so nothing moves under the focus. */
    fun onTop(inResults: Boolean): Boolean = !inResults

    /** The result rows in their order on screen, by id ("ai", "lib",
     * "tmdb"): the first one is where Right from the keys goes and where Up
     * leaves the results, and a saved focus finds its row by it. */
    fun rows(guess: Boolean, onTop: Boolean, library: Boolean, tmdb: Boolean): List<String> = buildList {
        if (guess && onTop) add("ai")
        if (library) add("lib")
        if (tmdb) add("tmdb")
        if (guess && !onTop) add("ai")
    }
}
