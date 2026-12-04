package com.example.movienight.tv.ui

import com.example.movienight.tv.api.Profile
import com.example.movienight.tv.api.canRequest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test

/** Opening screens never makes Back loop: the stack doesn't grow from the same place twice. */
class NavStackTest {
    private val home = Entry(Screen.Main())
    private fun screens(l: List<Entry>) = l.map { it.screen }

    @Test fun aNewPlaceIsPushed() {
        val s = stackWith(listOf(home), Screen.Title("movie", 1))
        assertEquals(listOf(Screen.Main(), Screen.Title("movie", 1)), screens(s))
    }

    @Test fun theSameTitleTwiceIsOneScreen() {
        val a = stackWith(listOf(home), Screen.Title("tv", 1396))
        val b = stackWith(a, Screen.Title("tv", 1396))
        assertEquals(2, b.size)
        // The same entry: its focus and season stay.
        assertSame(a.last(), b.last())
    }

    @Test fun goingBackToATitleDropsWhatWasAboveIt() {
        var s = stackWith(listOf(home), Screen.Title("tv", 1396))
        s = stackWith(s, Screen.Title("tv", 1399))
        s = stackWith(s, Screen.Grid("list", "L", 4))
        s = stackWith(s, Screen.Title("tv", 1396))
        assertEquals(listOf(Screen.Main(), Screen.Title("tv", 1396)), screens(s))
        // Back from here reaches Home: no loop between the two shows.
    }

    @Test fun anotherEpisodeOfTheSameShowReplacesItsPage() {
        val a = stackWith(listOf(home), Screen.Title("tv", 1396))
        val b = stackWith(a, Screen.Title("tv", 1396, season = 2, episode = 5))
        assertEquals(listOf(Screen.Main(), Screen.Title("tv", 1396, 2, 5)), screens(b))
        // The plain title again keeps that page as it is.
        assertSame(b.last(), stackWith(b, Screen.Title("tv", 1396)).last())
    }

    @Test fun playersAreTheSameOnlyForTheSameEpisode() {
        val p1 = Screen.Player("tv", 1, 1, 1, false)
        assertTrue(p1.sameAs(Screen.Player("tv", 1, 1, 1, true)))
        assertFalse(p1.sameAs(Screen.Player("tv", 1, 1, 2, false)))
        assertFalse(Screen.Title("tv", 1).sameAs(p1))
        assertFalse(Screen.Grid("list", "A", 1).sameAs(Screen.Grid("list", "A", 2)))
        assertTrue(Screen.Grid("favorites", "Favorites").sameAs(Screen.Grid("favorites", "Your favorites")))
    }

    @Test fun seasonStatusesReadAsTheWebsiteSaysThem() {
        assertNull(seasonStatusWord(null))
        assertEquals("Requested", seasonStatusWord("pending"))
        assertEquals("Downloading", seasonStatusWord("processing"))
        assertEquals("Downloading", seasonStatusWord("partial"))
        assertEquals("Asked a grown-up", seasonStatusWord("approval"))
    }

    @Test fun kidsRequestOnlyWhenTheirRequestsWaitForAGrownUp() {
        assertTrue(Profile(1, "Dan").canRequest())
        assertTrue(Profile(2, "Kid", kid = true, requests = "approval").canRequest())
        assertFalse(Profile(3, "Kid", kid = true, requests = "off").canRequest())
        assertFalse(Profile(4, "Kid", kid = true).canRequest())
    }
}
