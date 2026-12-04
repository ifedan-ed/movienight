package com.example.movienight.tv.player

import com.example.movienight.tv.attempt
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.tv.material3.ClickableSurfaceDefaults
import androidx.tv.material3.LocalContentColor
import androidx.tv.material3.Surface
import androidx.tv.material3.Text
import com.example.movienight.tv.api.SubtitleResult
import com.example.movienight.tv.ui.Icon
import com.example.movienight.tv.ui.Palette
import com.example.movienight.tv.ui.Tv
import java.util.Locale

private val Ink = Color(0xFF0B0D12)

/**
 * The menus, a panel on the right over the picture (the film plays on
 * behind it): Subtitles (Off, the file's tracks, those found online with
 * their remove button, the delay, Download subtitles), Download subtitles
 * (language, results, machine-translated ones on request), its language
 * list, Audio, Chapters and Speed. The choice in use has the focus when a
 * page opens. `go` moves between pages; Back (PlayerScreen) goes up one.
 */
@Composable
internal fun PlayerMenu(play: PlaySession, menu: Menu, go: (Menu) -> Unit, close: () -> Unit) {
    val w = play.watch ?: return
    val focus = remember(menu) { FocusRequester() }
    // The choice in use takes the focus when a page opens, and again when a
    // removed subtitle takes the focused row with it.
    LaunchedEffect(menu, play.online.size) { attempt { focus.requestFocus() } }
    Box(Modifier.fillMaxSize()) {
        Column(
            Modifier.align(Alignment.CenterEnd).width(420.dp).fillMaxHeight()
                .background(Color(0xF20D0F14)).border(1.dp, Color(0x1AFFFFFF))
                .padding(horizontal = 18.dp, vertical = Tv.safeY),
        ) {
            when (menu) {
                Menu.Subtitles -> SubtitlesPage(play, focus, go, close)
                Menu.Search -> SearchPage(play, focus, go, close)
                Menu.Languages -> {
                    Head("Language", back = true)
                    val langs = play.languages?.languages.orEmpty()
                    LazyColumn(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                        itemsIndexed(langs) { i, l ->
                            val on = l.code == play.language
                            Item(l.name, on, { play.chooseLanguage(l.code); go(Menu.Search) }, "lang-${l.code}",
                                if (on || (i == 0 && langs.none { it.code == play.language })) Modifier.focusRequester(focus) else Modifier)
                        }
                    }
                }
                Menu.Audio -> {
                    Head("Audio")
                    LazyColumn(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                        itemsIndexed(w.audio) { i, a ->
                            val on = a.index == play.audio || (play.audio == null && i == 0)
                            Item(a.label, on, { play.chooseAudio(a.index); close() }, "menu-$i", if (on) Modifier.focusRequester(focus) else Modifier)
                        }
                    }
                }
                Menu.Chapters -> {
                    Head("Chapters")
                    val now = w.chapters.indexOfLast { it.startS * 1000 <= play.position }.coerceAtLeast(0)
                    LazyColumn(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                        itemsIndexed(w.chapters) { i, c ->
                            Item(c.name.ifBlank { "Chapter ${i + 1}" }, i == now, { play.seekTo((c.startS * 1000).toLong()); close() }, "chapter-$i",
                                if (i == now) Modifier.focusRequester(focus) else Modifier, detail = clock((c.startS * 1000).toLong()))
                        }
                    }
                }
                Menu.Speed -> {
                    Head("Speed")
                    LazyColumn(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                        itemsIndexed(SPEEDS) { i, x ->
                            val on = x == play.speed
                            Item(if (x == 1f) "Normal" else "${trimSpeed(x)}×", on, { play.chooseSpeed(x); close() }, "speed-$i",
                                if (on) Modifier.focusRequester(focus) else Modifier)
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun SubtitlesPage(play: PlaySession, focus: FocusRequester, go: (Menu) -> Unit, close: () -> Unit) {
    val w = play.watch ?: return
    Head("Subtitles")
    val current = play.subtitle
    LazyColumn(verticalArrangement = Arrangement.spacedBy(4.dp), modifier = Modifier.testTag("menu-subtitles")) {
        item {
            Item("Off", current == null, { play.chooseSubtitle(null); close() }, "menu-0", if (current == null) Modifier.focusRequester(focus) else Modifier)
        }
        itemsIndexed(w.subtitles) { i, t ->
            val on = current == SubChoice.Track(t.index)
            Item(t.label, on, { play.chooseSubtitle(SubChoice.Track(t.index)); close() }, "menu-${i + 1}",
                if (on) Modifier.focusRequester(focus) else Modifier,
                detail = if (t.kind == "image" && w.mode == "hls") "burnt in" else null)
        }
        itemsIndexed(play.online) { i, o ->
            val on = current == SubChoice.Online(o.id)
            Row(verticalAlignment = Alignment.CenterVertically) {
                Item(o.label, on, { play.chooseSubtitle(SubChoice.Online(o.id)); close() }, "menu-online-$i",
                    (if (on) Modifier.focusRequester(focus) else Modifier).weight(1f),
                    detail = o.release.lineSequence().firstOrNull()?.takeIf { it.isNotBlank() })
                if (o.canRemove) {
                    Spacer(Modifier.width(6.dp))
                    IconButton("trash", "Remove ${o.label}", { play.remove(o) }, "menu-remove-$i")
                }
            }
        }
        // The delay: earlier and later by a tenth of a second.
        item {
            val off = current == null
            Row(Modifier.padding(top = 10.dp, start = 8.dp), verticalAlignment = Alignment.CenterVertically) {
                Text("Delay", color = Palette.text2, fontSize = Tv.body, fontWeight = FontWeight.SemiBold, modifier = Modifier.weight(1f))
                IconButton("minus", "Subtitles earlier", { play.shiftDelay(-DELAY_STEP) }, "delay-less", enabled = !off)
                Text(signedSeconds(play.delayS), color = Color.White, fontSize = Tv.body, fontWeight = FontWeight.Bold,
                    modifier = Modifier.width(90.dp).testTag("delay-value"), textAlign = androidx.compose.ui.text.style.TextAlign.Center)
                IconButton("plus", "Subtitles later", { play.shiftDelay(DELAY_STEP) }, "delay-more", enabled = !off)
            }
        }
        if (w.subtitleSearch) {
            item {
                Spacer(Modifier.height(8.dp))
                Item("Download subtitles", false, { play.openSearch(); go(Menu.Search) }, "menu-download", icon = "download")
            }
        }
    }
}

@Composable
private fun SearchPage(play: PlaySession, focus: FocusRequester, go: (Menu) -> Unit, close: () -> Unit) {
    Head("Download subtitles", back = true)
    val f = play.found
    val langName = play.languages?.languages?.firstOrNull { it.code == play.language }?.name ?: play.language.uppercase(Locale.ROOT)
    val first = remember { FocusRequester() }
    // Once results come in, the best one has the focus.
    LaunchedEffect(f) { if (f != null && f.results.isNotEmpty()) attempt { first.requestFocus() } }
    LazyColumn(verticalArrangement = Arrangement.spacedBy(4.dp), modifier = Modifier.testTag("search-results")) {
        item {
            Item("Language", false, { go(Menu.Languages) }, "search-language", Modifier.focusRequester(focus), detail = langName, icon = "globe")
        }
        if (play.searching) item { Note("Searching…", "search-busy") }
        if (f != null) {
            f.notes.forEach { n -> item { Note(n) } }
            if (!play.searching && f.results.isEmpty()) item { Note("Nothing found", "search-none") }
            results(f.results, play, first, close)
            if (f.hidden > 0 && !play.machine) {
                item { Item("Machine translated (${f.hidden})", false, { play.showMachine() }, "search-machine") }
            }
        }
    }
}

private fun LazyListScope.results(rs: List<SubtitleResult>, play: PlaySession, first: FocusRequester, close: () -> Unit) {
    itemsIndexed(rs) { i, r ->
        val name = r.release.lineSequence().firstOrNull()?.takeIf { it.isNotBlank() } ?: r.sourceLabel
        val meta = listOfNotNull(r.sourceLabel.ifBlank { null }, r.downloads.takeIf { it > 0 }?.let { "%,d downloads".format(Locale.ENGLISH, it) }).joinToString(" · ")
        val tags = listOfNotNull("Match".takeIf { r.hashMatch }, "HI".takeIf { r.hearingImpaired }, "MT".takeIf { r.machine })
        Surface(
            onClick = { play.pick(r, close) },
            enabled = r.available && !play.picking,
            modifier = Modifier.fillMaxWidth().testTag("result-$i").then(if (i == 0) Modifier.focusRequester(first) else Modifier),
            shape = ClickableSurfaceDefaults.shape(RoundedCornerShape(10.dp)),
            colors = ClickableSurfaceDefaults.colors(containerColor = Color.Transparent, focusedContainerColor = Color.White,
                contentColor = Palette.text, focusedContentColor = Ink, disabledContainerColor = Color.Transparent, disabledContentColor = Palette.text3),
        ) {
            Row(Modifier.padding(horizontal = 12.dp, vertical = 9.dp), verticalAlignment = Alignment.CenterVertically) {
                Column(Modifier.weight(1f)) {
                    Text(name, fontSize = Tv.body, fontWeight = FontWeight.SemiBold, maxLines = 2, overflow = TextOverflow.Ellipsis)
                    if (meta.isNotEmpty()) Text(meta, fontSize = Tv.small, color = LocalContentColor.current.copy(alpha = 0.7f), maxLines = 1)
                }
                tags.forEach { t ->
                    Spacer(Modifier.width(6.dp))
                    Text(t, fontSize = Tv.small, fontWeight = FontWeight.Bold, color = if (t == "Match") Palette.ok else LocalContentColor.current,
                        modifier = Modifier.border(1.dp, LocalContentColor.current.copy(alpha = 0.5f), RoundedCornerShape(5.dp)).padding(horizontal = 5.dp, vertical = 1.dp))
                }
                Spacer(Modifier.width(8.dp))
                Icon("download", LocalContentColor.current, size = 20.dp)
            }
        }
    }
}

@Composable
private fun Head(text: String, back: Boolean = false) {
    Row(Modifier.padding(bottom = 10.dp, start = 8.dp), verticalAlignment = Alignment.CenterVertically) {
        if (back) { Icon("left", Palette.text3, size = 18.dp); Spacer(Modifier.width(6.dp)) }
        Text(text, color = Palette.text3, fontSize = Tv.small, fontWeight = FontWeight.Bold)
    }
}

@Composable
private fun Note(text: String, tag: String = "search-note") {
    Text(text, color = Palette.text2, fontSize = Tv.body, modifier = Modifier.padding(horizontal = 12.dp, vertical = 8.dp).testTag(tag))
}

/** One row of a menu: a tick on the choice in use, the name, a detail on the right. */
@Composable
private fun Item(label: String, on: Boolean, onClick: () -> Unit, tag: String, modifier: Modifier = Modifier, detail: String? = null, icon: String? = null) {
    Surface(
        onClick = onClick,
        modifier = modifier.fillMaxWidth().testTag(tag),
        shape = ClickableSurfaceDefaults.shape(RoundedCornerShape(10.dp)),
        colors = ClickableSurfaceDefaults.colors(containerColor = if (on) Palette.accent.copy(alpha = 0.18f) else Color.Transparent,
            focusedContainerColor = Color.White, contentColor = if (on) Palette.accent else Palette.text, focusedContentColor = Ink),
    ) {
        Row(Modifier.padding(horizontal = 12.dp, vertical = 10.dp), verticalAlignment = Alignment.CenterVertically) {
            Box(Modifier.size(22.dp)) {
                if (on) Icon("check", LocalContentColor.current, size = 20.dp) else if (icon != null) Icon(icon, LocalContentColor.current, size = 20.dp)
            }
            Spacer(Modifier.width(8.dp))
            Column(Modifier.weight(1f)) {
                Text(label, fontSize = Tv.body, fontWeight = FontWeight.SemiBold, maxLines = 2, overflow = TextOverflow.Ellipsis)
                if (detail != null && icon == null) Text(detail, fontSize = Tv.small, color = LocalContentColor.current.copy(alpha = 0.7f), maxLines = 1, overflow = TextOverflow.Ellipsis)
            }
            if (detail != null && icon != null) Text(detail, fontSize = Tv.body, fontWeight = FontWeight.SemiBold, maxLines = 1)
        }
    }
}

/** A small square button with an icon (remove, delay). */
@Composable
private fun IconButton(icon: String, label: String, onClick: () -> Unit, tag: String, enabled: Boolean = true) {
    Surface(
        onClick = onClick,
        enabled = enabled,
        modifier = Modifier.size(44.dp).testTag(tag).semantics { contentDescription = label },
        shape = ClickableSurfaceDefaults.shape(RoundedCornerShape(10.dp)),
        colors = ClickableSurfaceDefaults.colors(containerColor = Color(0x1AFFFFFF), focusedContainerColor = Color.White,
            contentColor = Color.White, focusedContentColor = Ink, disabledContainerColor = Color(0x0DFFFFFF), disabledContentColor = Palette.text3),
    ) {
        Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) { Icon(icon, LocalContentColor.current, size = 22.dp) }
    }
}
