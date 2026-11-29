package com.example.movienight.tv.player

import org.junit.Assert.assertEquals
import org.junit.Test

class CueIndexTest {
    // Lines at 1-3 s, 5-7 s and 6-9 s (the last two overlap, as ASS lines can).
    private val idx = CueIndex(longArrayOf(1_000_000, 5_000_000, 6_000_000), longArrayOf(3_000_000, 7_000_000, 9_000_000))

    @Test fun aLineShowsFromItsStartUntilItsEnd() {
        assertEquals(emptyList<Int>(), idx.active(999_999))
        assertEquals(listOf(0), idx.active(1_000_000))
        assertEquals(listOf(0), idx.active(2_999_999))
        assertEquals(emptyList<Int>(), idx.active(3_000_000))
    }

    @Test fun overlappingLinesShowTogetherInFileOrder() {
        assertEquals(listOf(1, 2), idx.active(6_500_000))
        assertEquals(listOf(2), idx.active(8_000_000))
    }

    @Test fun theLookupIsByTimeAloneSoAPauseOrSeekChangesNothing() {
        // The same moment gives the same lines however it was reached.
        val before = idx.active(5_500_000)
        idx.active(8_500_000)          // a seek forward
        idx.active(1_500_000)          // and back
        assertEquals(before, idx.active(5_500_000))
    }

    @Test fun anEmptyFileShowsNothing() {
        assertEquals(emptyList<Int>(), CueIndex(LongArray(0), LongArray(0)).active(1))
    }
}
