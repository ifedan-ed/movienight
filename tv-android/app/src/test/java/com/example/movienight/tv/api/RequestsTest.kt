package com.example.movienight.tv.api

import kotlinx.serialization.encodeToString
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

/** Show requests as the server takes them (public/docs/requests.md). */
class RequestsTest {
    @Test fun theBodyNamesOnlyWhatIsAsked() {
        assertEquals("""{"episodes":[{"season":1,"episode":3}]}""", json.encodeToString(ShowRequestIn(episodes = listOf(EpisodeMark(1, 3)))))
        assertEquals("""{"seasons":[2]}""", json.encodeToString(ShowRequestIn(seasons = listOf(2))))
        assertEquals("""{}""", json.encodeToString(ShowRequestIn()))
    }

    @Test fun aSeasonSaysWhatIsAskedAndWhetherThisProfileMayAsk() {
        val s = readJson<SeasonOut>("""{"number":1,"can_request":true,"episodes":[
            {"number":1,"name":"Pilot","in_library":true},
            {"number":2,"name":"Two","in_library":false,"request":"pending"},
            {"number":3,"name":"Three","in_library":false,"request":null}]}""")
        assertEquals(true, s.canRequest)
        assertEquals(listOf(null, "pending", null), s.episodes.map { it.request })
        // An older server: no can_request, nothing to offer.
        assertEquals(false, readJson<SeasonOut>("""{"number":1,"episodes":[]}""").canRequest)
    }

    @Test fun theAnswerCarriesEachEpisodesStatus() {
        val e = readJson<EpisodeRequestState>("""{"season":1,"episode":3,"request":"approval"}""")
        assertEquals("approval", e.request)
        assertNull(readJson<EpisodeRequestState>("""{"season":1,"episode":3}""").request)
    }
}
