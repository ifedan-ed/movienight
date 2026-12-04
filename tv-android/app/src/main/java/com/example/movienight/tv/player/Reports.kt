package com.example.movienight.tv.player

/**
 * Which progress reports a play sends (POST /watch/report): "start" once
 * the picture first moves, then "progress" and "pause", and one "stop"
 * (the player closing, the film ending, a failure). Nothing after the stop
 * until the play starts again: a fresh stream, or Play after the end
 * ([again]), which is reported as a new play from its own "start".
 */
class Reports {
    /** "start" was sent for this stream. */
    var started = false
        private set
    private var stopped = false

    /** The picture moves: true when this is the play's "start" to send. */
    fun playing(): Boolean {
        if (started) return false
        started = true
        stopped = false
        return true
    }

    /** Whether "progress" or "pause" may go out now. */
    fun live(): Boolean = started && !stopped

    /** The play ends: true when its one "stop" is to be sent now. */
    fun stopping(): Boolean {
        if (!started || stopped) return false
        stopped = true
        return true
    }

    /** A new stream, or the film again after its end: reported afresh. */
    fun again() {
        started = false
        stopped = false
    }
}
