package com.example.movienight.tv.player

import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class ReportsTest {
    @Test fun nothingBeforeThePictureMovesThenStartOnce() {
        val r = Reports()
        assertFalse(r.live())
        assertFalse(r.stopping()) // closed before it played: no stop either
        assertTrue(r.playing())
        assertFalse(r.playing())
        assertTrue(r.live())
    }

    @Test fun oneStopAndNothingAfterIt() {
        val r = Reports()
        r.playing()
        assertTrue(r.stopping())
        assertFalse(r.stopping())
        assertFalse(r.live())
        // The picture moving on the same stream after its stop isn't a new play.
        assertFalse(r.playing())
    }

    /** Play after the end: a new start, progress and a stop again. */
    @Test fun aReplayAfterTheEndIsReportedAgain() {
        val r = Reports()
        r.playing()
        assertTrue(r.stopping()) // the film ended
        r.again()
        assertFalse(r.live())
        assertTrue(r.playing())
        assertTrue(r.live())
        assertTrue(r.stopping())
    }
}
