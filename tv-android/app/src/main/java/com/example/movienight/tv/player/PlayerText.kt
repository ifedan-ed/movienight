package com.example.movienight.tv.player

import java.util.Locale

// The words and numbers the player shows: times, the badges, the episode
// line. Plain functions of plain values, so they are tested without a TV
// (app/src/test/.../PlayerTextTest.kt).

/** 1:02:03 or 2:03. */
fun clock(ms: Long): String {
    val s = (ms / 1000).coerceAtLeast(0)
    val h = s / 3600; val m = (s % 3600) / 60; val sec = s % 60
    return if (h > 0) "%d:%02d:%02d".format(h, m, sec) else "%d:%02d".format(m, sec)
}

/** The time left at this speed, in wall-clock milliseconds. */
fun leftMs(positionMs: Long, durationMs: Long, speed: Float): Long =
    if (durationMs <= 0) 0 else ((durationMs - positionMs).coerceAtLeast(0) / speed.coerceAtLeast(0.1f)).toLong()

/** How far one press of left or right moves the seek preview: 10 s, then
 * 30 s once the key has been held a moment, then a minute (a long film is
 * crossed in seconds, a nudge stays a nudge). */
fun scrubStepS(repeats: Int): Int = when {
    repeats < 4 -> 10
    repeats < 12 -> 30
    else -> 60
}

/** The picture's size as a TV names it, from the decoded width and height
 * (a 1920 x 800 scope film is still 1080p). */
fun resolutionBadge(width: Int, height: Int): String? = when {
    width <= 0 || height <= 0 -> null
    width >= 3200 || height >= 1800 -> "4K"
    width >= 1800 || height >= 1000 -> "1080p"
    width >= 1200 || height >= 700 -> "720p"
    height >= 560 -> "576p"
    else -> "SD"
}

/** HDR from the stream's type and colour transfer (Media3's C.COLOR_TRANSFER_*: 6 is ST 2084, 7 is HLG). */
fun hdrBadge(mime: String?, colorTransfer: Int): String? = when {
    mime == "video/dolby-vision" -> "Dolby Vision"
    colorTransfer == 6 -> "HDR10"
    colorTransfer == 7 -> "HLG"
    else -> null
}

/** The sound's format, as a receiver's display names it. */
fun audioCodecName(mime: String?): String? = when (mime) {
    "audio/ac3" -> "Dolby Digital"
    "audio/eac3" -> "Dolby Digital+"
    "audio/eac3-joc" -> "Dolby Atmos"
    "audio/ac4" -> "Dolby AC-4"
    "audio/true-hd" -> "TrueHD"
    "audio/vnd.dts" -> "DTS"
    "audio/vnd.dts.hd", "audio/vnd.dts.hd;profile=lbr" -> "DTS-HD"
    "audio/vnd.dts.uhd;profile=p2" -> "DTS:X"
    "audio/mp4a-latm" -> "AAC"
    "audio/opus" -> "Opus"
    "audio/flac" -> "FLAC"
    "audio/mpeg" -> "MP3"
    "audio/vorbis" -> "Vorbis"
    "audio/raw" -> "PCM"
    null -> null
    else -> mime.substringAfter('/').uppercase(Locale.ROOT)
}

/** 2.0, 5.1, 7.1. */
fun channelsName(n: Int): String? = when (n) {
    in Int.MIN_VALUE..0 -> null
    1 -> "Mono"
    2 -> "2.0"
    3 -> "2.1"
    6 -> "5.1"
    7 -> "6.1"
    8 -> "7.1"
    else -> "$n ch"
}

fun videoCodecName(mime: String?): String? = when (mime) {
    "video/avc" -> "H.264"
    "video/hevc" -> "HEVC"
    "video/dolby-vision" -> "Dolby Vision"
    "video/av01" -> "AV1"
    "video/x-vnd.on2.vp9" -> "VP9"
    "video/mpeg2" -> "MPEG-2"
    "video/mp4v-es" -> "MPEG-4"
    null -> null
    else -> mime.substringAfter('/').uppercase(Locale.ROOT)
}

/** A language code from a track ("eng", "pt-BR") in English words. */
fun languageName(code: String?): String? {
    if (code.isNullOrBlank() || code == "und") return null
    val name = Locale.forLanguageTag(code).getDisplayLanguage(Locale.ENGLISH)
    return name.ifBlank { code.uppercase(Locale.ROOT) }
}

/** What the title line shows. An episode's watch title is
 * "Show · S01E02 · Episode name"; a film's is its name. */
data class TitleLines(val title: String, val code: String?, val episode: String?)

fun titleLines(watchTitle: String): TitleLines {
    val parts = watchTitle.split(" · ")
    return if (parts.size >= 3 && Regex("S\\d+E\\d+").matches(parts[1])) {
        TitleLines(parts[0], parts[1], parts.drop(2).joinToString(" · "))
    } else {
        TitleLines(watchTitle, null, null)
    }
}

/** 2 h 4 min, 54 min. */
fun runtimeName(minutes: Int?): String? = when {
    minutes == null || minutes <= 0 -> null
    minutes < 60 -> "$minutes min"
    minutes % 60 == 0 -> "${minutes / 60} h"
    else -> "${minutes / 60} h ${minutes % 60} min"
}

/** +0.3 s, −1.2 s, 0.0 s. */
fun signedSeconds(s: Double): String = when {
    s > 0.0001 -> "+%.1f s".format(Locale.ROOT, s)
    s < -0.0001 -> "−%.1f s".format(Locale.ROOT, -s)
    else -> "0.0 s"
}
