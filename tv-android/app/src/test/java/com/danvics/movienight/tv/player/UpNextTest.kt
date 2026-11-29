package com.example.movienight.tv.player

import com.example.movienight.tv.api.WatchSegment
import com.example.movienight.tv.api.WatchTrack
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class UpNextTest {
    private val min22 = 22 * 60_000L

    @Test fun atTheCreditsWhenMarked() {
        val s = listOf(WatchSegment("intro", 30.0, 90.0), WatchSegment("credits", 1260.0, 1320.0))
        assertEquals(1_260_000L, upNextAtMs(min22, s, hasNext = true))
    }

    @Test fun anOpeningCreditsMarkDoesNotCount() {
        val s = listOf(WatchSegment("credits", 20.0, 80.0))
        assertEquals(min22 - UP_NEXT_BEFORE_END_MS, upNextAtMs(min22, s, hasNext = true))
    }

    @Test fun thirtySecondsBeforeTheEndOtherwise() {
        assertEquals(min22 - 30_000, upNextAtMs(min22, emptyList(), hasNext = true))
    }

    @Test fun nothingForAFilmTheLastEpisodeOrAnUnknownLength() {
        assertNull(upNextAtMs(min22, emptyList(), hasNext = false))
        assertNull(upNextAtMs(0, emptyList(), hasNext = true))
    }

    @Test fun theNextEpisodeKeepsTheAudioLanguage() {
        val tracks = listOf(WatchTrack(1, "English", language = "eng"), WatchTrack(2, "Deutsch", language = "ger"))
        assertEquals(2, sameLanguageAudio(tracks, "GER"))
        assertNull(sameLanguageAudio(tracks, "fra"))
        assertNull(sameLanguageAudio(tracks, null))
    }

    @Test fun episodeCodes() {
        assertEquals("S02E01", episodeCode(2, 1))
        assertEquals("S10E12", episodeCode(10, 12))
    }
}
