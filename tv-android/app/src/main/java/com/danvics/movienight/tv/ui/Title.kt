package com.example.movienight.tv.ui

import com.example.movienight.tv.attempt
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.tv.material3.Text
import com.example.movienight.tv.api.ApiError
import androidx.compose.runtime.mutableStateMapOf
import com.example.movienight.tv.api.Episode
import com.example.movienight.tv.api.EpisodeMark
import com.example.movienight.tv.api.ShowRequestIn
import androidx.compose.ui.platform.testTag
import com.example.movienight.tv.api.canRequest
import com.example.movienight.tv.api.Me
import com.example.movienight.tv.api.NextEpisodeOut
import com.example.movienight.tv.api.Related
import com.example.movienight.tv.api.SeasonOut
import com.example.movienight.tv.api.TitleDetail
import com.example.movienight.tv.api.TitleState
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonObject

/** Worth resuming: past the first half minute and not at the credits (the website's rule). */
private fun resumable(pos: Int, dur: Int?) = pos >= 30 && (dur == null || dur == 0 || pos < dur * 0.95)

@Serializable
private data class RequestOut(val already: Boolean = false, val state: TitleState = TitleState(),
    val episodes: List<com.example.movienight.tv.api.EpisodeRequestState> = emptyList())

/**
 * A title: the backdrop across the screen, the name, one line of facts and
 * the story; the focus starts on Resume (with what is left) or Play, then
 * Start over and Watchlist; a show's seasons and episodes as a row; More
 * like this. A title no library has gets Request (one press) or how far its
 * request is. Nothing else: ratings, comments and lists are the phone's.
 */
@OptIn(androidx.compose.foundation.ExperimentalFoundationApi::class)
@Composable
fun TitleScreen(s: Screen.Title) {
    val nav = LocalNav.current
    val api = nav.api
    val base = "/api/v1/title/${s.media}/${s.id}"
    var reload by remember { mutableIntStateOf(0) }
    val detail by produceState<Result<TitleDetail>?>(null, s, reload) { value = attempt { api.get<TitleDetail>(base) } }
    val next by produceState<NextEpisodeOut?>(null, s, reload) { if (s.media == "tv") value = attempt { api.get<NextEpisodeOut>("$base/next") }.getOrNull() }
    val related by produceState<Related?>(null, s) { value = attempt { api.get<Related>("$base/related") }.getOrNull() }
    // Who is watching: a kid whose requests are off gets no Request buttons
    // (as on the website); unknown (offline) counts as allowed, the server decides.
    val me by produceState<Me?>(null) { value = attempt { api.get<Me>("/api/v1/me") }.getOrNull() }
    val canRequest = me?.profile?.canRequest() ?: true
    val d = detail?.getOrNull()
    if (d == null) {
        detail?.exceptionOrNull()?.let { e -> Box(Modifier.fillMaxSize(), contentAlignment = androidx.compose.ui.Alignment.Center) { Message(e.message ?: "Not found", action = "Try again" to { reload += 1 }) } }
        return
    }
    var state by remember(d) { mutableStateOf(d.state) }
    val scope = rememberCoroutineScope()
    var note by remember { mutableStateOf<String?>(null) }
    var listsOpen by remember { mutableStateOf(false) }
    val listsFocus = remember { FocusRequester() }

    // What Play does: a show plays the episode in progress, else the next one to watch.
    val r = d.resume?.takeIf { resumable(it.positionS, it.durationS) }
    val target: Pair<Int?, Int?> = when {
        s.media == "movie" -> null to null
        r?.season != null && r.episode != null -> r.season to r.episode
        next?.next != null -> next!!.next!!.season to next!!.next!!.episode
        else -> (d.seasons.firstOrNull { it.number > 0 } ?: d.seasons.firstOrNull())?.number to 1
    }
    val label = target.first?.let { "S$it · E${target.second}" }
    val left = r?.durationS?.let { ((it - r.positionS) / 60).coerceAtLeast(1) }
    val playFocus = remember { FocusRequester() }
    // The title page's place: shown again (back from the player, or the app
    // coming back), the button, episode or card that had the focus takes it
    // back (keepFocus); Resume or Play when that is gone. A link to an
    // episode focuses that episode (Episodes).
    val place = LocalPlace.current
    val list = rememberLazyListState()
    val hasEpisodes = s.media == "tv" && d.seasons.isNotEmpty()
    LaunchedEffect(d.key) {
        if (!place.restoring || place.focus == null) {
            place.restoring = false
            if (s.episode == null) attempt { playFocus.requestFocus() }
            return@LaunchedEffect
        }
        delay(RESTORE_WAIT_MS)
        if (place.restoring) { place.restoring = false; attempt { playFocus.requestFocus() } }
    }
    // More like this is below the screen: scrolled to first, so its card is
    // there to take the focus back.
    LaunchedEffect(related) {
        if (related != null && place.restoring && place.inRow("related")) list.scrollToItem(if (hasEpisodes) 2 else 1)
    }

    Box(Modifier.fillMaxSize()) {
        Backdrop(api.image(d.backdrop ?: d.poster, "w1280"))
        androidx.compose.runtime.CompositionLocalProvider(androidx.compose.foundation.gestures.LocalBringIntoViewSpec provides MinimalScroll) {
        LazyColumn(Modifier.fillMaxSize(), state = list, contentPadding = PaddingValues(bottom = 50.dp)) {
            item("head") {
                // The words keep to the left 600 dp (the backdrop shows on the
                // right); the buttons may run wider.
                Column(Modifier.padding(start = Tv.safeX, end = Tv.safeX, top = Tv.safeY + 40.dp).heightIn(min = 320.dp)) {
                    Text(d.title, color = Palette.text, fontSize = Tv.hero * 1.15f, fontWeight = FontWeight.Black, maxLines = 2, overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.widthIn(max = 600.dp).testTag("title-name"))
                    val facts = listOfNotNull(
                        d.year?.toString(),
                        if (s.media == "tv") d.seasonCount?.let { "$it season${if (it > 1) "s" else ""}" } else d.runtime?.let { "${it / 60} h ${it % 60} min" },
                        d.certification, d.vote?.let { "★ $it" }, d.genres.take(3).joinToString(", ").ifEmpty { null },
                    ).joinToString("  ·  ")
                    Text(facts, color = Palette.text2, fontSize = Tv.body, fontWeight = FontWeight.SemiBold, modifier = Modifier.padding(top = 8.dp).widthIn(max = 600.dp))
                    d.overview?.let { Text(it, color = Palette.text, fontSize = Tv.body, maxLines = 4, overflow = TextOverflow.Ellipsis, modifier = Modifier.padding(top = 12.dp).widthIn(max = 600.dp)) }
                    if (r != null) {
                        Column(Modifier.padding(top = 14.dp).width(320.dp)) {
                            Box(Modifier.fillMaxWidth().height(5.dp).background(Color(0x33FFFFFF), RoundedCornerShape(3.dp))) {
                                Box(Modifier.fillMaxWidth(((r.percent ?: 0).coerceIn(3, 100)) / 100f).height(5.dp).background(Palette.accent, RoundedCornerShape(3.dp)))
                            }
                            Text(listOfNotNull(label, left?.let { "$it min left" }).joinToString("  ·  "), color = Palette.text2, fontSize = Tv.small, modifier = Modifier.padding(top = 6.dp))
                        }
                    }
                    Row(Modifier.padding(top = 20.dp), horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                        if (state.inLibrary) {
                            TvButton(
                                if (r != null) "Resume" + (label?.let { " $it" } ?: "") else "Play" + (label?.let { " $it" } ?: ""),
                                { nav.play(s.media, s.id, target.first, target.second) },
                                Modifier.focusRequester(playFocus).then(keepFocus("title-play")), icon = "play", accent = true, tag = "title-play",
                            )
                            if (r != null) TvButton("Start over", { nav.play(s.media, s.id, target.first, target.second, fromStart = true) },
                                keepFocus("title-start-over"), icon = "refresh", tag = "title-start-over")
                        } else {
                            val status = when (state.request) {
                                "processing", "partial" -> "Downloading"
                                "pending" -> "Requested"
                                "available" -> "Available in a moment"
                                "approval" -> "Asked a grown-up"
                                else -> null
                            }
                            // A film: Request. A show: Request all (its seasons one by
                            // one are under the season chips).
                            val ask = if (s.media == "tv") "Request all" else "Request"
                            TvButton(status ?: if (canRequest) ask else "Not in the library", {
                                if (status == null && canRequest) scope.launch {
                                    try {
                                        val res = api.post<RequestOut, JsonObject>("$base/request", JsonObject(emptyMap()))
                                        state = res.state
                                        note = when {
                                            res.state.request == "approval" -> "Asked a grown-up"
                                            res.already -> "Already requested"
                                            else -> "Requested"
                                        }
                                    } catch (e: ApiError) { note = e.message }
                                }
                            }, Modifier.focusRequester(playFocus).then(keepFocus("title-request")), icon = if (status == null && canRequest) "download" else "clock", accent = status == null && canRequest, tag = "title-request")
                        }
                        TvButton(if (state.watchlist) "In watchlist" else "Watchlist", {
                            val on = !state.watchlist
                            state = state.copy(watchlist = on)
                            scope.launch {
                                try { if (on) api.postEmpty("$base/watchlist") else api.delete("$base/watchlist") }
                                catch (e: ApiError) { state = state.copy(watchlist = !on); note = e.message }
                            }
                        }, keepFocus("title-watchlist"), icon = if (state.watchlist) "bookmarkFill" else "bookmark", tag = "title-watchlist")
                        // Favorite, as on the website (POST/DELETE .../favorite).
                        TvButton(if (state.favorite) "Favorited" else "Favorite", {
                            val on = !state.favorite
                            state = state.copy(favorite = on)
                            scope.launch {
                                try { if (on) api.postEmpty("$base/favorite") else api.delete("$base/favorite") }
                                catch (e: ApiError) { state = state.copy(favorite = !on); note = e.message }
                            }
                        }, keepFocus("title-favorite"), icon = if (state.favorite) "heartFill" else "heart", tag = "title-favorite")
                        TvButton("Add to list", { listsOpen = true }, Modifier.focusRequester(listsFocus).then(keepFocus("title-lists")), icon = "lists", tag = "title-lists")
                    }
                    note?.let { Text(it, color = Palette.text2, fontSize = Tv.small, modifier = Modifier.padding(top = 10.dp)) }
                }
            }
            if (hasEpisodes) item("episodes") {
                Episodes(d, s.season ?: target.first ?: 1, s.episode)
            }
            related?.recommendations?.takeIf { it.isNotEmpty() }?.let { recs ->
                item("related") {
                    CardRow("More like this", recs, { it.key }, Tv.safeX, id = "related") { c, m ->
                        PosterCard(api.image(c.poster), c.title, 112.dp, { nav.title(c.mediaType, c.tmdbId) }, m, mark = if (c.inLibrary) Palette.ok else null)
                    }
                }
            }
        }
        }
        // Add to list: the person's lists, a check on those with this title.
        if (listsOpen) ListsPanel(s.media, s.id, onClose = { listsOpen = false; attempt { listsFocus.requestFocus() } })
    }
}

/** A show's seasons as chips, and the season's episodes as a row of stills.
 * OK on an episode in a library plays it. */
@Composable
private fun Episodes(d: TitleDetail, startSeason: Int, focusEpisode: Int?) {
    val nav = LocalNav.current
    val api = nav.api
    val scope = rememberCoroutineScope()
    // The season shown is the page's place too (shown again, the same season).
    val place = LocalPlace.current
    var season by remember(d.key) { mutableIntStateOf(place.sub?.toIntOrNull() ?: startSeason) }
    LaunchedEffect(season) { place.sub = season.toString() }
    val eps by produceState<SeasonOut?>(null, season) { value = attempt { api.get<SeasonOut>("/api/v1/title/tv/${d.tmdbId}/season/$season") }.getOrNull() }
    // What was asked from this page, per episode, on top of what the season said.
    val asked = remember(d.key) { mutableStateMapOf<Pair<Int, Int>, String>() }
    var note by remember(season) { mutableStateOf<String?>(null) }
    val requestOf = { e: Episode -> asked[season to e.number] ?: e.request }
    val requestable = { e: Episode -> eps?.canRequest == true && !e.inLibrary && requestOf(e) == null }
    // A request (whole season, or one episode): what it asked is shown at
    // once as the server answered it (or Requested / Asked a grown-up).
    val send: (ShowRequestIn, List<Int>) -> Unit = { body, numbers ->
        scope.launch {
            try {
                val res = api.post<RequestOut, ShowRequestIn>("/api/v1/title/tv/${d.tmdbId}/request", body)
                val fallback = if (res.state.request == "approval") "approval" else "pending"
                numbers.forEach { n -> asked[season to n] = res.episodes.firstOrNull { it.season == season && it.episode == n }?.request ?: fallback }
                note = when {
                    fallback == "approval" -> "Asked a grown-up"
                    res.already -> "Already requested"
                    else -> null
                }
            } catch (e: ApiError) { note = e.message }
        }
    }
    val focusEp = remember { FocusRequester() }
    LaunchedEffect(eps, focusEpisode) { if (focusEpisode != null && eps != null && !place.restoring) attempt { focusEp.requestFocus() } }
    Column(Modifier.padding(top = 8.dp)) {
        LazyRow(contentPadding = PaddingValues(horizontal = Tv.safeX, vertical = 8.dp), horizontalArrangement = Arrangement.spacedBy(10.dp)) {
            items(d.seasons, key = { it.number }) { x ->
                TvChip(if (x.number == 0) "Specials" else "Season ${x.number}", x.number == season, { season = x.number },
                    keepFocus("season|${x.number}"), tag = "season-${x.number}")
            }
        }
        val e0 = eps
        if (e0 != null && e0.number == season) {
            val open = e0.episodes.filter(requestable)
            // Request season while any of its episodes is left to ask for;
            // otherwise the season's own status, when it has one.
            val word = seasonStatusWord(d.seasons.firstOrNull { it.number == season }?.status)
            Row(Modifier.padding(start = Tv.safeX, top = 2.dp, bottom = 4.dp), verticalAlignment = androidx.compose.ui.Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                if (open.isNotEmpty()) {
                    TvButton("Request ${if (season == 0) "specials" else "season $season"}", { send(ShowRequestIn(seasons = listOf(season)), open.map { it.number }) },
                        keepFocus("season-request|$season"), icon = "download", tag = "season-request")
                } else if (word != null && e0.episodes.none { it.inLibrary }) {
                    Text(word, color = Palette.text2, fontSize = Tv.body, fontWeight = FontWeight.SemiBold, modifier = Modifier.testTag("season-request-status"))
                }
                note?.let { Text(it, color = Palette.text2, fontSize = Tv.small, modifier = Modifier.testTag("season-request-note")) }
            }
        }
        val list = eps?.episodes.orEmpty()
        CardRow(null, list, { it.number }, Tv.safeX, id = "episodes") { e, m ->
            // An episode no library has: its request status, or OK requests it.
            val ask = requestable(e) && e.aired
            val sub = listOfNotNull(
                if (e.watched > 0) "Watched" else null, e.runtime?.let { "$it min" },
                when {
                    !e.aired -> e.airDate?.let { "Airs $it" } ?: "Not aired yet"
                    e.inLibrary -> null
                    requestOf(e) != null -> seasonStatusWord(requestOf(e))
                    ask -> "OK to request"
                    else -> "Not in the library"
                },
            ).joinToString("  ·  ")
            WideCard(api.image(e.still, "w300"), "${e.number}. ${e.name}", sub, 230.dp,
                {
                    when {
                        e.inLibrary -> nav.play("tv", d.tmdbId, season, e.number)
                        ask -> send(ShowRequestIn(episodes = listOf(EpisodeMark(season, e.number))), listOf(e.number))
                    }
                },
                m.then(if (e.number == focusEpisode) Modifier.focusRequester(focusEp) else Modifier).testTag("episode-${e.number}"), dim = !e.inLibrary)
        }
    }
}


/** What a season's request status reads as; null when nothing is asked for. */
fun seasonStatusWord(status: String?): String? = when (status) {
    "processing", "partial" -> "Downloading"
    "pending" -> "Requested"
    "available" -> "Available"
    "approval" -> "Asked a grown-up"
    null, "" -> null
    else -> "Requested"
}


