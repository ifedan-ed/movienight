package com.example.movienight.tv.player

import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class RetryBudgetTest {
    @Test fun oneFreshStreamThenTheFailureShows() {
        val r = RetryBudget(60_000)
        assertTrue(r.failed())
        assertFalse(r.failed())
    }

    @Test fun aMinuteOfGoodPlaybackEarnsAnotherTry() {
        val r = RetryBudget(60_000)
        assertTrue(r.failed())
        r.played(59_500)
        assertFalse(r.failed())
    }

    @Test fun playbackAfterTheTryCountsUpToTheLimit() {
        val r = RetryBudget(60_000)
        assertTrue(r.failed())
        repeat(120) { r.played(500) }
        assertTrue(r.failed())
        // The count starts over with each try.
        r.played(30_000)
        assertFalse(r.failed())
    }

    @Test fun resetGivesATryAtOnce() {
        val r = RetryBudget()
        assertTrue(r.failed())
        r.reset()
        assertTrue(r.failed())
    }
}
