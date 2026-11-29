package com.example.movienight.tv.player

import android.content.Context
import android.media.MediaCodecList
import androidx.annotation.OptIn
import androidx.media3.common.C
import androidx.media3.common.util.UnstableApi
import androidx.media3.exoplayer.audio.AudioCapabilities
import com.example.movienight.tv.api.WatchCaps

/**
 * What this TV plays without the server converting anything, in the
 * server's vocabulary (POST /watch `caps`). The server then sends the file
 * as it is when everything in it is listed, copies the streams into HLS
 * when only the container is the problem (MKV), and converts only what
 * isn't listed: a TV that decodes HEVC gets HEVC, and one connected to an
 * AV receiver gets AC-3 and E-AC-3 untouched (passthrough). MKV stays
 * HLS on purpose: Media3 seeks badly in MKV files whose index (cues) is
 * at the end, and HLS on the file's own clock (HlsTimeline.kt) seeks
 * exactly.
 *
 * Read from the TV itself: its decoders (MediaCodecList) and what its audio
 * output takes as a bitstream (Media3's AudioCapabilities). Nothing is
 * listed that this TV could not play, so the server never sends something
 * that stays silent or black.
 */
@OptIn(UnstableApi::class)
object Caps {
    // The server's codec names and the decoder types that play them.
    private val VIDEO = listOf(
        "h264" to "video/avc",
        "hevc" to "video/hevc",
        "av1" to "video/av01",
        "vp9" to "video/x-vnd.on2.vp9",
        "vp8" to "video/x-vnd.on2.vp8",
    )
    private val AUDIO = listOf(
        "aac" to "audio/mp4a-latm",
        "mp3" to "audio/mpeg",
        "opus" to "audio/opus",
        "flac" to "audio/flac",
        "vorbis" to "audio/vorbis",
        "ac3" to "audio/ac3",
        "eac3" to "audio/eac3",
    )
    // Formats an AV receiver can take as they are, when the TV passes them
    // through. The server takes "dts" and "truehd" in caps since it plays
    // MKV files as they are for the phone; for this TV they only matter for
    // a file it plays as it is: MP4 and WebM hold neither, and HLS segments
    // (fMP4) carry neither, so the server converts them for the TV today.
    // DTS-HD has no name of its own in the server's vocabulary ("dts").
    private val PASSTHROUGH = listOf(
        "ac3" to C.ENCODING_AC3,
        "eac3" to C.ENCODING_E_AC3,
        "dts" to C.ENCODING_DTS,
        "truehd" to C.ENCODING_DOLBY_TRUEHD,
    )

    fun of(context: Context): WatchCaps {
        val decoders = MediaCodecList(MediaCodecList.REGULAR_CODECS).codecInfos
            .filter { !it.isEncoder }
            .flatMap { it.supportedTypes.map(String::lowercase) }
            .toSet()
        val video = VIDEO.filter { it.second in decoders }.map { it.first }
        val audioOut = AudioCapabilities.getCapabilities(context)
        val passthrough = PASSTHROUGH.filter { audioOut.supportsEncoding(it.second) }.map { it.first }
        // AAC is always there (every Android TV decodes it); the rest as found.
        val audio = (listOf("aac") + AUDIO.filter { it.second in decoders }.map { it.first } + passthrough).distinct()
        return WatchCaps(
            // The server's vocabulary has only these two as containers; an
            // MKV is copied into HLS (cheap, no conversion).
            directContainers = listOf("mp4", "webm"),
            directVideo = video.ifEmpty { listOf("h264") },
            directAudio = audio,
            hlsVideo = video.ifEmpty { listOf("h264") },
            hlsAudio = audio,
            // Surround only when it can reach a receiver as it is, or the TV mixes it down itself.
            audioChannels = if (passthrough.isNotEmpty()) 8 else audioOut.maxChannelCount.coerceAtLeast(2),
        )
    }
}
