package com.example.movienight.tv.ui

import com.example.movienight.tv.api.AiGuessOut
import com.example.movienight.tv.api.Api
import com.example.movienight.tv.api.SearchOut
import com.example.movienight.tv.api.readJson
import okhttp3.OkHttpClient
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotSame
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test

/** Search's "Best guess" row: when it is asked, where it goes, and the answers it reads. */
class BestGuessTest {
    /** Words said into the mic are asked about at once; typed ones after a pause. */
    @Test fun saidWordsAreAskedAtOnceTypedOnesAfterAPause() {
        assertEquals(0L, BestGuess.pauseMs(said = true))
        assertEquals(BestGuess.TYPED_PAUSE_MS, BestGuess.pauseMs(said = false))
        assertTrue(BestGuess.TYPED_PAUSE_MS >= 1000)
    }

    /** A letter typed is not "in one go"; dictated or pasted words are. */
    @Test fun wordsPutInWholeCountAsSaid() {
        assertFalse(BestGuess.inOneGo("kids with", "kids with "))
        assertFalse(BestGuess.inOneGo("kids with", "kids wit"))
        assertFalse(BestGuess.inOneGo("", "k"))
        assertTrue(BestGuess.inOneGo("", "kids with a treasure map"))
        assertTrue(BestGuess.inOneGo("kids", "kids with a map"))
    }

    /** On top while at the keys; below the title rows once in the results. */
    @Test fun theRowGoesOnTopUnlessTheFocusIsInTheResults() {
        assertTrue(BestGuess.onTop(inResults = false))
        assertFalse(BestGuess.onTop(inResults = true))
        assertEquals(listOf("ai", "lib", "tmdb"), BestGuess.rows(guess = true, onTop = true, library = true, tmdb = true))
        assertEquals(listOf("lib", "tmdb", "ai"), BestGuess.rows(guess = true, onTop = false, library = true, tmdb = true))
        assertEquals(listOf("lib", "tmdb"), BestGuess.rows(guess = false, onTop = true, library = true, tmdb = true))
        assertEquals(listOf("ai", "tmdb"), BestGuess.rows(guess = true, onTop = true, library = false, tmdb = true))
        assertEquals(listOf("ai"), BestGuess.rows(guess = true, onTop = false, library = false, tmdb = false))
    }

    /** The server's answers as it sends them (internal/rw/search): the hint
     * in the normal results, and the guess with its cards and reasons. */
    @Test fun theServersAnswersRead() {
        assertTrue(readJson<SearchOut>("""{"library":[],"tmdb":[],"people":[],"ai":true,"first":"tmdb","more":{}}""").ai)
        assertFalse(readJson<SearchOut>("""{"library":[],"tmdb":[]}""").ai)
        val g = readJson<AiGuessOut>(
            """{"enabled":true,"matches":[{"card":{"key":"movie:286217","media_type":"movie","tmdb_id":286217,"title":"The Martian",""" +
                """"year":2015,"poster":"/p.jpg","in_library":true,"watched":0},"why":"stranded on Mars, grows potatoes"}],"note":null}""",
        )
        assertEquals("The Martian", g.matches.single().card.title)
        assertEquals("stranded on Mars, grows potatoes", g.matches.single().why)
        val none = readJson<AiGuessOut>("""{"enabled":true,"matches":[],"note":"The AI had no guess for this description."}""")
        assertTrue(none.matches.isEmpty())
        assertEquals("The AI had no guess for this description.", none.note)
    }

    /** The guess's client: the same connections, its own dispatcher (a guess
     * waiting never takes a place the next search or a poster needs), and
     * a read timeout as long as the server lets the model think. */
    @Test fun theGuessHasItsOwnDispatcherOnTheSameConnections() {
        val base = OkHttpClient()
        val slow = Api.slowClient(base)
        assertNotSame(base.dispatcher, slow.dispatcher)
        assertSame(base.connectionPool, slow.connectionPool)
        assertEquals(190_000, slow.readTimeoutMillis)
    }
}
