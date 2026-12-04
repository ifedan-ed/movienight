package com.example.movienight.tv.player

/** How long a stream must play well before a failure gets a fresh stream again. */
const val RETRY_AGAIN_AFTER_MS = 60_000L

/**
 * When a stream that stopped gets a fresh one from the same second (an
 * expired ticket, a dropped connection) and when the failure is shown: one
 * fresh stream per failure, and another only after the stream has played
 * for [RETRY_AGAIN_AFTER_MS] since. A stream that fails at once again is
 * shown as failed instead of being retried forever.
 */
class RetryBudget(private val againAfterMs: Long = RETRY_AGAIN_AFTER_MS) {
    private var spent = false
    private var playedMs = 0L

    /** A failure: true when a fresh stream should be tried (and the try is spent). */
    fun failed(): Boolean {
        if (spent) return false
        spent = true
        playedMs = 0
        return true
    }

    /** [ms] more of playback without a failure. */
    fun played(ms: Long) {
        if (!spent) return
        playedMs += ms
        if (playedMs >= againAfterMs) spent = false
    }

    /** A fresh chance at once (back in the app after a while away). */
    fun reset() { spent = false; playedMs = 0 }
}
