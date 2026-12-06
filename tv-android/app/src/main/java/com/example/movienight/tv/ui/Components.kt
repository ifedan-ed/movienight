package com.example.movienight.tv.ui

import com.example.movienight.tv.attempt
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.focusRestorer
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.tv.material3.Border
import androidx.tv.material3.Button
import androidx.tv.material3.ButtonDefaults
import androidx.tv.material3.Card
import androidx.tv.material3.CardDefaults
import androidx.tv.material3.Text
import coil3.compose.AsyncImage
import kotlinx.coroutines.delay

/** The focus look on a card: a white ring and a lift (CardDefaults.scale). */
private val focusBorder = Border(BorderStroke(3.dp, Color.White), shape = RoundedCornerShape(10.dp))

/** A poster, 2:3. OK opens it; focus tells the page (Home's spotlight). */
@Composable
fun PosterCard(
    image: String?,
    title: String,
    width: Dp,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    onFocus: () -> Unit = {},
    mark: Color? = null,
) {
    Card(
        onClick = onClick,
        modifier = modifier
            .width(width)
            .height(width * 1.5f)
            .onFocusChanged { if (it.isFocused) onFocus() },
        shape = CardDefaults.shape(RoundedCornerShape(10.dp)),
        scale = CardDefaults.scale(focusedScale = 1.08f),
        border = CardDefaults.border(focusedBorder = focusBorder),
        colors = CardDefaults.colors(containerColor = Palette.surface2),
    ) {
        Box(Modifier.fillMaxSize()) {
            if (image != null) {
                AsyncImage(model = image, contentDescription = title, contentScale = ContentScale.Crop, modifier = Modifier.fillMaxSize())
            } else {
                Text(title, color = Palette.text3, fontSize = Tv.small, modifier = Modifier.align(Alignment.Center).padding(8.dp))
            }
            // In a library: it plays.
            if (mark != null) {
                Box(Modifier.align(Alignment.TopEnd).padding(6.dp).size(12.dp).background(mark, CircleShape))
            }
        }
    }
}

/** A wide 16:9 card: Continue watching, an episode. Its name sits on the
 * picture; a bar shows how far it was watched. */
@Composable
fun WideCard(
    image: Any?,
    title: String,
    subtitle: String?,
    width: Dp,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    progress: Int = 0,
    dim: Boolean = false,
    onFocus: () -> Unit = {},
) {
    Card(
        onClick = onClick,
        modifier = modifier
            .width(width)
            .height(width * 9f / 16f)
            .onFocusChanged { if (it.isFocused) onFocus() },
        shape = CardDefaults.shape(RoundedCornerShape(10.dp)),
        scale = CardDefaults.scale(focusedScale = 1.06f),
        border = CardDefaults.border(focusedBorder = focusBorder),
        colors = CardDefaults.colors(containerColor = Palette.surface2),
    ) {
        Box(Modifier.fillMaxSize()) {
            if (image != null) {
                AsyncImage(model = image, contentDescription = null, contentScale = ContentScale.Crop,
                    modifier = Modifier.fillMaxSize(), alpha = if (dim) 0.5f else 1f)
            }
            Box(Modifier.fillMaxSize().background(Brush.verticalGradient(0.4f to Color.Transparent, 1f to Color(0xE6000000))))
            Column(Modifier.align(Alignment.BottomStart).padding(10.dp)) {
                Text(title, color = Palette.text, fontSize = Tv.body, fontWeight = FontWeight.Bold, maxLines = 1, overflow = TextOverflow.Ellipsis)
                if (!subtitle.isNullOrBlank()) {
                    Text(subtitle, color = Palette.text2, fontSize = Tv.small, maxLines = 1, overflow = TextOverflow.Ellipsis)
                }
            }
            if (progress > 0) {
                Box(Modifier.align(Alignment.BottomStart).fillMaxWidth().height(4.dp).background(Color(0x33FFFFFF))) {
                    Box(Modifier.fillMaxWidth(progress.coerceIn(3, 100) / 100f).height(4.dp).background(Palette.accent))
                }
            }
        }
    }
}

/** How many frames a page tries to put its focus back while the thing comes on screen. */
private const val KEEP_TRIES = 15

/**
 * Remembers this button or card as the page's focus under [key] (and its
 * [index] in its row) in the page's place (LocalPlace), and, when the page
 * is shown again (back from a title or the player, or after the app comes
 * back), takes the focus back. Pages skip their own first focus while
 * [Place.restoring] is set and fall back to it when nothing took it.
 */
@Composable
fun keepFocus(key: String, index: Int = 0): Modifier {
    val place = LocalPlace.current
    val mark = Modifier.onFocusChanged {
        if (it.isFocused) { place.focus = key; place.col = index; place.restoring = false }
    }
    if (!place.restoring || place.focus != key) return mark
    val fr = remember { FocusRequester() }
    LaunchedEffect(Unit) {
        // The card may only just be on screen (a row scrolled to it): try
        // over the next few frames until it has the focus.
        repeat(KEEP_TRIES) {
            if (!place.restoring) return@LaunchedEffect
            attempt { fr.requestFocus() }
            delay(32)
        }
    }
    return mark.focusRequester(fr)
}

/** The row and card a place's focus names ("row|card"), when it is in row [id]. */
fun Place.inRow(id: String): Boolean = focus?.startsWith("$id|") == true

/**
 * A row: its name, then its cards sideways. focusRestorer brings the focus
 * back to the card left last when the row is entered again (Up, Down), as
 * TV apps do, and `first` lets a page put the focus on the row's first card
 * when it opens. With an [id], the focused card is the page's place
 * ("id|card key"): shown again, the row starts at that card and it takes
 * the focus back (keepFocus).
 */
@OptIn(ExperimentalComposeUiApi::class)
@Composable
fun <T> CardRow(
    title: String?,
    items: List<T>,
    key: (T) -> Any,
    start: Dp,
    modifier: Modifier = Modifier,
    state: LazyListState? = null,
    first: FocusRequester? = null,
    gap: Dp = 14.dp,
    id: String? = null,
    /** The row's name as a button (and a See all card at its end): the whole collection. */
    seeAll: (() -> Unit)? = null,
    /** With [seeAll]: whether the row's name is a button too. Home keeps
     * its names plain, so Up and Down go card row to card row, and See all
     * is the card at the row's end. */
    titleAction: Boolean = true,
    card: @Composable (item: T, modifier: Modifier) -> Unit,
) {
    if (items.isEmpty()) return
    val place = LocalPlace.current
    // Shown again with the focus in this row: start scrolled to that card,
    // so it is on screen to take the focus.
    // The card is found by its key (Continue watching reorders itself after
    // a play), else by where it was.
    val back = id != null && place.restoring && place.inRow(id)
    val startAt = if (!back) 0 else items.indexOfFirst { "$id|${key(it)}" == place.focus }.takeIf { it >= 0 } ?: place.col.coerceIn(0, items.lastIndex)
    val rowState = state ?: rememberLazyListState(initialFirstVisibleItemIndex = startAt)
    Column(modifier) {
        if (title != null && seeAll != null && titleAction) {
            RowTitleButton(title, seeAll, Modifier.padding(start = start - 10.dp, top = 2.dp).then(if (id != null) keepFocus("$id|title") else Modifier))
        } else if (title != null) {
            Text(title, color = Palette.text, fontSize = Tv.row, fontWeight = FontWeight.Bold,
                modifier = Modifier.padding(start = start, top = 6.dp))
        }
        LazyRow(
            state = rowState,
            modifier = Modifier.focusRestorer(),
            contentPadding = PaddingValues(start = start, end = Tv.safeX, top = 12.dp, bottom = 14.dp),
            horizontalArrangement = Arrangement.spacedBy(gap),
        ) {
            itemsIndexed(items, key = { _, it -> key(it) }) { i, item ->
                val m = if (i == 0 && first != null) Modifier.focusRequester(first) else Modifier
                card(item, if (id != null) m.then(keepFocus("$id|${key(item)}", i)) else m)
            }
            if (seeAll != null) item("see-all") {
                SeeAllCard(seeAll, if (id != null) keepFocus("$id|see-all", items.size) else Modifier)
            }
        }
    }
}

/** A row's name that opens the whole collection: plain text until it has
 * the focus, then a pill with an arrow. */
@Composable
fun RowTitleButton(title: String, onClick: () -> Unit, modifier: Modifier = Modifier) {
    Button(
        onClick = onClick,
        modifier = modifier,
        shape = ButtonDefaults.shape(CircleShape),
        colors = ButtonDefaults.colors(
            containerColor = Color.Transparent, contentColor = Palette.text,
            focusedContainerColor = Color.White, focusedContentColor = Color(0xFF0B0D12),
        ),
        contentPadding = PaddingValues(horizontal = 10.dp, vertical = 4.dp),
    ) {
        Text(title, fontSize = Tv.row, fontWeight = FontWeight.Bold, maxLines = 1)
        Spacer(Modifier.width(6.dp))
        Icon("right", color = androidx.tv.material3.LocalContentColor.current, size = 18.dp)
    }
}

/** The card at the end of a row that opens the whole collection. */
@Composable
fun SeeAllCard(onClick: () -> Unit, modifier: Modifier = Modifier, width: Dp = 112.dp) {
    Card(
        onClick = onClick,
        modifier = modifier.width(width).height(width * 1.5f).testTag("see-all"),
        shape = CardDefaults.shape(RoundedCornerShape(10.dp)),
        scale = CardDefaults.scale(focusedScale = 1.08f),
        border = CardDefaults.border(focusedBorder = focusBorder),
        colors = CardDefaults.colors(containerColor = Palette.surface2),
    ) {
        Column(Modifier.fillMaxSize(), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.Center) {
            Icon("right", color = Palette.text, size = 28.dp)
            Spacer(Modifier.height(8.dp))
            Text("See all", color = Palette.text, fontSize = Tv.body, fontWeight = FontWeight.Bold)
        }
    }
}

/**
 * A page of rows shown again (back from a title, or the app coming back):
 * once its rows are in ([ready]), the list scrolls to the row that had the
 * focus ([indexOf] its row id: the list's item index, or -1), and that
 * row's card takes the focus itself (CardRow's id, keepFocus). When nothing
 * has taken it after a moment (the card is gone), [fallback] gets it.
 * Does nothing on a first visit: the page puts its own first focus.
 */
@Composable
fun RestoreRows(list: androidx.compose.foundation.lazy.LazyListState, ready: Boolean, indexOf: (String) -> Int, fallback: () -> Unit) {
    val place = LocalPlace.current
    val done = remember { booleanArrayOf(false) }
    LaunchedEffect(ready) {
        if (done[0] || !ready || !place.restoring) return@LaunchedEffect
        done[0] = true
        val row = place.focus?.substringBefore('|')
        val at = if (row == null) -1 else indexOf(row)
        if (at >= 0) list.scrollToItem(at)
        delay(RESTORE_WAIT_MS)
        if (place.restoring) { place.restoring = false; attempt { fallback() } }
    }
}

/** A TV button: a pill, white with dark text while it has the focus. */
@Composable
fun TvButton(
    label: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    icon: String? = null,
    accent: Boolean = false,
    tag: String? = null,
) {
    Button(
        onClick = onClick,
        modifier = modifier.then(if (tag != null) Modifier.testTag(tag) else Modifier),
        shape = ButtonDefaults.shape(CircleShape),
        colors = ButtonDefaults.colors(
            containerColor = if (accent) Palette.accent else Color(0x1FFFFFFF),
            contentColor = if (accent) Palette.accentInk else Palette.text,
            focusedContainerColor = Color.White,
            focusedContentColor = Color(0xFF0B0D12),
        ),
        contentPadding = PaddingValues(horizontal = 22.dp, vertical = 10.dp),
    ) {
        if (icon != null) {
            Icon(icon, color = androidx.tv.material3.LocalContentColor.current, size = 20.dp)
            Spacer(Modifier.width(10.dp))
        }
        Text(label, fontSize = Tv.body, fontWeight = FontWeight.Bold, maxLines = 1)
    }
}

/** A choice among a few (Movies or Shows, a season): filled when chosen. */
@Composable
fun TvChip(label: String, selected: Boolean, onClick: () -> Unit, modifier: Modifier = Modifier, tag: String? = null) {
    Button(
        onClick = onClick,
        modifier = modifier.then(if (tag != null) Modifier.testTag(tag) else Modifier),
        shape = ButtonDefaults.shape(CircleShape),
        colors = ButtonDefaults.colors(
            containerColor = if (selected) Palette.accent.copy(alpha = 0.22f) else Color(0x14FFFFFF),
            contentColor = if (selected) Palette.accent else Palette.text2,
            focusedContainerColor = Color.White,
            focusedContentColor = Color(0xFF0B0D12),
        ),
        contentPadding = PaddingValues(horizontal = 18.dp, vertical = 6.dp),
    ) {
        Text(label, fontSize = Tv.body, fontWeight = FontWeight.SemiBold, maxLines = 1)
    }
}

/** A message in the middle of a page, with an optional action. */
@Composable
fun Message(text: String, modifier: Modifier = Modifier, action: Pair<String, () -> Unit>? = null) {
    Column(modifier.fillMaxWidth().padding(40.dp), horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(16.dp)) {
        Text(text, color = Palette.text2, fontSize = Tv.body)
        if (action != null) TvButton(action.first, action.second)
    }
}

/** The backdrop behind a page: the picture on the right, fading into the
 * page on the left and at the bottom so the text over it stays readable. */
@Composable
fun Backdrop(image: String?, modifier: Modifier = Modifier) {
    Box(modifier.fillMaxSize().background(Palette.bg)) {
        if (image != null) {
            AsyncImage(model = image, contentDescription = null, contentScale = ContentScale.Crop,
                modifier = Modifier.align(Alignment.TopEnd).fillMaxWidth(0.72f).fillMaxHeight(0.85f))
        }
        Box(Modifier.fillMaxSize().background(Brush.horizontalGradient(0f to Palette.bg, 0.38f to Palette.bg.copy(alpha = 0.92f), 0.7f to Palette.bg.copy(alpha = 0.25f), 1f to Color.Transparent)))
        Box(Modifier.fillMaxSize().background(Brush.verticalGradient(0.35f to Color.Transparent, 0.8f to Palette.bg.copy(alpha = 0.95f), 1f to Palette.bg)))
    }
}

/** Space a page leaves at the top for its own heading. */
@Composable
fun Heading(text: String, start: Dp) {
    // One line: a long list name ends in "…" rather than pushing the page down.
    Text(text, color = Palette.text, fontSize = Tv.title, fontWeight = FontWeight.Black, maxLines = 1, overflow = TextOverflow.Ellipsis,
        modifier = Modifier.padding(start = start, end = Tv.safeX, top = Tv.safeY, bottom = 8.dp).testTag("page-heading"))
}

@Composable
fun Gap(h: Dp) = Spacer(Modifier.height(h))

@Composable
fun HRow(content: @Composable () -> Unit) = Row(horizontalArrangement = Arrangement.spacedBy(12.dp), verticalAlignment = Alignment.CenterVertically) { content() }

/**
 * Scrolling that moves only as far as needed to show the focused thing. A
 * TV's default keeps the focused item a third of the way down the screen,
 * which suits rows of posters (Home) but pushes a title page's name off the
 * top as soon as its buttons have the focus.
 */
@OptIn(androidx.compose.foundation.ExperimentalFoundationApi::class)
val MinimalScroll = object : androidx.compose.foundation.gestures.BringIntoViewSpec {
    override fun calculateScrollDistance(offset: Float, size: Float, containerSize: Float): Float {
        val end = offset + size
        return when {
            offset >= 0f && end <= containerSize -> 0f
            offset < 0f || size > containerSize -> offset
            else -> end - containerSize
        }
    }
}

/**
 * No scrolling of its own when the focus moves: for a list that scrolls
 * itself to the focused row (Home), so the two never pull against each other.
 */
@OptIn(androidx.compose.foundation.ExperimentalFoundationApi::class)
val NoFocusScroll = object : androidx.compose.foundation.gestures.BringIntoViewSpec {
    override fun calculateScrollDistance(offset: Float, size: Float, containerSize: Float): Float = 0f
}
