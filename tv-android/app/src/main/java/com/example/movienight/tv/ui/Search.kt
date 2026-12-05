package com.example.movienight.tv.ui

import android.content.Intent
import android.os.SystemClock
import android.util.Log
import android.speech.RecognizerIntent
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.gestures.LocalBringIntoViewSpec
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.relocation.BringIntoViewRequester
import androidx.compose.foundation.relocation.bringIntoViewRequester
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusProperties
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onPreInterceptKeyBeforeSoftKeyboard
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.input.key.utf16CodePoint
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.dp
import kotlin.math.roundToInt
import androidx.compose.ui.unit.sp
import androidx.tv.material3.ClickableSurfaceDefaults
import androidx.tv.material3.LocalContentColor
import androidx.tv.material3.Surface
import androidx.tv.material3.Text
import com.example.movienight.tv.BuildConfig
import com.example.movienight.tv.api.AiGuessOut
import com.example.movienight.tv.api.Api
import com.example.movienight.tv.api.Card
import com.example.movienight.tv.api.SearchOut
import com.example.movienight.tv.attempt
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

/*
 * Search, the way TV apps do it: an on-screen keyboard on the left (drawn
 * here, moved over by the D-pad), the words above it, and the results on
 * the right, updating as the words change. The remote moves freely between
 * the two: Right (or Down at the keyboard's bottom) goes into the results,
 * Left at a row's first card or Up at the first row comes back to the key
 * last used. There is no Search key to press. Back in the results goes to
 * the keyboard; Back on the keyboard opens the drawer, as on every page.
 *
 * Two more ways to type: the mic key (the TV's speech recognizer, shown only
 * when it has one) and the keyboard key, which opens the TV's own keyboard
 * on the words box for whoever prefers it; Back there hides that keyboard,
 * Right then goes to the results and Down to the keys. A hardware keyboard
 * types from anywhere on the page.
 *
 * A described plot also gets the AI's best guess, as on the phone: a "Best
 * guess" row, asked only after the normal results are on screen and shown
 * when it arrives (BestGuess.kt has its rules). Search itself never waits
 * for it.
 *
 * The keys and their rules are SearchKeys.kt; the words, the key last used,
 * the focused key or result and the scroll are the page's place, put back
 * after a title and after the app was ended in the background (Saved.kt).
 */

/** One key's side. 44 dp keys and 6 dp gaps: six of them fit beside the
 * results with four posters showing on a 960 dp wide TV. */
private val KEY = 44.dp
private val KEY_GAP = 6.dp
private val KEYBOARD_WIDTH = KEY * SearchKeys.COLUMNS + KEY_GAP * (SearchKeys.COLUMNS - 1)

/** How long typing pauses before the words are searched: short enough to
 * feel live, long enough not to search every letter of a word typed fast. */
private const val TYPING_PAUSE_MS = 350L

/** The result card with the focus: its row ("ai", "lib" or "tmdb") and its place
 * in the row, read when Left or Up may leave the results. Plain fields: the
 * page never redraws for them. */
private class ResultAt(var row: String = "", var col: Int = 0, var key: String? = null)

/** The AI's best guess for [words]: its answer, or none when the call
 * failed ([failed]); [onTop] is where its row went when it arrived. */
private class Guess(val words: String, val out: AiGuessOut?, val failed: Boolean, val onTop: Boolean)

@OptIn(ExperimentalComposeUiApi::class, androidx.compose.foundation.ExperimentalFoundationApi::class)
@Composable
fun SearchScreen() {
    val nav = LocalNav.current
    val place = LocalPlace.current
    val context = LocalContext.current

    // Voice search: Android's speech recognizer, when the TV has one (the
    // SHIELD and Google TV do; the mic key is left out otherwise).
    val voiceIntent = remember {
        Intent(RecognizerIntent.ACTION_RECOGNIZE_SPEECH)
            .putExtra(RecognizerIntent.EXTRA_LANGUAGE_MODEL, RecognizerIntent.LANGUAGE_MODEL_FREE_FORM)
            .putExtra(RecognizerIntent.EXTRA_MAX_RESULTS, 1)
    }
    val hasVoice = remember { attempt { context.packageManager.resolveActivity(voiceIntent, 0) != null }.getOrDefault(false) }
    val grid = remember(hasVoice) { SearchKeys.grid(hasVoice) }

    // The page's place: the words and the key last used (a saved "voice"
    // key on a TV that has lost its recognizer falls back to the first key).
    val saved = remember { SearchPlace.decode(place.sub) }
    var text by remember { mutableStateOf(saved.words) }
    var lastKey by remember { mutableStateOf(saved.lastKey.takeIf { grid.posOf(it) != null } ?: SearchKeys.FIRST) }
    SideEffect { place.sub = SearchPlace(text, lastKey).encode() }
    // The cursor over the grid (the column kept across the wide space key).
    var cursor by remember { mutableStateOf(grid.posOf(lastKey)!!) }

    // What is searched: the words once typing pauses. Shown again (Back from
    // a title, the app coming back) it searches at once; emptied, the
    // results go at once.
    var q by remember { mutableStateOf(SearchKeys.query(text)) }
    // Whether the words came in one go (said into the mic, or put in whole
    // by the TV's keyboard): the best guess is then asked at once, typed
    // words only after a longer pause (BestGuess.pauseMs).
    var said by remember { mutableStateOf(false) }
    LaunchedEffect(text) {
        val next = SearchKeys.query(text)
        if (next == q) return@LaunchedEffect
        if (next.isNotEmpty()) delay(TYPING_PAUSE_MS)
        q = next
    }
    // The last results stay on screen while the next ones load, so the
    // page doesn't blink with every letter.
    // The words the results on screen are for (the last ones stay while
    // the next load), so the best guess is asked only for its own words.
    var resultsFor by remember { mutableStateOf("") }
    val res by produceState<Result<SearchOut>?>(null, q) {
        val asked = SystemClock.elapsedRealtime()
        value = if (q.isEmpty()) null else attempt { nav.api.get<SearchOut>("/api/v1/search?q=${Api.enc(q)}") }
        resultsFor = q
        // Test builds: how long the results took to reach the screen, from
        // the moment the words were asked to the next frame, which draws
        // them. The walkthrough reads these lines from the emulator's log
        // (tag mn-search) to check that search is not slower (tv-design.md).
        if (BuildConfig.E2E && q.isNotEmpty()) {
            withFrameNanos { }
            Log.i("mn-search", "results for \"$q\" on screen in ${SystemClock.elapsedRealtime() - asked} ms")
        }
    }
    val found = res?.getOrNull()
    val hasResults = found != null && (found.library.isNotEmpty() || found.tmdb.isNotEmpty())

    // Whether the focus is in the results (Back there goes to the keys; a
    // best guess arriving then goes below the title rows).
    var inResults by remember { mutableStateOf(false) }

    // The best guess: asked once the normal results for these words are on
    // screen and the server says they look like a description, after the
    // pause for typed words; a newer search (new words) cancels it. It runs
    // on its own connection slot (Api.getSlow), so it never holds up the
    // next words' results or the posters.
    var guess by remember { mutableStateOf<Guess?>(null) }
    LaunchedEffect(q, res) {
        if (guess?.words != q) guess = null
        val f = found ?: return@LaunchedEffect
        if (q.isEmpty() || resultsFor != q || !f.ai || guess != null) return@LaunchedEffect
        delay(BestGuess.pauseMs(said))
        val got = attempt { nav.api.getSlow<AiGuessOut>("/api/v1/search/ai?q=${Api.enc(q)}") }
        guess = Guess(q, got.getOrNull(), got.isFailure, BestGuess.onTop(inResults))
    }
    val shownGuess = guess?.takeIf { it.words == q && found != null }
    val guessCards = shownGuess?.out?.matches.orEmpty()
    // The rows on screen, in order, and those with cards to focus.
    val rows = BestGuess.rows(guess = shownGuess != null, onTop = shownGuess?.onTop ?: true,
        library = found?.library?.isNotEmpty() == true, tmdb = found?.tmdb?.isNotEmpty() == true)
    fun cardsOf(row: String): List<Card> = when (row) {
        "ai" -> guessCards.map { it.card }
        "lib" -> found?.library.orEmpty()
        else -> found?.tmdb.orEmpty()
    }
    val focusRows = rows.filter { cardsOf(it).isNotEmpty() }

    val keyFocus = remember(grid) { grid.keys.associate { it.id to FocusRequester() } }
    // A focus handle per result card ("lib|key"), to come back to the one last left.
    val cardFocus = remember { HashMap<String, FocusRequester>() }
    val at = remember { ResultAt() }
    // New words, new results: Right goes to the first of them.
    LaunchedEffect(q) { at.key = null }

    /** The focus to the key last used (Left or Up from the results, Back). */
    fun toKeys() { attempt { keyFocus.getValue(lastKey).requestFocus() } }

    /** The focus into the results: the card left last, else the first one.
     * False when there are none (the focus stays where it is). */
    fun toResults(): Boolean {
        val row = focusRows.firstOrNull() ?: return false
        val first = "$row|${cardsOf(row).first().key}"
        val back = at.key?.let { cardFocus[it] }
        if (back == null || attempt { back.requestFocus() }.isFailure) attempt { cardFocus[first]?.requestFocus() }
        return true
    }

    // The TV's own keyboard on the words box (the keyboard key): the box
    // takes the focus only then, so moving up the keys never pops it open.
    val ime = LocalSoftwareKeyboardController.current
    val field = remember { FocusRequester() }
    var systemKeyboard by remember { mutableStateOf(false) }
    var fieldFocused by remember { mutableStateOf(false) }
    var imeUp by remember { mutableStateOf(false) }
    // Where the words end (pixels), for the caret drawn after them.
    var wordsEnd by remember { mutableStateOf(0f) }
    // The words box's inner width (pixels), which the caret stays within.
    var boxWidth by remember { mutableStateOf(Int.MAX_VALUE) }
    LaunchedEffect(systemKeyboard) {
        if (!systemKeyboard) return@LaunchedEffect
        attempt { field.requestFocus() }
        ime?.show()
        imeUp = true
    }

    val voice = rememberLauncherForActivityResult(ActivityResultContracts.StartActivityForResult()) { r ->
        val words = r.data?.getStringArrayListExtra(RecognizerIntent.EXTRA_RESULTS)?.firstOrNull()
        if (!words.isNullOrBlank()) {
            said = true
            text = SearchKeys.spoken(words)
            q = SearchKeys.query(text) // said, not typed: search at once
        }
    }

    fun press(key: SearchKey) {
        when (key.kind) {
            KeyKind.Voice -> attempt { voice.launch(voiceIntent) }
            KeyKind.System -> systemKeyboard = true
            else -> { said = false; text = SearchKeys.type(text, key) }
        }
    }

    // Back: from the results or the words box to the keys; from the keys
    // the page's own Back (the drawer) runs, as this one is then off.
    BackHandler(enabled = inResults || fieldFocused) { toKeys() }

    // First visit: the first key. Shown again, the focused key or card
    // takes it back itself (keepFocus), the results scrolled to its row.
    LaunchedEffect(Unit) { if (!place.restoring) toKeys() }
    val list = rememberLazyListState()
    // A focus saved in the best guess's row waits for the guess too.
    val guessDue = place.restoring && found?.ai == true && shownGuess == null && place.focus?.startsWith("ai|") == true
    RestoreRows(list, ready = q.isEmpty() || (res != null && !guessDue), indexOf = { row -> rows.indexOf(row) }, fallback = { toKeys() })
    // A guess arriving on top while the person is at the keys: scrolled
    // into view (the list otherwise keeps the row it showed first in place).
    LaunchedEffect(shownGuess) { if (shownGuess?.onTop == true && !inResults) list.scrollToItem(0) }

    Row(
        Modifier.fillMaxSize().onPreviewKeyEvent { e ->
            // A hardware keyboard types wherever the focus is on the page
            // (the words box, when it has the focus, takes its own keys).
            // Typed from the results, the focus goes to the keys first: the
            // card it was on may not be in the next results.
            if (fieldFocused || e.type != KeyEventType.KeyDown) return@onPreviewKeyEvent false
            if (e.key == Key.Backspace) { if (inResults) toKeys(); said = false; text = text.dropLast(1); return@onPreviewKeyEvent true }
            val c = e.utf16CodePoint
            if (c <= 0 || c > Char.MAX_VALUE.code || !SearchKeys.typable(c.toChar())) return@onPreviewKeyEvent false
            if (inResults) toKeys()
            said = false
            text = SearchKeys.typeChar(text, c.toChar())
            true
        },
    ) {
        Column(Modifier.padding(start = RailInset).width(KEYBOARD_WIDTH)) {
            Heading("Search", 0.dp)
            // The words. Not focusable unless the keyboard key opened the TV's keyboard on it.
            val shape = RoundedCornerShape(12.dp)
            BasicTextField(
                value = text,
                onValueChange = { said = BestGuess.inOneGo(text, it); text = it.take(SearchKeys.MAX_LENGTH) },
                singleLine = true,
                textStyle = TextStyle(color = Palette.text, fontSize = 20.sp),
                cursorBrush = SolidColor(Palette.accent),
                onTextLayout = { wordsEnd = it.getLineRight(0) + 2f },
                keyboardOptions = KeyboardOptions(imeAction = ImeAction.Search, autoCorrectEnabled = false),
                // The TV keyboard's own Search: it goes, and the results take the focus.
                keyboardActions = KeyboardActions(onAny = {
                    ime?.hide(); imeUp = false
                    q = SearchKeys.query(text)
                    if (!toResults()) toKeys()
                }),
                modifier = Modifier
                    .width(KEYBOARD_WIDTH)
                    .focusRequester(field)
                    .focusProperties { canFocus = systemKeyboard }
                    .onFocusChanged {
                        fieldFocused = it.isFocused
                        if (!it.isFocused && systemKeyboard) { systemKeyboard = false; imeUp = false }
                    }
                    // Back with the TV's keyboard up only puts it away (it
                    // would otherwise take the Back and the focus with it).
                    .onPreInterceptKeyBeforeSoftKeyboard { e ->
                        if (e.key != Key.Back || !imeUp) return@onPreInterceptKeyBeforeSoftKeyboard false
                        if (e.type == KeyEventType.KeyUp) { ime?.hide(); imeUp = false }
                        true
                    }
                    // Its keyboard away: Right to the results, Down or Left
                    // to the keys; OK brings the TV's keyboard back.
                    .onPreviewKeyEvent { e ->
                        if (e.type != KeyEventType.KeyDown) return@onPreviewKeyEvent false
                        when (e.key) {
                            Key.DirectionRight -> { toResults(); true }
                            Key.DirectionDown, Key.DirectionLeft -> { toKeys(); true }
                            Key.DirectionCenter, Key.Enter -> { imeUp = true; false }
                            else -> false
                        }
                    }
                    .testTag("search-words"),
                decorationBox = { inner ->
                    Row(
                        Modifier.background(Palette.surface, shape).border(2.dp, if (fieldFocused) Color.White else Palette.line, shape)
                            .padding(horizontal = 14.dp, vertical = 12.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Icon("search", Palette.text3, size = 20.dp)
                        Spacer(Modifier.width(10.dp))
                        Box(Modifier.weight(1f).onSizeChanged { boxWidth = it.width }, contentAlignment = Alignment.CenterStart) {
                            inner()
                            // Where the keys type: a caret just after the words
                            // (the TV's keyboard has its own when the box has the focus).
                            // Words longer than the box (a described plot) run past
                            // its end: the caret stays at the end, not out over the
                            // results.
                            if (!fieldFocused) Box(Modifier.offset { IntOffset(wordsEnd.roundToInt().coerceAtMost(boxWidth - 2.dp.roundToPx()).coerceAtLeast(0), 0) }
                                .width(2.dp).height(22.dp).background(Palette.accent))
                        }
                    }
                },
            )
            Spacer(Modifier.height(16.dp))
            // The keys. The D-pad is handled here, by the grid's rules,
            // rather than by Compose's search for the nearest thing: the
            // column is kept across the wide space key, and the edges are
            // known, so Right and Down go out into the results.
            Column(
                Modifier.onPreviewKeyEvent { e ->
                    if (e.type != KeyEventType.KeyDown) return@onPreviewKeyEvent false
                    val dir = when (e.key) {
                        Key.DirectionUp -> Dir.Up
                        Key.DirectionDown -> Dir.Down
                        Key.DirectionLeft -> Dir.Left
                        Key.DirectionRight -> Dir.Right
                        else -> return@onPreviewKeyEvent false
                    }
                    when (val m = grid.move(cursor, dir)) {
                        is KeyMove.To -> { cursor = m.pos; attempt { keyFocus.getValue(m.key.id).requestFocus() }; true }
                        // Left of the keys is the drawer, as on every page.
                        is KeyMove.Out -> when (m.dir) {
                            Dir.Left -> false
                            Dir.Up -> true
                            Dir.Right, Dir.Down -> { toResults(); true }
                        }
                    }
                },
                verticalArrangement = Arrangement.spacedBy(KEY_GAP),
            ) {
                grid.rows.forEach { row ->
                    Row(horizontalArrangement = Arrangement.spacedBy(KEY_GAP)) {
                        row.forEach { key ->
                            KeyButton(key, { press(key) },
                                Modifier.focusRequester(keyFocus.getValue(key.id))
                                    .onFocusChanged {
                                        if (!it.isFocused) return@onFocusChanged
                                        lastKey = key.id
                                        // Reached another way than the D-pad (put back, Left from the results).
                                        if (grid.keyAt(cursor).id != key.id) cursor = grid.posOf(key.id)!!
                                    }
                                    .then(keepFocus("key|${key.id}")))
                        }
                    }
                }
            }
        }
        Spacer(Modifier.width(32.dp))
        // The results. Left at a row's first card, or Up on the first row,
        // goes back to the keys (to the key last used).
        CompositionLocalProvider(LocalBringIntoViewSpec provides MinimalScroll) {
            LazyColumn(
                Modifier.weight(1f).fillMaxHeight()
                    .onFocusChanged { inResults = it.hasFocus }
                    .onPreviewKeyEvent { e ->
                        if (e.type != KeyEventType.KeyDown) return@onPreviewKeyEvent false
                        when {
                            e.key == Key.DirectionLeft && at.col == 0 -> { toKeys(); true }
                            e.key == Key.DirectionUp && at.row == focusRows.firstOrNull() -> { toKeys(); true }
                            else -> false
                        }
                    }
                    .testTag("search-results"),
                state = list,
                contentPadding = PaddingValues(top = Tv.safeY + 4.dp, bottom = 40.dp),
            ) {
                val r = res
                when {
                    r == null || q.isEmpty() -> {}
                    r.isFailure -> item { Message(r.exceptionOrNull()?.message ?: "Something went wrong") }
                    else -> {
                        val f = r.getOrThrow()
                        // Keyed by the words: new words start each row at its
                        // first card. (A row keeps its scroll by the first
                        // card's key, so "marti" to "martian" would otherwise
                        // follow "Martin" twelve cards along.)
                        for (row in rows) when (row) {
                            "ai" -> item("ai") { androidx.compose.runtime.key(q) { GuessRow(shownGuess!!, cardFocus, at) } }
                            "lib" -> item("lib") { androidx.compose.runtime.key(q) { ResultRow("lib", "In your library", f.library, cardFocus, at) } }
                            "tmdb" -> item("tmdb") {
                                androidx.compose.runtime.key(q) { ResultRow("tmdb", if (f.library.isEmpty()) "Results" else "Not in your library", f.tmdb, cardFocus, at) }
                            }
                        }
                        if (!hasResults) item { Message("Nothing found.") }
                    }
                }
            }
        }
    }
}

/** A row of results ("ai", "lib" or "tmdb"): each card has its focus
 * handle in [focus] and tells [at] (and [onFocused]) when it has the focus. */
@Composable
private fun ResultRow(id: String, title: String, cards: List<Card>, focus: HashMap<String, FocusRequester>, at: ResultAt,
                      onFocused: (Int) -> Unit = {}) {
    CardRow(title, cards, { it.key }, 12.dp, id = id) { c, m ->
        val i = cards.indexOf(c)
        val k = "$id|${c.key}"
        Poster(c, m.focusRequester(focus.getOrPut(k) { FocusRequester() })
            .onFocusChanged { if (it.isFocused) { at.row = id; at.col = i; at.key = k; onFocused(i) } }
            .testTag("result-$id-$i"))
    }
}

/** The "Best guess" row: the AI's guesses as posters, with the focused
 * one's reason under them (as the phone shows each one's). No guess: the
 * server's words for why, or that the AI didn't answer, as the phone says. */
@OptIn(androidx.compose.foundation.ExperimentalFoundationApi::class)
@Composable
private fun GuessRow(g: Guess, focus: HashMap<String, FocusRequester>, at: ResultAt) {
    val matches = g.out?.matches.orEmpty()
    // A guess taking the focus brings the whole row into view, its reason
    // under it included: the list's minimal scroll would stop at the
    // poster's edge, cutting the focused (grown) poster at the screen's
    // bottom when the row is the last one.
    val whole = remember { BringIntoViewRequester() }
    val scope = rememberCoroutineScope()
    Column(Modifier.bringIntoViewRequester(whole).testTag("best-guess")) {
        if (matches.isEmpty()) {
            Text("Best guess", color = Palette.text, fontSize = Tv.row, fontWeight = FontWeight.Bold, modifier = Modifier.padding(start = 12.dp, top = 6.dp))
            val why = if (g.failed) "The AI didn't answer this time." else g.out?.note ?: "No guess for this description."
            Text(why, color = Palette.text3, fontSize = Tv.body, modifier = Modifier.padding(start = 12.dp, top = 8.dp, bottom = 14.dp).testTag("best-guess-note"))
        } else {
            var shown by remember { mutableStateOf(0) }
            ResultRow("ai", "Best guess", matches.map { it.card }, focus, at, onFocused = { shown = it; scope.launch { whole.bringIntoView() } })
            val why = matches.getOrNull(shown)?.why.orEmpty()
            if (why.isNotBlank()) {
                Text(why, color = Palette.text2, fontSize = Tv.body, fontStyle = FontStyle.Italic, maxLines = 2,
                    modifier = Modifier.padding(start = 12.dp, end = Tv.safeX, bottom = 10.dp).testTag("best-guess-why"))
            }
        }
    }
}

/** One key: a letter or digit, or an icon (space, delete, clear, mic, the
 * TV's keyboard). Wide keys cover their columns and the gaps between. */
@Composable
private fun KeyButton(key: SearchKey, onClick: () -> Unit, modifier: Modifier = Modifier) {
    val width = KEY * key.span + KEY_GAP * (key.span - 1)
    Surface(
        onClick = onClick,
        modifier = modifier.width(width).height(KEY).testTag("key-${key.id}")
            .semantics { contentDescription = key.char?.toString() ?: key.id },
        shape = ClickableSurfaceDefaults.shape(RoundedCornerShape(8.dp)),
        colors = ClickableSurfaceDefaults.colors(
            containerColor = Color(0x14FFFFFF),
            contentColor = Palette.text,
            focusedContainerColor = Color.White,
            focusedContentColor = Color(0xFF0B0D12),
        ),
        scale = ClickableSurfaceDefaults.scale(focusedScale = 1.1f),
    ) {
        Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
            val ink = LocalContentColor.current
            when (key.kind) {
                KeyKind.Char -> Text(key.char.toString(), color = ink, fontSize = Tv.row, fontWeight = FontWeight.SemiBold)
                KeyKind.Space -> Icon("space", ink, size = 22.dp)
                KeyKind.Delete -> Icon("backspace", ink, size = 22.dp)
                KeyKind.Clear -> Icon("x", ink, size = 22.dp)
                KeyKind.Voice -> Icon("mic", ink, size = 22.dp)
                KeyKind.System -> Icon("keyboard", ink, size = 22.dp)
            }
        }
    }
}
