package com.example.movienight.tv.ui

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** Search's on-screen keyboard: the layout, what each key types, and where the D-pad goes. */
class SearchKeysTest {
    private val voice = SearchKeys.grid(voice = true)
    private val plain = SearchKeys.grid(voice = false)
    private fun key(g: KeyGrid, id: String) = g.keys.first { it.id == id }
    private fun pos(g: KeyGrid, id: String) = g.posOf(id)!!

    /** Presses the D-pad along [dirs] from [from]; the key it ends on, or "out-<dir>". */
    private fun walk(g: KeyGrid, from: String, vararg dirs: Dir): String {
        var p = pos(g, from)
        for (d in dirs) {
            when (val m = g.move(p, d)) {
                is KeyMove.To -> p = m.pos
                is KeyMove.Out -> return "out-${m.dir.name.lowercase()}"
            }
        }
        return g.keyAt(p).id
    }

    // ------------------------------------------------------------ layout

    @Test fun everyRowCoversSixColumns() {
        for (g in listOf(voice, plain)) for (row in g.rows) assertEquals(SearchKeys.COLUMNS, row.sumOf { it.span })
    }

    @Test fun lettersAndDigitsAreEachThereOnce() {
        val chars = voice.keys.mapNotNull { it.char }
        assertEquals("abcdefghijklmnopqrstuvwxyz1234567890", chars.joinToString(""))
        assertEquals(voice.keys.size, voice.keys.map { it.id }.toSet().size)
    }

    @Test fun theMicKeyOnlyWithARecognizer() {
        assertTrue(voice.keys.any { it.kind == KeyKind.Voice })
        assertFalse(plain.keys.any { it.kind == KeyKind.Voice })
        // Space takes the room instead, so the letters stay where they are.
        assertEquals(3, key(plain, "space").span)
        assertEquals(pos(voice, "a"), pos(plain, "a"))
        assertNull(plain.posOf("voice"))
    }

    // ------------------------------------------------------------ typing

    @Test fun keysTypeLetters() {
        var t = ""
        for (id in listOf("m", "a", "r", "s")) t = SearchKeys.type(t, key(voice, id))
        assertEquals("mars", t)
    }

    @Test fun spaceNeverStartsOrDoubles() {
        val space = key(voice, "space")
        assertEquals("", SearchKeys.type("", space))
        assertEquals("the ", SearchKeys.type("the", space))
        assertEquals("the ", SearchKeys.type("the ", space))
    }

    @Test fun deleteAndClear() {
        assertEquals("marti", SearchKeys.type("martia", key(voice, "delete")))
        assertEquals("", SearchKeys.type("", key(voice, "delete")))
        assertEquals("", SearchKeys.type("the martian", key(voice, "clear")))
    }

    @Test fun voiceAndTheSystemKeyboardLeaveTheWords() {
        assertEquals("up", SearchKeys.type("up", key(voice, "voice")))
        assertEquals("up", SearchKeys.type("up", key(voice, "keyboard")))
    }

    @Test fun nothingPastTheLongest() {
        val full = "a".repeat(SearchKeys.MAX_LENGTH)
        assertEquals(full, SearchKeys.type(full, key(voice, "b")))
        assertEquals(full, SearchKeys.typeChar(full, 'b'))
    }

    @Test fun aHardwareKeyboardTypesAsTheKeysDo() {
        assertEquals("o", SearchKeys.typeChar("", 'O'))
        assertEquals("ocean's", "ocean's".fold("") { t, c -> SearchKeys.typeChar(t, c) })
        assertEquals("spider-man", "Spider-Man".fold("") { t, c -> SearchKeys.typeChar(t, c) })
        assertEquals("é", SearchKeys.typeChar("", 'É'))
        assertFalse(SearchKeys.typable('\n'))
        assertFalse(SearchKeys.typable('\t'))
        assertFalse(SearchKeys.typable('<'))
        assertEquals("a", SearchKeys.typeChar("a", '<'))
    }

    @Test fun whatIsSearched() {
        assertEquals("the martian", SearchKeys.query("  the   martian "))
        assertEquals("", SearchKeys.query("   "))
    }

    @Test fun spokenWordsAsIfTyped() {
        assertEquals("the martian", SearchKeys.spoken(" The  Martian "))
        assertEquals(SearchKeys.MAX_LENGTH, SearchKeys.spoken("x".repeat(200)).length)
    }

    // ------------------------------------------------------------ the D-pad

    @Test fun movesInsideTheLetters() {
        assertEquals("b", walk(voice, "a", Dir.Right))
        assertEquals("g", walk(voice, "a", Dir.Down))
        assertEquals("m", walk(voice, "a", Dir.Down, Dir.Down))
        assertEquals("r", walk(voice, "m", Dir.Right, Dir.Right, Dir.Right, Dir.Right, Dir.Right))
        assertEquals("0", walk(voice, "y", Dir.Down, Dir.Right, Dir.Right, Dir.Right, Dir.Right, Dir.Right))
    }

    @Test fun theEdgesSayWhereTheyLead() {
        // Right and Down lead out to the results, Left to the drawer, Up to nothing.
        assertEquals("out-right", walk(voice, "f", Dir.Right))
        assertEquals("out-right", walk(voice, "keyboard", Dir.Right))
        assertEquals("out-down", walk(voice, "5", Dir.Down))
        assertEquals("out-down", walk(voice, "0", Dir.Down))
        assertEquals("out-left", walk(voice, "a", Dir.Left))
        assertEquals("out-left", walk(voice, "space", Dir.Left))
        assertEquals("out-up", walk(voice, "delete", Dir.Up))
    }

    @Test fun theWideSpaceKeyKeepsTheColumn() {
        // From b up onto space (which covers b's column), and down again to b.
        assertEquals("space", walk(voice, "b", Dir.Up))
        assertEquals("b", walk(voice, "b", Dir.Up, Dir.Down))
        assertEquals("a", walk(voice, "a", Dir.Up, Dir.Down))
        // Sideways, space is one step: from delete left lands on it, right again on delete.
        assertEquals("space", walk(voice, "delete", Dir.Left))
        assertEquals("delete", walk(voice, "delete", Dir.Left, Dir.Right))
        assertEquals("delete", walk(voice, "space", Dir.Right))
        // Without the mic, space covers a to c.
        assertEquals("space", walk(plain, "c", Dir.Up))
        assertEquals("delete", walk(plain, "d", Dir.Up))
        assertEquals("keyboard", walk(plain, "f", Dir.Up))
    }

    @Test fun theActionRowOverTheLetters() {
        assertEquals("delete", walk(voice, "c", Dir.Up))
        assertEquals("clear", walk(voice, "d", Dir.Up))
        assertEquals("voice", walk(voice, "e", Dir.Up))
        assertEquals("keyboard", walk(voice, "f", Dir.Up))
    }

    // ------------------------------------------------------------ the page's place

    @Test fun thePlaceKeepsTheWordsAndTheKey() {
        val p = SearchPlace("the martian", "r")
        assertEquals(p, SearchPlace.decode(p.encode()))
        assertEquals(SearchPlace("", "space"), SearchPlace.decode(SearchPlace("", "space").encode()))
    }

    @Test fun anOlderPlaceIsTheWordsAlone() {
        assertEquals(SearchPlace("martian", SearchKeys.FIRST), SearchPlace.decode("martian"))
        assertEquals(SearchPlace(), SearchPlace.decode(null))
        assertEquals(SearchPlace(), SearchPlace.decode(""))
    }
}
