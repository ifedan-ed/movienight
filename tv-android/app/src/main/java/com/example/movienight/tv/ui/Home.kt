package com.example.movienight.tv.ui

import com.example.movienight.tv.attempt
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.gestures.LocalBringIntoViewSpec
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.platform.testTag
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.tv.material3.Text
import com.example.movienight.tv.api.Api
import com.example.movienight.tv.api.Card
import com.example.movienight.tv.api.Cards
import com.example.movienight.tv.api.HomeSpec
import com.example.movienight.tv.api.PosterRow
import com.example.movienight.tv.api.Row as HomeRow
import com.example.movienight.tv.api.UpNext
import com.example.movienight.tv.api.WideRow

/** What the spotlight shows for the focused card. */
data class Spot(val title: String, val backdrop: String?, val line: String, val overview: String?, val kicker: String?)

fun Card.spot(kicker: String?) = Spot(
    title, backdrop, listOfNotNull(year?.toString(), if (mediaType == "tv") "Show" else "Movie", vote?.let { "★ $it" },
        genres?.take(2)?.joinToString(", ")?.ifEmpty { null }).joinToString("  ·  "), overview, kicker ?: heroLabel,
)

/** A Continue watching card's picture: its backdrop, Jellyfin's, or the episode's still. */
fun UpNext.picture(api: Api): String? = when {
    backdrop != null -> api.image(backdrop, "w780")
    imageItem != null -> api.absolute("/api/v1/img/jf/${seriesItem ?: imageItem}?kind=Backdrop&w=780")
    else -> api.image(still, "w780")
}

/** OK on a Continue watching card: plays at once (resuming) when it is in a
 * library, otherwise opens the title. */
fun Nav.openUpNext(e: UpNext) {
    val id = e.tmdbId ?: return
    when {
        e.playable && e.mediaType == "tv" && e.season != null && e.episode != null -> play("tv", id, e.season, e.episode)
        e.playable && e.mediaType == "movie" -> play("movie", id)
        else -> title(e.mediaType ?: "movie", id)
    }
}

private val TABS = listOf("for_you" to "For You", "movies" to "Movies", "shows" to "Shows")

/**
 * Home: a spotlight on top (the focused title's backdrop, name, facts and
 * story) and under it the rows the website's Home rows setting chose,
 * Featured first. The spotlight follows the focus.
 */
@OptIn(androidx.compose.foundation.ExperimentalFoundationApi::class)
@Composable
fun HomeScreen() {
    val nav = LocalNav.current
    val api = nav.api
    // Home's place: For You, Movies or Shows, and the card that had the
    // focus, put back when Home is shown again (back from a title or the
    // player, or the app coming back).
    val place = LocalPlace.current
    var tab by remember { mutableStateOf(place.sub ?: "for_you") }
    LaunchedEffect(tab) { place.sub = tab }
    val hero by produceState<List<Card>>(emptyList(), tab) { value = attempt { api.get<Cards>("/api/v1/hero?tab=$tab").items }.getOrDefault(emptyList()) }
    val spec by produceState<Result<HomeSpec>?>(null, tab) { value = attempt { api.get<HomeSpec>("/api/v1/home?tab=$tab") } }
    var spot by remember(tab) { mutableStateOf<Spot?>(null) }
    val shown = spot ?: hero.firstOrNull()?.spot(null)
    val first = remember { FocusRequester() }

    Box(Modifier.fillMaxSize()) {
        Backdrop(api.image(shown?.backdrop, "w1280"))
        Column(Modifier.fillMaxSize()) {
            Column(Modifier.padding(start = RailInset, end = Tv.safeX, top = Tv.safeY).height(236.dp)) {
                Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                    TABS.forEach { (id, label) -> TvChip(label, tab == id, { tab = id }, tag = "home-tab-$id") }
                }
                if (shown != null) {
                    Column(Modifier.padding(top = 18.dp).widthIn(max = 540.dp)) {
                        shown.kicker?.let { Text(it.uppercase(), color = Palette.accent, fontSize = Tv.small, fontWeight = FontWeight.Bold, letterSpacing = Tv.small * 0.1f) }
                        Text(shown.title, color = Palette.text, fontSize = Tv.hero, fontWeight = FontWeight.Black, maxLines = 2, overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.testTag("spot-title"))
                        if (shown.line.isNotEmpty()) Text(shown.line, color = Palette.text2, fontSize = Tv.body, fontWeight = FontWeight.SemiBold, maxLines = 1)
                        shown.overview?.let { Text(it, color = Palette.text, fontSize = Tv.body, maxLines = 3, overflow = TextOverflow.Ellipsis, modifier = Modifier.padding(top = 6.dp)) }
                    }
                }
            }
            // Rows scroll whole: the row that takes the focus moves to the top
            // of the list (by its index, deterministic), so the row before it
            // is gone rather than half cut off under the spotlight. The list
            // itself doesn't scroll on focus (NoFocusScroll); inside a row,
            // sideways scrolling keeps the TV's own behaviour (rowSpec).
            val rowSpec = LocalBringIntoViewSpec.current
            val list = rememberLazyListState()
            val scope = rememberCoroutineScope()
            // Every row group's rows, loaded side by side, in the spec's order.
            val specRows = spec?.getOrNull()?.rows.orEmpty()
            val groups = remember(tab) { mutableStateMapOf<String, List<HomeRow>>() }
            LaunchedEffect(tab, specRows) {
                specRows.forEach { r -> launch { groups[r.key] = attempt { api.rows(r.key, tab) }.getOrDefault(emptyList()) } }
            }
            val rows = specRows.flatMap { g -> groups[g.key].orEmpty().map { g.key to it } }
                .filter { (_, r) -> when (r) { is PosterRow -> r.items.isNotEmpty(); is WideRow -> r.items.isNotEmpty() } }
            val heroCount = if (hero.isNotEmpty()) 1 else 0
            val toTop: (Int) -> Modifier = { index ->
                Modifier.onFocusChanged { if (it.hasFocus) scope.launch { list.animateScrollToItem(index) } }
            }
            // Every row is in (or failed): the list's order is final.
            val allLoaded = spec != null && specRows.all { groups.containsKey(it.key) }
            // The first focus: Featured's first card; shown again, the card
            // that had it (its row scrolled to the top first, then the card
            // takes it itself, keepFocus), or Featured when that card is gone.
            var focused by remember { mutableStateOf(false) }
            // Whether Home was shown again with a focus to put back. A card
            // (or a row's See all) in a row that loads before Featured can
            // take its focus back first (keepFocus clears restoring): then
            // Featured must not take it from it.
            val restore = remember { place.restoring && place.focus != null }
            LaunchedEffect(hero.isNotEmpty(), allLoaded) {
                if (focused || hero.isEmpty()) return@LaunchedEffect
                if (!restore) {
                    focused = true; place.restoring = false
                    attempt { first.requestFocus() }
                    return@LaunchedEffect
                }
                if (!place.restoring) { focused = true; return@LaunchedEffect }
                if (!allLoaded) return@LaunchedEffect
                focused = true
                val row = place.focus?.substringBefore('|')
                val at = rows.indexOfFirst { (g, r) -> rowId(g, r) == row }
                if (at >= 0) list.scrollToItem(at + heroCount)
                delay(RESTORE_WAIT_MS)
                if (place.restoring) { place.restoring = false; attempt { first.requestFocus() } }
            }
            CompositionLocalProvider(LocalBringIntoViewSpec provides NoFocusScroll) {
                LazyColumn(Modifier.fillMaxSize(), state = list, contentPadding = androidx.compose.foundation.layout.PaddingValues(bottom = 200.dp)) {
                    if (hero.isNotEmpty()) item("featured") {
                        CompositionLocalProvider(LocalBringIntoViewSpec provides rowSpec) {
                            CardRow("Featured", hero, { it.key }, RailInset, toTop(0), first = first, id = "featured") { c, m ->
                                WideCard(api.image(c.backdrop, "w780"), c.title, listOfNotNull(c.year?.toString(), c.vote?.let { "★ $it" }).joinToString("  ·  "),
                                    300.dp, { nav.title(c.mediaType, c.tmdbId) }, m, onFocus = { spot = c.spot(null) })
                            }
                        }
                    }
                    itemsIndexed(rows, key = { _, (g, r) -> "$tab:$g:${r.id}" }) { i, (g, r) ->
                        CompositionLocalProvider(LocalBringIntoViewSpec provides rowSpec) {
                            RowOf(r, rowId(g, r), tab, toTop(i + heroCount)) { spot = it }
                        }
                    }
                    spec?.exceptionOrNull()?.let { e -> item("error") { Message(e.message ?: "Something went wrong") } }
                }
            }
        }
    }
}

/** After a page's list is in, how long its saved focus has to come back
 * before the page's first button or card takes it instead. */
const val RESTORE_WAIT_MS = 1200L

/** A Home row's name in a saved focus ("row group:row"). */
private fun rowId(group: String, r: HomeRow) = "$group:${r.id}"

/**
 * Where a Home row's See all goes, as the website and the Apple TV app
 * decide it: only when the server says the row has more than it shows
 * (`more`; AI rows and Continue watching never do). One of the person's
 * lists opens that list, all of it page by page; any other row (Because
 * you watched, TMDB's rows, the library's, the watchlist...) the endless
 * browse grid of its key on this [tab].
 */
fun PosterRow.seeAll(tab: String): Screen.Grid? {
    val m = more ?: return null
    val name = m.title.ifEmpty { title }
    return if (listId != null) Screen.Grid("list", name, listId) else Screen.Grid("browse", name, key = m.key, tab = tab)
}

/** One of Home's rows: Continue watching cards, or posters (with See all at
 * the end when the server has more). */
@Composable
private fun RowOf(r: HomeRow, id: String, tab: String, modifier: Modifier, onSpot: (Spot) -> Unit) {
    val nav = LocalNav.current
    val api = nav.api
    when (r) {
        is WideRow -> CardRow(r.title, r.items, { it.key ?: (it.title + it.season + it.episode) }, RailInset, modifier, id = id) { e, m ->
            WideCard(e.picture(api), e.title, e.subtitle ?: e.runtimeMin?.let { "$it min" }, 250.dp, { nav.openUpNext(e) }, m,
                progress = e.progress, onFocus = { onSpot(Spot(e.title, e.backdrop, e.subtitle ?: "", null, r.title)) })
        }
        is PosterRow -> CardRow(r.title, r.items, { it.key }, RailInset, modifier, id = id,
            seeAll = r.seeAll(tab)?.let { grid -> { nav.push(grid) } }, titleAction = false) { c, m ->
            PosterCard(api.image(c.poster), c.title, 112.dp, { nav.title(c.mediaType, c.tmdbId) }, m,
                onFocus = { onSpot(c.spot(r.title)) }, mark = if (c.inLibrary) Palette.ok else null)
        }
    }
}
