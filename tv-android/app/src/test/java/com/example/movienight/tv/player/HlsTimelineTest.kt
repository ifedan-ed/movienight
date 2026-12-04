package com.example.movienight.tv.player

import androidx.media3.common.util.TimestampAdjuster
import org.junit.Assert.assertEquals
import org.junit.Test

/**
 * The subtitle sync bug in numbers. Segment 29 of Reno 911! S01E09 (a
 * keyframe every 4.004 s) starts at 172.172 s, but the media service's
 * playlist lists every segment as 6 s, so it says 174.000 s.
 */
class HlsTimelineTest {
    private val firstFrameUs = 172_172_000L
    private val playlistUs = 174_000_000L

    @Test fun media3sSharedAdjusterShiftsThePictureToThePlaylistTime() {
        // What HlsMediaChunk does with the first segment after a start,
        // resume or seek outside the buffer.
        val shared = TimestampAdjuster(TimestampAdjuster.MODE_SHARED)
        shared.sharedInitializeOrWait(true, playlistUs, 0)
        assertEquals(playlistUs, shared.adjustSampleTimestamp(firstFrameUs))
        // Every later frame moves by the same 1.828 s: the subtitles (timed
        // on the file) run 1.8 s ahead of the speech.
        assertEquals(200_000_000L + 1_828_000L, shared.adjustSampleTimestamp(200_000_000L))
    }

    @Test fun theFileClockKeepsEveryFrameAtItsOwnTime() {
        // What FileClockHlsExtractorFactory hands each segment reader.
        val own = TimestampAdjuster(TimestampAdjuster.MODE_NO_OFFSET)
        assertEquals(firstFrameUs, own.adjustSampleTimestamp(firstFrameUs))
        assertEquals(200_000_000L, own.adjustSampleTimestamp(200_000_000L))
    }
}
