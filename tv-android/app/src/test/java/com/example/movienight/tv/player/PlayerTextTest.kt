package com.example.movienight.tv.player

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class PlayerTextTest {
    @Test fun clockReadsHoursOnlyWhenThereAreSome() {
        assertEquals("0:00", clock(0))
        assertEquals("2:03", clock(123_400))
        assertEquals("1:02:03", clock(3_723_000))
        assertEquals("0:00", clock(-5))
    }

    @Test fun timeLeftFollowsTheSpeed() {
        assertEquals(60_000L, leftMs(0, 60_000, 1f))
        assertEquals(30_000L, leftMs(0, 60_000, 2f))
        assertEquals(0L, leftMs(70_000, 60_000, 1f))
        assertEquals(0L, leftMs(0, 0, 1f))
    }

    @Test fun aHeldKeyScrubsFaster() {
        assertEquals(10, scrubStepS(0))
        assertEquals(30, scrubStepS(4))
        assertEquals(60, scrubStepS(20))
    }

    @Test fun resolutionIsNamedByEitherSide() {
        assertEquals("1080p", resolutionBadge(1920, 800))   // a scope film
        assertEquals("4K", resolutionBadge(3840, 1606))
        assertEquals("720p", resolutionBadge(1280, 534))
        assertEquals("SD", resolutionBadge(720, 480))
        assertNull(resolutionBadge(0, 0))
    }

    @Test fun hdrFromTheTransfer() {
        assertEquals("HDR10", hdrBadge("video/hevc", 6))
        assertEquals("HLG", hdrBadge("video/hevc", 7))
        assertEquals("Dolby Vision", hdrBadge("video/dolby-vision", 6))
        assertNull(hdrBadge("video/avc", 3))
    }

    @Test fun soundNames() {
        assertEquals("Dolby Digital", audioCodecName("audio/ac3"))
        assertEquals("Dolby Atmos", audioCodecName("audio/eac3-joc"))
        assertEquals("AAC", audioCodecName("audio/mp4a-latm"))
        assertEquals("5.1", channelsName(6))
        assertEquals("2.0", channelsName(2))
        assertNull(channelsName(0))
    }

    @Test fun episodeTitlesSplit() {
        val t = titleLines("Reno 911! · S01E09 · Garcia's Anniversary")
        assertEquals("Reno 911!", t.title)
        assertEquals("S01E09", t.code)
        assertEquals("Garcia's Anniversary", t.episode)
        // A film whose own name has the separator stays whole.
        assertEquals(TitleLines("Love · Death", null, null), titleLines("Love · Death"))
    }

    @Test fun delaysAreSigned() {
        assertEquals("+0.3 s", signedSeconds(0.3))
        assertEquals("−1.2 s", signedSeconds(-1.2))
        assertEquals("0.0 s", signedSeconds(0.0))
    }

    @Test fun runtimes() {
        assertEquals("54 min", runtimeName(54))
        assertEquals("2 h", runtimeName(120))
        assertEquals("2 h 4 min", runtimeName(124))
        assertNull(runtimeName(null))
    }
}
