package com.example.movienight.tv.ui

import com.example.movienight.tv.attempt
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.itemsIndexed
import androidx.compose.foundation.lazy.grid.rememberLazyGridState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.example.movienight.tv.api.Api
import com.example.movienight.tv.api.Card
import com.example.movienight.tv.api.History
import com.example.movienight.tv.api.Page
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

/** Poster width in the grids. */
private val GRID_POSTER = 112.dp

/** When the focus is this close to the end of what is loaded, the next page loads. */
private const val LOAD_AHEAD = 14

/**
 * A grid of posters that loads page after page as the focus nears its end
 * (Movies, Shows, and a whole collection or list). [resetKey] starts it
 * over (another sort or genre). Shown again (back from a title), the poster
 * that had the focus has it again: pages are loaded up to it, the grid
 * scrolls there and the poster takes the focus (keepFocus "grid|key").
 * [first] gets the first poster's focus on a first visit, when given.
 */
@Composable
fun PosterGrid(resetKey: Any, load: suspend (page: Int) -> Page, modifier: Modifier = Modifier, first: Boolean = true, top: Dp = 12.dp, empty: String = "Nothing here yet.") {
    val nav = LocalNav.current
    val place = LocalPlace.current
    val cards = remember(resetKey) { mutableStateListOf<Card>() }
    var page by remember(resetKey) { mutableStateOf(0) }
    var more by remember(resetKey) { mutableStateOf(true) }
    var loading by remember(resetKey) { mutableStateOf(false) }
    var error by remember(resetKey) { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()
    val loadMore: () -> Unit = {
        if (!loading && more) {
            loading = true
            scope.launch {
                try {
                    val p = load(page + 1)
                    val seen = cards.map { it.key }.toSet()
                    cards.addAll(p.items.filter { it.key !in seen })
                    page++
                    more = p.more && p.items.isNotEmpty()
                } catch (e: kotlin.coroutines.cancellation.CancellationException) {
                    // The grid left the screen or was reset: not an error to show.
                    loading = false; throw e
                } catch (e: Exception) { error = e.message; more = false }
                loading = false
            }
        }
    }
    LaunchedEffect(resetKey) { loadMore() }
    val grid = rememberLazyGridState()
    LaunchedEffect(grid, cards.size) {
        snapshotFlow { grid.layoutInfo.visibleItemsInfo.lastOrNull()?.index ?: 0 }.collect { last -> if (last >= cards.size - LOAD_AHEAD) loadMore() }
    }
    // Shown again: pages up to the saved poster, scrolled there; it takes the
    // focus itself. The first poster when it is gone.
    val firstFocus = remember { FocusRequester() }
    var settled by remember(resetKey) { mutableStateOf(false) }
    LaunchedEffect(resetKey, cards.size, loading) {
        if (settled || cards.isEmpty() || loading) return@LaunchedEffect
        if (!place.restoring || place.focus?.startsWith("grid|") != true) {
            settled = true
            if (first && !place.restoring) attempt { firstFocus.requestFocus() }
            return@LaunchedEffect
        }
        val at = cards.indexOfFirst { "grid|${it.key}" == place.focus }
        if (at < 0 && more && cards.size <= place.col + LOAD_AHEAD) { loadMore(); return@LaunchedEffect }
        settled = true
        grid.scrollToItem(if (at >= 0) at else place.col.coerceIn(0, cards.lastIndex))
        delay(RESTORE_WAIT_MS)
        if (place.restoring) { place.restoring = false; attempt { firstFocus.requestFocus() } }
    }
    Column(modifier) {
        if (error != null && cards.isEmpty()) Message(error!!)
        else if (!more && !loading && cards.isEmpty()) Message(empty)
        LazyVerticalGrid(
            columns = GridCells.Adaptive(GRID_POSTER),
            state = grid,
            contentPadding = PaddingValues(start = RailInset, end = Tv.safeX, top = top, bottom = 60.dp),
            horizontalArrangement = Arrangement.spacedBy(14.dp),
            verticalArrangement = Arrangement.spacedBy(16.dp),
            modifier = Modifier.fillMaxSize(),
        ) {
            itemsIndexed(cards, key = { _, c -> c.key }) { i, c ->
                // The tag ("grid-<index>") lets the walk see that pages after the first came in.
                val m = keepFocus("grid|${c.key}", i).then(if (i == 0) Modifier.focusRequester(firstFocus) else Modifier).testTag("grid-$i")
                PosterCard(nav.api.image(c.poster), c.title, GRID_POSTER, { nav.title(c.mediaType, c.tmdbId) }, m, mark = if (c.inLibrary) Palette.ok else null)
            }
        }
    }
}

/**
 * The address of a grid's [page]: the person's watchlist, favorites or
 * ratings, a list, what they watched, what they asked for, or a Home row's
 * See all (browse: the row's key on its Home tab, the endless grid the
 * website and the Apple TV app page through too). 40 titles a page.
 */
fun gridPath(s: Screen.Grid, page: Int): String = when (s.kind) {
    "list" -> "/api/v1/lists/${s.id}?page=$page"
    "history" -> "/api/v1/history?page=$page"
    "requests" -> "/api/v1/requests?mine=true&page=$page"
    "browse" -> "/api/v1/browse?key=${Api.enc(s.key.orEmpty())}&tab=${Api.enc(s.tab ?: "for_you")}&page=$page"
    else -> "/api/v1/collection/${s.kind}?page=$page"
}

/** What a grid shows, one page at a time ([gridPath]). */
fun gridSource(s: Screen.Grid): suspend (api: Api, page: Int) -> Page = when (s.kind) {
    "history" -> { api, page ->
        // Watched: each title once (an episode is its show), newest first.
        val h = api.get<History>(gridPath(s, page))
        Page(h.items.mapNotNull { it.card }.distinctBy { it.key }, h.more)
    }
    else -> { api, page -> api.get<Page>(gridPath(s, page)) }
}

/** A whole collection or list as a grid, page by page (My lists or a Home row → See all). */
@Composable
fun GridScreen(s: Screen.Grid) {
    val nav = LocalNav.current
    val source = remember(s) { gridSource(s) }
    Column(Modifier.fillMaxSize()) {
        Heading(s.name, RailInset)
        PosterGrid(s, { page -> source(nav.api, page) }, Modifier.fillMaxSize(), top = 4.dp)
    }
}
