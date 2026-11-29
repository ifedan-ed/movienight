package com.example.movienight.tv.player

import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.ByteArrayInputStream
import java.io.InputStream

class LimitsTest {
    @Test fun smallFilesAreReadWhole() {
        val data = ByteArray(200_000) { (it % 251).toByte() }
        assertArrayEquals(data, readAtMost(ByteArrayInputStream(data), 200_000))
        assertArrayEquals(ByteArray(0), readAtMost(ByteArrayInputStream(ByteArray(0)), 10))
    }

    @Test fun pastTheLimitIsRefusedWithoutReadingItAll() {
        assertNull(readAtMost(ByteArrayInputStream(ByteArray(11)), 10))
        // An endless answer: stops soon after the limit.
        var read = 0L
        val endless = object : InputStream() {
            override fun read(): Int { read++; return 1 }
            override fun read(b: ByteArray, off: Int, len: Int): Int { read += len; return len }
        }
        assertNull(readAtMost(endless, SUBTITLE_MAX_BYTES))
        assertTrue(read < SUBTITLE_MAX_BYTES + 128 * 1024)
    }
}
