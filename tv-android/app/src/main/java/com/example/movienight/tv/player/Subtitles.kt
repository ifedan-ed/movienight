package com.example.movienight.tv.player

import androidx.annotation.OptIn
import androidx.media3.common.C
import androidx.media3.common.text.Cue
import androidx.media3.common.util.UnstableApi
import androidx.media3.extractor.text.CuesWithTiming
import androidx.media3.extractor.text.SubtitleParser
import androidx.media3.extractor.text.ssa.SsaParser
import androidx.media3.extractor.text.subrip.SubripParser
import androidx.media3.extractor.text.webvtt.WebvttParser

/**
 * A subtitle file's lines, timed on the file's own clock, and which of them
 * are on screen at a given second.
 *
 * The player draws text subtitles itself rather than through Media3's
 * side-loaded tracks: the lines are chosen from the player's position on
 * every tick (playing, paused, after a seek or a fresh stream from the same
 * second), with the delay applied here, which Media3's text output has no
 * setting for. Media3's own parsers read the files (WebVTT, ASS with its
 * styles, SubRip), so the lines look as they did.
 */
@OptIn(UnstableApi::class)
class SubtitleTrack(private val lines: List<CuesWithTiming>) {
    private val index = CueIndex(
        LongArray(lines.size) { lines[it].startTimeUs },
        LongArray(lines.size) { lines[it].endTimeUs.let { e -> if (e == C.TIME_UNSET) Long.MAX_VALUE else e } },
    )

    val size: Int get() = lines.size

    /** The cues on screen at `positionUs` with `delayUs` (positive shows the lines later). */
    fun at(positionUs: Long, delayUs: Long): List<Cue> {
        val on = index.active(positionUs - delayUs)
        if (on.isEmpty()) return emptyList()
        return on.flatMap { lines[it].cues }
    }

    companion object {
        /** Parses a file by its kind: "ass" (styled), SubRip by its name, else WebVTT. */
        fun parse(bytes: ByteArray, kind: String?, url: String?): SubtitleTrack {
            val path = url?.substringBefore('?')?.lowercase().orEmpty()
            val parser: SubtitleParser = when {
                kind == "ass" || path.endsWith(".ass") || path.endsWith(".ssa") -> SsaParser()
                path.endsWith(".srt") -> SubripParser()
                else -> WebvttParser()
            }
            val lines = ArrayList<CuesWithTiming>()
            parser.parse(bytes, SubtitleParser.OutputOptions.allCues()) { lines.add(it) }
            lines.sortBy { it.startTimeUs }
            return SubtitleTrack(lines)
        }
    }
}

/**
 * Which lines are on screen at a moment, from their start and end times
 * (microseconds, sorted by start). WebVTT and SubRip come from Media3's
 * parsers as spans that never overlap; ASS lines can, so from the latest
 * line that started, earlier ones are checked too, up to [maxOverlap] back
 * (lines last seconds, so a handful covers any real file). Plain arrays:
 * this runs on every tick and is tested without Android.
 */
class CueIndex(private val starts: LongArray, private val ends: LongArray, private val maxOverlap: Int = 12) {
    init { require(starts.size == ends.size) }

    /** The indices of the lines showing at t, in file order. */
    fun active(t: Long): List<Int> {
        var i = upperBound(t) - 1
        if (i < 0) return emptyList()
        val out = ArrayList<Int>(2)
        var walked = 0
        while (i >= 0 && walked < maxOverlap) {
            if (t < ends[i]) out.add(0, i)
            i--; walked++
        }
        return out
    }

    /** The first index whose start is after t (binary search). */
    private fun upperBound(t: Long): Int {
        var lo = 0; var hi = starts.size
        while (lo < hi) {
            val mid = (lo + hi) ushr 1
            if (starts[mid] <= t) lo = mid + 1 else hi = mid
        }
        return lo
    }
}
