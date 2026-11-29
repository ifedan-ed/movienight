package com.example.movienight.tv.player

import com.example.movienight.tv.api.WatchSegment
import com.example.movienight.tv.api.WatchTrack

/** Without a credits mark, Up next shows this long before the end. */
const val UP_NEXT_BEFORE_END_MS = 30_000L

/** The Up next card's countdown before the next episode plays by itself. */
const val UP_NEXT_COUNTDOWN_S = 10

/**
 * When the Up next card shows, in milliseconds, or null for none (a film,
 * a show's last episode, or a length not known yet): at the credits when
 * the file or Jellyfin marks them (the last credits mark past the middle,
 * so an opening-credits mark never counts), else [UP_NEXT_BEFORE_END_MS]
 * before the end.
 */
fun upNextAtMs(durationMs: Long, segments: List<WatchSegment>, hasNext: Boolean): Long? {
    if (!hasNext || durationMs <= 0) return null
    val credits = segments.filter { it.kind == "credits" }.map { (it.startS * 1000).toLong() }
        .filter { it > durationMs / 2 && it < durationMs }.maxOrNull()
    return credits ?: (durationMs - UP_NEXT_BEFORE_END_MS).coerceAtLeast(0)
}

/** The next episode's audio track in the language that was playing; null keeps the server's pick. */
fun sameLanguageAudio(tracks: List<WatchTrack>, language: String?): Int? {
    if (language.isNullOrEmpty()) return null
    return tracks.firstOrNull { it.language.equals(language, ignoreCase = true) }?.index
}

/** "S02E01", as the card names the next episode. */
fun episodeCode(season: Int, episode: Int): String = "S%02dE%02d".format(season, episode)

/** What the next episode starts with: the audio language that was playing. */
data class Carry(val audioLanguage: String?)
