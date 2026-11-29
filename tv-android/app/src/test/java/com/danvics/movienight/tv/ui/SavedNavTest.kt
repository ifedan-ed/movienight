package com.example.movienight.tv.ui

import com.example.movienight.tv.player.Resume
import com.example.movienight.tv.player.SubChoice
import com.example.movienight.tv.player.code
import com.example.movienight.tv.player.subChoiceOf
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** The saved screens (Saved.kt): what comes back after the app's process ended, and what doesn't. */
class SavedNavTest {
    private val now = 1_800_000_000_000L
    private val token = tokenTag("device-token")

    /** Home, a film's page with Resume focused, the player at 41:07, paused there. */
    private fun watching(at: Long = now - 60_000, profile: Int? = 7, ended: Boolean = false) = SavedNav(
        at = at, server = "https://mn.example.com", user = "dan", token = token, profile = profile,
        stack = listOf(
            Entry(Screen.Main(), Place(focus = "home_continue:continue|movie:286217", col = 2, sub = "movies")),
            Entry(Screen.Title("movie", 286217), Place(focus = "title-play")),
            Entry(Screen.Player("movie", 286217, null, null, fromStart = false),
                resume = Resume(positionMs = 2_467_000, audio = 2, subtitle = "o12", burn = null, speed = 1.25f, hls = true, ended = ended)),
        ),
    )

    private fun SavedNav.back(profile: Int? = 7, user: String = "dan", tok: String = token, server: String = "https://mn.example.com") =
        usable(now, server, user, tok, profile)

    @Test fun theStackSurvivesTheJsonWithEveryField() {
        val back = SavedNav.decode(watching().encode())!!.back()!!
        assertEquals(3, back.size)
        assertEquals(Screen.Main(Tab.Home), back[0].screen)
        assertEquals("home_continue:continue|movie:286217", back[0].place.focus)
        assertEquals(2, back[0].place.col)
        assertEquals("movies", back[0].place.sub)
        assertEquals(Screen.Title("movie", 286217), back[1].screen)
        assertEquals("title-play", back[1].place.focus)
        assertEquals(Screen.Player("movie", 286217, null, null, false), back[2].screen)
        assertEquals(Resume(2_467_000, 2, "o12", null, 1.25f, hls = true), back[2].resume)
        // Restoring is a run-time flag (set by Nav.restore), never saved.
        assertFalse(back[1].place.restoring)
    }

    @Test fun anEpisodeAndAnotherPlaceKeepTheirFields() {
        val s = SavedNav(now, "s", "u", token, null, listOf(
            Entry(Screen.Main(Tab.Shows)),
            Entry(Screen.Title("tv", 1396, season = 2, episode = 5), Place(focus = "episodes|5", col = 4, sub = "2")),
        ))
        val back = SavedNav.decode(s.encode())!!.usable(now, "s", "u", token, 3)!!
        assertEquals(Screen.Main(Tab.Shows), back[0].screen)
        assertEquals(Screen.Title("tv", 1396, 2, 5), back[1].screen)
        assertEquals("2", back[1].place.sub)
        assertTrue(back.deep())
    }

    @Test fun staleOrFutureStateStartsOnHome() {
        assertNotNull(watching(at = now - SAVED_FOR_MS).back())
        assertNull(watching(at = now - SAVED_FOR_MS - 1).back())
        // A clock that jumped back: the saved time is "in the future".
        assertNull(watching(at = now + 5_000).back())
    }

    @Test fun anotherSignInOrServerStartsOnHome() {
        assertNull(watching().back(user = "someone"))
        assertNull(watching().back(server = "https://other.example.com"))
        // Signed out and in again as the same user: a new token.
        assertNull(watching().back(tok = tokenTag("new-device-token")))
    }

    @Test fun anotherProfileStartsOnHomeButAnUnknownOneDoesNot() {
        assertNull(watching(profile = 7).back(profile = 8))
        assertNotNull(watching(profile = 7).back(profile = null)) // offline at the start
        assertNotNull(watching(profile = null).back(profile = 8)) // saved before the server said
    }

    @Test fun aFilmThatEndedComesBackToItsTitlePage() {
        val back = watching(ended = true).back()!!
        assertEquals(2, back.size)
        assertTrue(back.last().screen is Screen.Title)
    }

    @Test fun unreadableOrOddStateIsAFreshStart() {
        assertNull(SavedNav.decode(null))
        assertNull(SavedNav.decode(""))
        assertNull(SavedNav.decode("{not json"))
        assertNull(SavedNav.decode("""{"at":1}"""))
        // A stack that doesn't start on the places under the rail.
        val odd = SavedNav(now, "s", "u", token, null, listOf(Entry(Screen.Title("movie", 1))))
        assertNull(odd.usable(now, "s", "u", token, null))
        assertNull(SavedNav(now, "s", "u", token, null, emptyList()).usable(now, "s", "u", token, null))
    }

    @Test fun aNewerAppsExtraFieldsAreIgnored() {
        val text = watching().encode().replaceFirst("{", """{"later":true,""")
        assertNotNull(SavedNav.decode(text)?.back())
    }

    @Test fun justHomeIsNotDeepSoWhoIsWatchingStillAsks() {
        assertFalse(listOf(Entry(Screen.Main(Tab.Home))).deep())
        assertTrue(listOf(Entry(Screen.Main(Tab.Profile))).deep())
        assertTrue(watching().stack.deep())
    }

    @Test fun theTokenTagIsShortStableAndNotTheToken() {
        assertEquals(tokenTag("device-token"), token)
        assertEquals(16, token.length)
        assertFalse(token.contains("device"))
        assertTrue(tokenTag("a") != tokenTag("b"))
    }

    @Test fun subtitleChoicesRoundTrip() {
        for (c in listOf(null, SubChoice.Track(3), SubChoice.Online(12), SubChoice.Track(0))) assertEquals(c, subChoiceOf(c.code()))
        assertEquals("off", (null as SubChoice?).code())
        assertNull(subChoiceOf("x9"))
        assertNull(subChoiceOf("t"))
    }
}
