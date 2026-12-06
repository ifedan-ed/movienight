package com.example.movienight.tv.ui

import com.example.movienight.tv.attempt
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.runtime.Composable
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
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.tv.material3.Text
import com.example.movienight.tv.api.Card
import com.example.movienight.tv.api.History
import com.example.movienight.tv.api.Lists
import com.example.movienight.tv.api.Me
import com.example.movienight.tv.api.Page
import kotlinx.coroutines.launch
import kotlinx.serialization.Serializable

private val POSTER = 112.dp

/** A poster that opens its title; a green dot when a library has it. */
@Composable
fun Poster(c: Card, modifier: Modifier = Modifier) {
    val nav = LocalNav.current
    PosterCard(nav.api.image(c.poster), c.title, POSTER, { nav.title(c.mediaType, c.tmdbId) }, modifier, mark = if (c.inLibrary) Palette.ok else null)
}

// ---------------------------------------------------------------- Movies / Shows

private val SORTS = listOf("popularity.desc" to "Popular", "vote_average.desc" to "Top rated", "primary_release_date.desc" to "Newest")

@Serializable private data class Genre(val id: Int, val name: String)
@Serializable private data class Genres(val genres: List<Genre> = emptyList())

/** Movies or Shows: sort and genre as chips, then a grid of posters that
 * loads more as the focus nears its end (PosterGrid). Back from a title,
 * the same sort, genre and poster. */
@Composable
fun DiscoverScreen(media: String) {
    val nav = LocalNav.current
    val place = LocalPlace.current
    // The page's place keeps "sort|genre".
    val saved = place.sub?.split('|')
    var sort by remember(media) { mutableStateOf(saved?.getOrNull(0)?.takeIf { v -> SORTS.any { it.first == v } } ?: SORTS[0].first) }
    var genre by remember(media) { mutableStateOf(saved?.getOrNull(1)?.toIntOrNull()) }
    LaunchedEffect(sort, genre) { place.sub = "$sort|${genre ?: ""}" }
    val genres by produceState(emptyList<Genre>(), media) { value = attempt { nav.api.get<Genres>("/api/v1/genres?media=$media").genres }.getOrDefault(emptyList()) }
    val firstChip = remember { FocusRequester() }
    LaunchedEffect(media) { if (!place.restoring) attempt { firstChip.requestFocus() } }
    Column(Modifier.fillMaxSize()) {
        Heading(if (media == "tv") "Shows" else "Movies", RailInset)
        LazyRow(contentPadding = PaddingValues(start = RailInset, end = Tv.safeX, top = 2.dp, bottom = 6.dp), horizontalArrangement = Arrangement.spacedBy(10.dp)) {
            items(SORTS, key = { it.first }) { (v, label) -> TvChip(label, sort == v, { sort = v }, if (v == SORTS[0].first) Modifier.focusRequester(firstChip) else Modifier) }
            item { androidx.compose.foundation.layout.Spacer(Modifier.padding(horizontal = 8.dp)) }
            item { TvChip("All genres", genre == null, { genre = null }) }
            items(genres, key = { "g${it.id}" }) { g -> TvChip(g.name, genre == g.id, { genre = g.id }) }
        }
        PosterGrid(Triple(media, sort, genre), { page ->
            val qs = "media=$media&sort=$sort&page=$page" + (genre?.let { "&genre=$it" } ?: "")
            nav.api.get<Page>("/api/v1/discover?$qs")
        }, Modifier.fillMaxSize(), first = false)
    }
}

// ---------------------------------------------------------------- My lists

/** A My lists row before its cards are in: its name and its whole
 * collection (whose first page is the row). */
data class ListRowSpec(val id: String, val title: String, val open: Screen.Grid)

/**
 * My lists' rows, in order: Watchlist, Favorites and Your ratings, then
 * every list the person can see (theirs first, then starred, pinned and
 * the rest; the server's order within each). the owner picks which lists go
 * on Home on the phone or the website; here they are all. One the server
 * counts as empty is left out without asking for its page (a smart list's
 * count is unknown: it is asked for, and left out if empty).
 */
fun listRows(out: Lists): List<ListRowSpec> {
    val fixed = listOf(Triple("watchlist", "Watchlist", out.watchlist), Triple("favorites", "Favorites", out.favorites),
        Triple("ratings", "Your ratings", out.ratings))
        .filter { (_, _, tile) -> tile == null || tile.count > 0 }
        .map { (kind, name, _) -> ListRowSpec(kind, name, Screen.Grid(kind, name)) }
    val lists = out.lists.filter { it.count != 0 }
        .sortedBy { l -> when { l.group == "mine" -> 0; l.starred -> 1; l.pinned -> 2; else -> 3 } }
        .map { l -> ListRowSpec("list-${l.id}", l.name, Screen.Grid("list", l.name, l.id)) }
    return fixed + lists
}

/** How many rows past the one coming into view have their first page asked
 * for too, so the row under the focus is in before Down reaches it. */
const val LIST_PREFETCH = 2

/** The row indexes to load when row [at] of [size] comes into view: it and
 * the [LIST_PREFETCH] after it. */
fun prefetchRange(at: Int, size: Int): IntRange = at..minOf(at + LIST_PREFETCH, size - 1)

/**
 * Watchlist, Favorites and Ratings, then every list the person can see
 * ([listRows]), each a row of its first page. Rows are lazy: a row's first
 * page is asked for as it comes into view (with the next two), so a person
 * with a hundred lists waits for none but the first few. The row's name,
 * or See all at its end, opens the whole collection as a grid. Back from a
 * title or a grid, the same row and card.
 */
@Composable
fun ListsScreen() {
    val nav = LocalNav.current
    val api = nav.api
    val place = LocalPlace.current
    val specs by produceState<List<ListRowSpec>?>(null) {
        value = attempt { listRows(api.get<Lists>("/api/v1/lists")) }.getOrDefault(emptyList())
    }
    // Each row's first page once it is in (empty: nothing, or it failed).
    val pages = remember { mutableStateMapOf<String, List<Card>>() }
    val asked = remember { HashSet<String>() }
    val scope = rememberCoroutineScope()
    val ensure: (Int) -> Unit = { at ->
        val all = specs.orEmpty()
        if (at in all.indices) for (i in prefetchRange(at, all.size)) {
            val r = all[i]
            if (asked.add(r.id)) scope.launch {
                pages[r.id] = attempt { gridSource(r.open)(api, 1).items }.getOrDefault(emptyList())
            }
        }
    }
    // Shown again: the row that had the focus is asked for first, and the
    // page counts as ready once it is in (its card then takes the focus).
    val restoreRow = if (place.restoring) place.focus?.substringBefore('|') else null
    val restoreAt = specs?.indexOfFirst { it.id == restoreRow } ?: -1
    LaunchedEffect(restoreAt) { if (restoreAt >= 0) ensure(restoreAt) }
    val ready = specs != null && (restoreAt < 0 || pages.containsKey(restoreRow))

    val list = rememberLazyListState()
    val firstRow = remember { FocusRequester() }
    // The first row with cards: rows before it are still loading, or empty.
    val firstShown = specs?.firstOrNull { pages[it.id]?.isEmpty() != true }?.takeIf { !pages[it.id].isNullOrEmpty() }?.id
    var focused by remember { mutableStateOf(false) }
    LaunchedEffect(firstShown) {
        if (firstShown != null && !focused && !place.restoring) { focused = true; attempt { firstRow.requestFocus() } }
    }
    RestoreRows(list, ready = ready, indexOf = { row -> specs?.indexOfFirst { it.id == row }?.let { if (it >= 0) it + 1 else -1 } ?: -1 },
        fallback = { firstRow.requestFocus() })
    val all = specs
    val allEmpty = all != null && (all.isEmpty() || all.all { pages[it.id]?.isEmpty() == true })
    LazyColumn(Modifier.fillMaxSize(), state = list, contentPadding = PaddingValues(bottom = 60.dp)) {
        item { Heading("My lists", RailInset) }
        itemsIndexed(all.orEmpty(), key = { _, r -> r.id }) { i, r ->
            LaunchedEffect(r.id) { ensure(i) }
            val cards = pages[r.id]
            when {
                // Not in yet: the name and a poster-high space, so the rows
                // below stay out of view (and unasked) until they scroll in.
                cards == null -> Column(Modifier.testTag("list-row-loading")) {
                    Text(r.title, color = Palette.text3, fontSize = Tv.row, fontWeight = FontWeight.Bold, modifier = Modifier.padding(start = RailInset, top = 6.dp))
                    androidx.compose.foundation.layout.Spacer(Modifier.height(POSTER * 1.5f + 60.dp))
                }
                cards.isEmpty() -> {}
                else -> CardRow(r.title, cards, { it.key }, RailInset, Modifier.testTag("list-row-$i"), id = r.id, first = if (r.id == firstShown) firstRow else null,
                    seeAll = { nav.push(r.open) }) { c, m -> Poster(c, m) }
            }
        }
        if (allEmpty) item { Message("Nothing here yet.") }
    }
}

// ---------------------------------------------------------------- Profile

/** Who is watching, Switch profile, Sign out of this TV, Recently watched
 * and Your requests (each opens whole as a grid). The account's settings
 * are on the phone and the website. */
@Composable
fun ProfileScreen() {
    val nav = LocalNav.current
    val api = nav.api
    val place = LocalPlace.current
    val me by produceState<Me?>(null) { value = attempt { api.get<Me>("/api/v1/me") }.getOrNull() }
    val history by produceState<List<com.example.movienight.tv.api.HistoryItem>?>(null) {
        value = attempt { api.get<History>("/api/v1/history?page=1").items }.getOrDefault(emptyList()).filter { it.card != null }.take(20)
    }
    val requests by produceState<List<Card>?>(null) {
        value = attempt { api.get<Page>("/api/v1/requests?mine=true&page=1").items }.getOrDefault(emptyList())
    }
    val first = remember { FocusRequester() }
    val scope = rememberCoroutineScope()
    val list = rememberLazyListState()
    LaunchedEffect(me) { if (me != null && !place.restoring) attempt { first.requestFocus() } }
    RestoreRows(list, ready = me != null && history != null && requests != null, indexOf = { row ->
        when (row) {
            "history" -> 2
            "requests" -> if (history.isNullOrEmpty()) 2 else 3
            else -> -1
        }
    }, fallback = { first.requestFocus() })
    LazyColumn(Modifier.fillMaxSize(), state = list, contentPadding = PaddingValues(bottom = 60.dp)) {
        item {
            val m = me
            Row(Modifier.padding(start = RailInset, top = Tv.safeY + 10.dp), horizontalArrangement = Arrangement.spacedBy(18.dp),
                verticalAlignment = androidx.compose.ui.Alignment.CenterVertically) {
                if (m != null) Avatar(if (m.profileCount > 1) m.profile.name else m.displayName ?: m.user, m.profile.colour, 72.dp)
                Column {
                    Text(m?.let { if (it.profileCount > 1) it.profile.name else it.displayName ?: it.user } ?: "", color = Palette.text, fontSize = Tv.title, fontWeight = FontWeight.Black)
                    Text(nav.session.server.removePrefix("https://"), color = Palette.text3, fontSize = Tv.body)
                }
            }
        }
        item {
            Row(Modifier.padding(start = RailInset, top = 20.dp), horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                if ((me?.profileCount ?: 1) > 1) TvButton("Switch profile", { nav.picking = true }, Modifier.focusRequester(first), icon = "user", tag = "profile-switch")
                TvButton("Sign out of this TV", { scope.launch { nav.api.signOutHere() } }, if ((me?.profileCount ?: 1) > 1) Modifier else Modifier.focusRequester(first), icon = "x", tag = "profile-signout")
            }
        }
        history?.takeIf { it.isNotEmpty() }?.let { h0 ->
            item("history") {
                CardRow("Recently watched", h0, { it.ids.firstOrNull() ?: it.hashCode() }, RailInset, Modifier.padding(top = 20.dp), id = "history",
                    seeAll = { nav.grid("history", "Watched") }) { h, m ->
                    val c = h.card!!
                    PosterCard(api.image(c.poster), c.title, POSTER, {
                        if (h.mediaType == "episode" && h.season != null) nav.title("tv", c.tmdbId, h.season, h.episode) else nav.title(c.mediaType, c.tmdbId)
                    }, m)
                }
            }
        }
        requests?.takeIf { it.isNotEmpty() }?.let { r ->
            item("requests") {
                CardRow("Your requests", r, { it.key }, RailInset, id = "requests", seeAll = { nav.grid("requests", "Your requests") }) { c, m -> Poster(c, m) }
            }
        }
    }
}
