package com.example.movienight.tv.player

import com.example.movienight.tv.attempt
import android.net.Uri
import android.util.Log
import androidx.annotation.OptIn
import androidx.media3.common.C
import androidx.media3.common.Format
import androidx.media3.common.util.TimestampAdjuster
import androidx.media3.common.util.UnstableApi
import androidx.media3.exoplayer.analytics.PlayerId
import androidx.media3.exoplayer.hls.DefaultHlsExtractorFactory
import androidx.media3.exoplayer.hls.HlsExtractorFactory
import androidx.media3.exoplayer.hls.HlsMediaChunkExtractor
import androidx.media3.extractor.ExtractorInput
import androidx.media3.extractor.ExtractorOutput
import androidx.media3.extractor.TrackOutput

/**
 * HLS from Movie Night's own media service, read on the file's own clock.
 *
 * Why: the media service lists every segment as exactly six seconds
 * (engine.Playlist), but a remux (the picture copied, not encoded again)
 * can only cut at the file's own keyframes, so segment 29 of a file with a
 * keyframe every 4 s starts at 172.2 s, not at the 174.0 s the playlist
 * says. The segments themselves carry the true times (ffmpeg's -copyts and
 * frag_discont, server/internal/media/engine/ffargs.go). Media3's default
 * places the first segment it reads after a start, a resume or a seek
 * outside the buffer at the playlist's time, shifting picture and sound by
 * the difference (up to a keyframe interval), while the subtitles keep the
 * file's time: the "subtitles out of sync after a pause" the owner saw (a
 * pause, then a jump back, or leaving and resuming). Media3 keeps no back
 * buffer, so every jump back reads a new first segment and a new shift.
 *
 * Here every segment reader gets an adjuster that leaves timestamps as they
 * are: the player's position is the file's own time, wherever playback
 * started, so the subtitles (timed on the file), chapters, skip-intro marks
 * and the resume point all line up. Only for the media service's streams:
 * Jellyfin's HLS is left to Media3's default.
 *
 * In test builds (BuildConfig.E2E) each new reader logs, under the tag
 * mn-sync, the time of its first frame and where the playlist puts it: the
 * gap Media3's default would have shifted the picture by.
 */
@OptIn(UnstableApi::class)
class FileClockHlsExtractorFactory(private val log: Boolean) : HlsExtractorFactory {
    private val inner = DefaultHlsExtractorFactory()

    override fun createExtractor(
        uri: Uri,
        format: Format,
        muxedCaptionFormats: List<Format>?,
        timestampAdjuster: TimestampAdjuster,
        responseHeaders: Map<String, List<String>>,
        sniffingExtractorInput: ExtractorInput,
        playerId: PlayerId,
    ): HlsMediaChunkExtractor {
        val own = TimestampAdjuster(TimestampAdjuster.MODE_NO_OFFSET)
        val made = inner.createExtractor(uri, format, muxedCaptionFormats, own, responseHeaders, sniffingExtractorInput, playerId)
        return if (log) Logged(made, timestampAdjuster, uri.lastPathSegment.orEmpty()) else made
    }

    /**
     * A test build's reader: logs the first video frame's own time beside
     * the playlist's time for its segment. The reader is made while the
     * init segment loads, before Media3 has said where the playlist puts
     * the first media segment; by the first frame it has (on this loading
     * thread), and Media3's shared adjuster hands that time back for a
     * sample at 0. Only test builds ask it: release builds never touch the
     * shared adjuster, which nothing of these streams reads.
     */
    private class Logged(
        private val inner: HlsMediaChunkExtractor,
        private val shared: TimestampAdjuster,
        private val name: String,
    ) : HlsMediaChunkExtractor by inner {
        override fun init(extractorOutput: ExtractorOutput) {
            inner.init(object : ExtractorOutput by extractorOutput {
                override fun track(id: Int, type: Int): TrackOutput {
                    val out = extractorOutput.track(id, type)
                    if (type != C.TRACK_TYPE_VIDEO) return out
                    return object : TrackOutput by out {
                        var logged = false
                        override fun sampleMetadata(timeUs: Long, flags: Int, size: Int, offset: Int, cryptoData: TrackOutput.CryptoData?) {
                            if (!logged) {
                                logged = true
                                val playlistUs = attempt { shared.adjustSampleTimestamp(0) }.getOrDefault(C.TIME_UNSET)
                                Log.i("mn-sync", if (playlistUs == C.TIME_UNSET) "reader from $name: first frame at %.3f s, its own time, kept".format(timeUs / 1e6)
                                    else "reader from $name: first frame at %.3f s, its own time, kept; the playlist puts it at %.3f s (Media3's default would shift the picture %+.3f s)"
                                        .format(timeUs / 1e6, playlistUs / 1e6, (playlistUs - timeUs) / 1e6))
                            }
                            out.sampleMetadata(timeUs, flags, size, offset, cryptoData)
                        }
                    }
                }
            })
        }
    }
}
