package com.example.movienight.tv.player

import android.content.Context
import android.media.MediaCodecList
import androidx.annotation.OptIn
import androidx.media3.common.C
import androidx.media3.common.util.UnstableApi
import androidx.media3.exoplayer.audio.AudioCapabilities
import com.example.movienight.tv.api.WatchCaps
import com.example.movienight.tv.api.WatchTrack

/**
 * What this TV plays without the server converting anything, in the
 * server's vocabulary (POST /watch `caps`). The server then sends the file
 * as it is when its container, its picture and its default sound are all
 * listed (server/internal/media/plan, Decide), copies the streams into HLS
 * when only something else is the problem, and converts only what isn't
 * listed: a TV that decodes HEVC gets HEVC, and one connected to an AV
 * receiver gets AC-3, E-AC-3, DTS and TrueHD untouched (passthrough).
 *
 * MKV is played as the file, as the phone app's mpv plays it: Media3 has
 * its own Matroska reader, so a play starts at once, with no ffmpeg run on
 * the media service and no first segment to wait for. Media3 reads an
 * MKV's index (cues) from the end of the file when the file's head points
 * to it, which every muxer in use writes, so seeks land where asked. A
 * file without an index can't seek at all: PlaySession sees that and asks
 * the server for HLS instead ([withoutFiles]).
 *
 * What still goes through the server: a picture subtitle (burnt in), a
 * default sound this TV can't decode or pass through (converted to AAC in
 * HLS), and another audio track this TV can't play ([playsHere]).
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
    // through. They matter for an MKV played as the file (MP4, WebM and
    // HLS segments hold neither DTS nor TrueHD, so for those the server
    // converts them). DTS-HD has no name of its own in the server's
    // vocabulary ("dts"); Media3 reads it from an MKV as DTS.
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
        val audioOut = AudioCapabilities.getCapabilities(context)
        val passthrough = PASSTHROUGH.filter { audioOut.supportsEncoding(it.second) }.map { it.first }
        return from(decoders, passthrough, audioOut.maxChannelCount)
    }

    /**
     * The caps from what was found: [decoders] (MIME types of the TV's
     * decoders), [passthrough] (server codec names the audio output takes
     * as a bitstream) and the output's channel count. Apart from [of] so
     * the rule is tested without a TV.
     */
    fun from(decoders: Set<String>, passthrough: List<String>, maxChannels: Int): WatchCaps {
        val video = VIDEO.filter { it.second in decoders }.map { it.first }.ifEmpty { listOf("h264") }
        // AAC is always there (every Android TV decodes it); the rest as found.
        val audio = (listOf("aac") + AUDIO.filter { it.second in decoders }.map { it.first } + passthrough).distinct()
        return WatchCaps(
            directContainers = CONTAINERS,
            directVideo = video,
            directAudio = audio,
            hlsVideo = video,
            hlsAudio = audio,
            // Surround only when it can reach a receiver as it is, or the TV mixes it down itself.
            audioChannels = if (passthrough.isNotEmpty()) 8 else maxChannels.coerceAtLeast(2),
        )
    }

    /** Every container of the server's vocabulary: Media3 reads all three as files. */
    val CONTAINERS = listOf("mp4", "webm", "mkv")
}

/**
 * The same caps with no container played as a file: the server sends HLS
 * whatever the file is. For the rest of a play whose file can't seek (an
 * MKV or WebM written without an index), where HLS on the file's own clock
 * seeks exactly (HlsTimeline.kt).
 */
fun WatchCaps.withoutFiles(): WatchCaps = copy(directContainers = emptyList())

/**
 * Whether one of a file's audio tracks plays on this TV as it is, so that
 * picking it in a file played as it is only switches tracks here. One that
 * doesn't (DTS without a receiver that takes it, say) needs a stream from
 * the server that carries it converted. A track whose codec the server
 * didn't name is not assumed to play.
 */
fun playsHere(track: WatchTrack, caps: WatchCaps): Boolean = track.codec.isNotEmpty() && track.codec in caps.directAudio
