package com.example.movienight.tv.ui

/**
 * Search's on-screen keyboard, as plain data and rules (no Compose), so the
 * unit tests can check it without a TV (SearchKeysTest).
 *
 * The keyboard is a grid of [SearchKeys.COLUMNS] columns: a row of action
 * keys (space, delete, clear, voice when the TV has a recognizer, the
 * system keyboard), then a to z and the digits, six to a row. The remote
 * moves over it by [KeyGrid.move]: a cursor (row and column) that remembers
 * the column across the wide space key, and says when a move leaves the
 * grid, so the page can send Right and Down out into the results.
 */

/** What a key does when it is pressed. */
enum class KeyKind { Char, Space, Delete, Clear, Voice, System }

/** One key: [id] names it in the page's saved place and in test tags
 * ("key-a", "key-space"); [span] is how many columns it covers. */
data class SearchKey(val id: String, val kind: KeyKind, val char: Char? = null, val span: Int = 1)

/** The cursor: a row and a column. On a wide key the column can be any
 * of the key's columns, which is how Up then Down comes back to where it was. */
data class KeyPos(val row: Int, val col: Int)

enum class Dir { Up, Down, Left, Right }

/** Where a move goes: another key, or out of the grid on that side. */
sealed interface KeyMove {
    data class To(val key: SearchKey, val pos: KeyPos) : KeyMove
    data class Out(val dir: Dir) : KeyMove
}

/** The keys in rows; every row covers exactly [SearchKeys.COLUMNS] columns. */
class KeyGrid(val rows: List<List<SearchKey>>) {
    // Each row's keys by the column they start at, worked out once.
    private val starts: List<IntArray> = rows.map { row ->
        var c = 0
        IntArray(row.size) { i -> c.also { c += row[i].span } }
    }

    /** Every key, in reading order. */
    val keys: List<SearchKey> get() = rows.flatten()

    /** The index in its row of the key that covers [col]. */
    private fun indexAt(row: Int, col: Int): Int {
        val s = starts[row]
        var i = s.size - 1
        while (i > 0 && s[i] > col) i--
        return i
    }

    /** The key under the cursor. */
    fun keyAt(pos: KeyPos): SearchKey = rows[pos.row][indexAt(pos.row, pos.col)]

    /** The cursor for a key found by id (its first column), or null. */
    fun posOf(id: String): KeyPos? {
        rows.forEachIndexed { r, row ->
            val i = row.indexOfFirst { it.id == id }
            if (i >= 0) return KeyPos(r, starts[r][i])
        }
        return null
    }

    /**
     * One press of the D-pad from [pos]. Sideways steps over whole keys;
     * up and down keep the column, so from "b" up lands on space (which
     * covers b's column) and down again on "b", not on "a".
     */
    fun move(pos: KeyPos, dir: Dir): KeyMove {
        val i = indexAt(pos.row, pos.col)
        val start = starts[pos.row][i]
        val end = start + rows[pos.row][i].span - 1
        val next = when (dir) {
            Dir.Left -> if (start == 0) null else KeyPos(pos.row, start - 1)
            Dir.Right -> if (end == SearchKeys.COLUMNS - 1) null else KeyPos(pos.row, end + 1)
            Dir.Up -> if (pos.row == 0) null else KeyPos(pos.row - 1, pos.col)
            Dir.Down -> if (pos.row == rows.lastIndex) null else KeyPos(pos.row + 1, pos.col)
        } ?: return KeyMove.Out(dir)
        return KeyMove.To(keyAt(next), next)
    }
}

object SearchKeys {
    /** Six columns: a to z and 0 to 9 make six full rows. */
    const val COLUMNS = 6

    /** Longer than any title or name; a held key stops here. */
    const val MAX_LENGTH = 60

    /** The key the focus starts on. */
    const val FIRST = "a"

    private const val CHARS = "abcdefghijklmnopqrstuvwxyz1234567890"

    /** Characters a hardware keyboard (or a remote with one) may type
     * besides letters and digits: what titles have ("Spider-Man", "Ocean's"). */
    private const val PUNCTUATION = "-'.:&,!?"

    /**
     * The keyboard. With [voice] the action row has the mic key and space
     * covers two columns; without it space covers three, so the row is
     * always full and the letters below never shift.
     */
    fun grid(voice: Boolean): KeyGrid {
        val actions = buildList {
            add(SearchKey("space", KeyKind.Space, span = if (voice) 2 else 3))
            add(SearchKey("delete", KeyKind.Delete))
            add(SearchKey("clear", KeyKind.Clear))
            if (voice) add(SearchKey("voice", KeyKind.Voice))
            add(SearchKey("keyboard", KeyKind.System))
        }
        val letters = CHARS.chunked(COLUMNS).map { row -> row.map { c -> SearchKey(c.toString(), KeyKind.Char, c) } }
        return KeyGrid(listOf(actions) + letters)
    }

    /** The words after pressing [key]. Space never starts the words or
     * doubles; nothing is added past [MAX_LENGTH]. Voice and the system
     * keyboard open something else and leave the words as they are. */
    fun type(text: String, key: SearchKey): String = when (key.kind) {
        KeyKind.Char -> append(text, key.char!!)
        KeyKind.Space -> append(text, ' ')
        KeyKind.Delete -> text.dropLast(1)
        KeyKind.Clear -> ""
        KeyKind.Voice, KeyKind.System -> text
    }

    /** Whether a hardware keyboard's character is typed into the words:
     * letters, digits, space and a little punctuation. */
    fun typable(c: Char): Boolean = c.isLetterOrDigit() || c == ' ' || c in PUNCTUATION

    /** A character from a hardware keyboard (a remote with one, or adb's
     * text input), typed as the on-screen keys type: letters in lower case. */
    fun typeChar(text: String, c: Char): String = if (typable(c)) append(text, c.lowercaseChar()) else text

    private fun append(text: String, c: Char): String = when {
        text.length >= MAX_LENGTH -> text
        c == ' ' && (text.isEmpty() || text.endsWith(' ')) -> text
        else -> text + c
    }

    /** What is sent to the server: no spaces at the ends or doubled. */
    fun query(text: String): String = text.trim().replace(WHITESPACE, " ")

    /** Words from voice search, as if typed: lower case, single spaces, not too long. */
    fun spoken(text: String): String = query(text).lowercase().take(MAX_LENGTH).trimEnd()

    private val WHITESPACE = Regex("\\s+")
}

/**
 * What Search keeps in its page's place ([Place.sub]): the words and the
 * key last used, which Left or Up from the results comes back to (also
 * after the app was ended in the background). Kept as "key\u001Fwords";
 * an older app's place was the words alone, which still reads.
 */
data class SearchPlace(val words: String = "", val lastKey: String = SearchKeys.FIRST) {
    fun encode(): String = lastKey + SEP + words

    companion object {
        private const val SEP = '\u001F'

        fun decode(sub: String?): SearchPlace {
            if (sub.isNullOrEmpty()) return SearchPlace()
            val at = sub.indexOf(SEP)
            if (at < 0) return SearchPlace(words = sub)
            return SearchPlace(words = sub.substring(at + 1), lastKey = sub.substring(0, at).ifEmpty { SearchKeys.FIRST })
        }
    }
}
