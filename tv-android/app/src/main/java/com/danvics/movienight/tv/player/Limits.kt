package com.example.movienight.tv.player

import java.io.InputStream

/** The largest subtitle file read: a feature film's ASS file with heavy
 * styling is about 1 MB; anything near this is not a subtitle file, and
 * reading it whole would take the TV's memory. */
const val SUBTITLE_MAX_BYTES = 10 * 1024 * 1024

/**
 * Reads [input] whole when it is at most [limit] bytes, else null (without
 * reading past the limit). Used for subtitle files, whose size the server
 * may not say beforehand.
 */
fun readAtMost(input: InputStream, limit: Int): ByteArray? {
    val out = java.io.ByteArrayOutputStream()
    val buf = ByteArray(64 * 1024)
    var total = 0
    while (true) {
        val n = input.read(buf)
        if (n < 0) return out.toByteArray()
        total += n
        if (total > limit) return null
        out.write(buf, 0, n)
    }
}
