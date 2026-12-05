package com.example.movienight.tv.player

import com.example.movienight.tv.api.WatchTrack
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class CapsTest {
    // What the Android TV emulator has: software H.264, HEVC, VP8/9, AV1 and
    // the usual software audio decoders; no AC-3, no passthrough.
    private val emulator = setOf("video/avc", "video/hevc", "video/x-vnd.on2.vp9", "video/x-vnd.on2.vp8", "video/av01",
        "audio/mp4a-latm", "audio/mpeg", "audio/opus", "audio/flac", "audio/vorbis")

    @Test fun mkvIsPlayedAsTheFile() {
        val c = Caps.from(emulator, emptyList(), 2)
        assertEquals(listOf("mp4", "webm", "mkv"), c.directContainers)
    }

    @Test fun onlyWhatTheTvDecodesOrPassesThroughIsListed() {
        val c = Caps.from(emulator, emptyList(), 2)
        assertEquals(listOf("aac", "mp3", "opus", "flac", "vorbis"), c.directAudio)
        assertFalse("dts" in c.directAudio)
        assertFalse("truehd" in c.directAudio)
        assertEquals(2, c.audioChannels)
        // A TV on a receiver that takes DTS and TrueHD: both as they are, surround.
        val r = Caps.from(emulator + setOf("audio/ac3", "audio/eac3"), listOf("ac3", "eac3", "dts", "truehd"), 2)
        assertEquals(listOf("aac", "mp3", "opus", "flac", "vorbis", "ac3", "eac3", "dts", "truehd"), r.directAudio)
        assertEquals(8, r.audioChannels)
    }

    @Test fun aTvWithNoKnownVideoDecoderStillSaysH264() {
        assertEquals(listOf("h264"), Caps.from(setOf("audio/mp4a-latm"), emptyList(), 2).directVideo)
    }

    @Test fun aFileThatCannotSeekAsksForHlsOnly() {
        val c = Caps.from(emulator, emptyList(), 6).withoutFiles()
        assertEquals(emptyList<String>(), c.directContainers)
        // Everything else stays, so HLS still copies what the TV plays.
        assertEquals(Caps.from(emulator, emptyList(), 6).hlsAudio, c.hlsAudio)
        assertEquals(6, c.audioChannels)
    }

    @Test fun anAudioTrackPlaysHereOnlyWhenTheTvTakesItsCodec() {
        val c = Caps.from(emulator, emptyList(), 2)
        assertTrue(playsHere(WatchTrack(index = 2, label = "English", codec = "aac"), c))
        assertFalse(playsHere(WatchTrack(index = 3, label = "English", codec = "eac3"), c))
        assertFalse(playsHere(WatchTrack(index = 4, label = "English", codec = "dts"), c))
        // A track the server named no codec for is not assumed to play.
        assertFalse(playsHere(WatchTrack(index = 5, label = "English"), c))
    }
}
