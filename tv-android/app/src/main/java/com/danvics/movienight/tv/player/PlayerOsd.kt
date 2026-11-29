package com.example.movienight.tv.player

import android.text.format.DateFormat
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.focusable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.tv.material3.ClickableSurfaceDefaults
import androidx.tv.material3.Surface
import androidx.tv.material3.Text
import coil3.compose.AsyncImage
import com.example.movienight.tv.ui.Icon
import com.example.movienight.tv.ui.LocalNav
import com.example.movienight.tv.ui.Palette
import com.example.movienight.tv.ui.Tv
import kotlinx.coroutines.delay
import java.util.Date

private val Ink = Color(0xFF0B0D12)

/**
 * The bottom panel: picture, title and episode, the badges, the clock and
 * "Ends at", the seek bar with its preview, and the controls row. Laid out
 * in dp on the TV's 960 x 540 dp screen (1080p and 720p TVs alike), with
 * text no smaller than 13 sp (26 px at 1080p), inside the TV-safe margin.
 */
@Composable
internal fun Osd(
    play: PlaySession,
    toggleFocus: FocusRequester,
    onToggleFocus: (Boolean) -> Unit,
    scrub: Long?,
    onMenu: (Menu) -> Unit,
    onInfo: () -> Unit,
    onSeekFocus: (Boolean) -> Unit,
) {
    val w = play.watch ?: return
    val api = LocalNav.current.api
    val lines = remember(w.title) { titleLines(w.title) }
    val episode = play.episodeInfo
    Box(Modifier.fillMaxSize()) {
        Column(
            Modifier.align(Alignment.BottomStart).fillMaxWidth()
                .background(Brush.verticalGradient(0f to Color.Transparent, 0.22f to Color(0xA6000000), 1f to Color(0xF2050608)))
                .padding(start = Tv.safeX, end = Tv.safeX, top = 56.dp, bottom = Tv.safeY),
        ) {
            Row(verticalAlignment = Alignment.Bottom) {
                // An episode shows its still, a film its poster.
                val still = episode?.still?.let { api.image(it, "w300") }
                val poster = play.info?.poster?.let { api.image(it, "w185") }
                if (still != null) Art(still, 144.dp, 81.dp) else if (poster != null) Art(poster, 60.dp, 90.dp)
                if (still != null || poster != null) Spacer(Modifier.width(18.dp))
                Column(Modifier.weight(1f)) {
                    Text(lines.title, color = Color.White, fontSize = Tv.title, fontWeight = FontWeight.Black, maxLines = 1, overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.testTag("player-title"))
                    val sub = if (lines.code != null) {
                        listOfNotNull(lines.code.replace("E", " E"), episode?.name ?: lines.episode).joinToString(" · ")
                    } else {
                        listOfNotNull(w.year?.toString(), runtimeName(play.info?.runtime), play.info?.certification?.takeIf { it.isNotBlank() }).joinToString(" · ")
                    }
                    if (sub.isNotEmpty()) Text(sub, color = Palette.text2, fontSize = Tv.body, fontWeight = FontWeight.SemiBold, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    // Paused: the plot too, as Kodi's pause screen has it.
                    if (play.paused) {
                        val plot = episode?.overview?.takeIf { it.isNotBlank() } ?: play.info?.overview
                        if (!plot.isNullOrBlank()) {
                            Text(plot, color = Palette.text2, fontSize = Tv.small, maxLines = 2, overflow = TextOverflow.Ellipsis,
                                modifier = Modifier.padding(top = 6.dp).widthIn(max = 620.dp))
                        }
                    }
                    Spacer(Modifier.height(10.dp))
                    Badges(play)
                }
                Spacer(Modifier.width(16.dp))
                Clock(play)
            }
            Spacer(Modifier.height(14.dp))
            SeekBar(play, scrub, onSeekFocus)
            Spacer(Modifier.height(12.dp))
            ControlsRow(play, toggleFocus, onToggleFocus, onMenu, onInfo)
        }
    }
}

@Composable
private fun Art(url: String, width: Dp, height: Dp) {
    AsyncImage(model = url, contentDescription = null, contentScale = ContentScale.Crop,
        modifier = Modifier.size(width, height).background(Palette.surface2, RoundedCornerShape(8.dp))
            .border(1.dp, Color(0x33FFFFFF), RoundedCornerShape(8.dp)))
}

/** The wall clock and when the film ends at this speed, top right of the panel. */
@Composable
private fun Clock(play: PlaySession) {
    val context = LocalContext.current
    val format = remember { DateFormat.getTimeFormat(context) }
    var now by remember { mutableLongStateOf(System.currentTimeMillis()) }
    LaunchedEffect(Unit) { while (true) { now = System.currentTimeMillis(); delay(1000) } }
    Column(horizontalAlignment = Alignment.End) {
        Text(format.format(Date(now)), color = Color.White, fontSize = Tv.title, fontWeight = FontWeight.Bold, modifier = Modifier.testTag("player-clock"))
        if (play.duration > 0) {
            Text("Ends at " + format.format(Date(now + leftMs(play.position, play.duration, play.speed))), color = Palette.text2, fontSize = Tv.body,
                fontWeight = FontWeight.SemiBold, modifier = Modifier.testTag("player-ends"))
        }
    }
}

/** Resolution, HDR, the sound, the subtitle language, a changed speed. */
@Composable
internal fun Badges(play: PlaySession, modifier: Modifier = Modifier) {
    val v = play.videoFormat
    val a = play.audioFormat
    val w = play.watch
    val subLang = when (val c = play.subtitle) {
        null -> null
        is SubChoice.Track -> w?.subtitles?.firstOrNull { it.index == c.index }?.let { languageName(it.language) ?: it.label }
        is SubChoice.Online -> play.online.firstOrNull { it.id == c.id }?.let { languageName(it.language) ?: it.label }
    }
    val items = listOfNotNull(
        v?.let { resolutionBadge(it.width, it.height) },
        v?.let { hdrBadge(it.sampleMimeType, it.colorInfo?.colorTransfer ?: -1) },
        a?.let { listOfNotNull(audioCodecName(it.sampleMimeType), channelsName(it.channelCount)).joinToString(" ").ifEmpty { null } },
        play.speed.takeIf { it != 1f }?.let { "${trimSpeed(it)}×" },
    )
    Row(modifier, horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
        items.forEach { Badge(it) }
        subLang?.let { Badge(it, icon = "subtitles") }
    }
}

internal fun trimSpeed(x: Float): String = if (x % 1f == 0f) "%.0f".format(x) else "%s".format(x)

@Composable
private fun Badge(text: String, icon: String? = null) {
    Row(
        Modifier.border(1.5.dp, Color(0x73FFFFFF), RoundedCornerShape(6.dp)).background(Color(0x26000000), RoundedCornerShape(6.dp))
            .padding(horizontal = 8.dp, vertical = 3.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        if (icon != null) { Icon(icon, Color.White, size = 16.dp); Spacer(Modifier.width(5.dp)) }
        Text(text, color = Color.White, fontSize = Tv.small, fontWeight = FontWeight.Bold, maxLines = 1)
    }
}

/**
 * Elapsed, the bar, and what is left. Focusable: left and right move a
 * preview of where a seek would land (a marker and a bubble with its time
 * and chapter), which the screen turns into the seek. The server offers no
 * thumbnails for the preview, so it shows the time and chapter only.
 */
@Composable
private fun SeekBar(play: PlaySession, scrub: Long?, onSeekFocus: (Boolean) -> Unit) {
    val w = play.watch ?: return
    var on by remember { mutableStateOf(false) }
    val d = play.duration
    val at = scrub ?: play.position
    Row(
        Modifier.fillMaxWidth()
            .onFocusChanged { on = it.isFocused; onSeekFocus(it.isFocused) }
            .focusable()
            .testTag("player-seek")
            .border(2.dp, if (on) Color.White else Color.Transparent, RoundedCornerShape(12.dp))
            .padding(horizontal = 10.dp, vertical = 6.dp),
        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(14.dp),
    ) {
        Text(clock(at), color = Color.White, fontSize = Tv.body, fontWeight = FontWeight.Bold, modifier = Modifier.width(76.dp).testTag("player-time"))
        BoxWithConstraints(Modifier.weight(1f).height(if (on) 30.dp else 12.dp), contentAlignment = Alignment.CenterStart) {
            val share = { ms: Long -> if (d > 0) (ms.toFloat() / d).coerceIn(0f, 1f) else 0f }
            val barH = if (on) 8.dp else 5.dp
            Box(Modifier.fillMaxWidth().height(barH).background(Color(0x40FFFFFF), RoundedCornerShape(4.dp))) {
                Box(Modifier.fillMaxWidth(share(play.player.bufferedPosition)).fillMaxHeight().background(Color(0x40FFFFFF), RoundedCornerShape(4.dp)))
                Box(Modifier.fillMaxWidth(share(play.position)).fillMaxHeight().background(Palette.accent, RoundedCornerShape(4.dp)))
            }
            // Chapter marks.
            if (d > 0) w.chapters.filter { it.startS > 1 && it.startS * 1000 < d - 1000 }.forEach { c ->
                Box(Modifier.offset(x = maxWidth * share((c.startS * 1000).toLong()) - 1.dp).size(2.dp, barH).background(Color(0xCCFFFFFF)))
            }
            if (on) {
                val x = maxWidth * share(at)
                Box(Modifier.offset(x = x - 8.dp).size(16.dp).background(if (scrub != null) Color.White else Palette.accent, CircleShape))
            }
        }
        Text(if (d > 0) "−" + clock((d - at).coerceAtLeast(0)) else "--:--", color = Color.White, fontSize = Tv.body, fontWeight = FontWeight.Bold,
            modifier = Modifier.width(86.dp), maxLines = 1)
    }
    // The preview's bubble: where the seek lands, and its chapter.
    if (scrub != null && d > 0) {
        BoxWithConstraints(Modifier.fillMaxWidth().height(0.dp)) {
            val barStart = 10.dp + 76.dp + 14.dp
            val barW = maxWidth - barStart - 14.dp - 86.dp - 10.dp
            val x = barStart + barW * (scrub.toFloat() / d).coerceIn(0f, 1f)
            val chapter = w.chapters.lastOrNull { it.startS * 1000 <= scrub }?.name?.takeIf { it.isNotBlank() }
            Column(
                Modifier.offset(x = (x - 70.dp).coerceIn(0.dp, maxWidth - 140.dp), y = (-96).dp).width(140.dp)
                    .background(Color(0xF00B0D12), RoundedCornerShape(10.dp)).border(1.5.dp, Color.White, RoundedCornerShape(10.dp))
                    .padding(vertical = 8.dp, horizontal = 10.dp).testTag("player-preview"),
                horizontalAlignment = Alignment.CenterHorizontally,
            ) {
                Text(clock(scrub), color = Color.White, fontSize = Tv.row, fontWeight = FontWeight.Black)
                if (chapter != null) Text(chapter, color = Palette.text2, fontSize = Tv.small, maxLines = 1, overflow = TextOverflow.Ellipsis)
            }
        }
    }
}

@Composable
private fun ControlsRow(play: PlaySession, toggleFocus: FocusRequester, onToggleFocus: (Boolean) -> Unit, onMenu: (Menu) -> Unit, onInfo: () -> Unit) {
    val w = play.watch ?: return
    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
        CtlButton("back10", "Back 10 seconds", { play.jump(-10) }, tag = "player-back10")
        CtlButton(if (play.paused || play.ended) "play" else "pause", if (play.paused) "Play" else "Pause", { play.toggle() },
            Modifier.focusRequester(toggleFocus).onFocusChanged { onToggleFocus(it.hasFocus) }, main = true, tag = "player-toggle")
        CtlButton("fwd10", "Forward 10 seconds", { play.jump(10) }, tag = "player-fwd10")
        Spacer(Modifier.weight(1f))
        // Subtitles first on the right: two presses from play/pause, as before.
        CtlButton("subtitles", "Subtitles", { onMenu(Menu.Subtitles) }, tag = "player-subs")
        if (w.audio.size > 1) CtlButton("audio", "Audio", { onMenu(Menu.Audio) }, tag = "player-audio")
        if (w.chapters.isNotEmpty()) CtlButton("lists", "Chapters", { onMenu(Menu.Chapters) }, tag = "player-chapters")
        CtlButton("sliders", "Speed", { onMenu(Menu.Speed) }, tag = "player-speed")
        CtlButton("info", "Info", onInfo, tag = "player-info-button")
        w.next?.let { n -> CtlButton("skipNext", "Next: S${n.season} E${n.episode}", { play.goNext() }, tag = "player-next") }
    }
}

/** A round control; its name shows beside the icon while it has the focus. */
@Composable
private fun CtlButton(icon: String, label: String, onClick: () -> Unit, modifier: Modifier = Modifier, main: Boolean = false, tag: String) {
    var focused by remember { mutableStateOf(false) }
    Surface(
        onClick = onClick,
        modifier = modifier.height(if (main) 58.dp else 48.dp).onFocusChanged { focused = it.isFocused }.testTag(tag),
        shape = ClickableSurfaceDefaults.shape(CircleShape),
        colors = ClickableSurfaceDefaults.colors(containerColor = Color(0x26FFFFFF), focusedContainerColor = Color.White,
            contentColor = Color.White, focusedContentColor = Ink),
        scale = ClickableSurfaceDefaults.scale(focusedScale = 1.06f),
    ) {
        Row(Modifier.fillMaxHeight().padding(horizontal = if (main) 16.dp else 12.dp), verticalAlignment = Alignment.CenterVertically) {
            Icon(icon, if (focused) Ink else Color.White, size = if (main) 30.dp else 24.dp)
            if (focused) {
                Spacer(Modifier.width(8.dp))
                Text(label, fontSize = Tv.body, fontWeight = FontWeight.Bold, color = Ink, maxLines = 1)
            }
        }
    }
}
