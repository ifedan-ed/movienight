package com.example.movienight.tv.player

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.tv.material3.Text
import coil3.compose.AsyncImage
import com.example.movienight.tv.ui.LocalNav
import com.example.movienight.tv.ui.Palette
import com.example.movienight.tv.ui.Tv
import java.util.Locale

/**
 * The info screen (Up or the remote's Info key): the poster, the title and
 * its line, the plot, who made it and who is in it, and the file as it
 * plays (picture, sound, subtitle, how it reaches the TV). The picture
 * plays on, dimmed, behind it; any direction, OK or Back closes it.
 */
@Composable
internal fun InfoScreen(play: PlaySession) {
    val w = play.watch ?: return
    val api = LocalNav.current.api
    val info = play.info
    val episode = play.episodeInfo
    val lines = titleLines(w.title)
    Row(Modifier.fillMaxSize().padding(horizontal = Tv.safeX + 8.dp, vertical = Tv.safeY + 8.dp).testTag("player-info")) {
        val poster = info?.poster?.let { api.image(it, "w342") }
        if (poster != null) {
            AsyncImage(model = poster, contentDescription = null, contentScale = ContentScale.Crop,
                modifier = Modifier.size(190.dp, 285.dp).background(Palette.surface2, RoundedCornerShape(10.dp))
                    .border(1.dp, Color(0x33FFFFFF), RoundedCornerShape(10.dp)))
            Spacer(Modifier.width(30.dp))
        }
        Column(Modifier.weight(1f)) {
            Text(lines.title, color = Color.White, fontSize = Tv.hero, fontWeight = FontWeight.Black, maxLines = 2, overflow = TextOverflow.Ellipsis)
            if (lines.code != null) {
                Text(listOfNotNull(lines.code.replace("E", " E"), episode?.name ?: lines.episode).joinToString(" · "),
                    color = Palette.accent, fontSize = Tv.row, fontWeight = FontWeight.Bold, maxLines = 1)
            }
            val meta = listOfNotNull(
                (info?.year ?: w.year)?.toString(),
                runtimeName(episode?.runtime ?: info?.runtime),
                info?.certification?.takeIf { it.isNotBlank() },
                info?.genres?.take(3)?.joinToString(", ")?.takeIf { it.isNotBlank() },
            ).joinToString("  ·  ")
            if (meta.isNotEmpty()) Text(meta, color = Palette.text2, fontSize = Tv.body, fontWeight = FontWeight.SemiBold, modifier = Modifier.padding(top = 6.dp))
            val plot = episode?.overview?.takeIf { it.isNotBlank() } ?: info?.overview
            if (!plot.isNullOrBlank()) {
                Text(plot, color = Palette.text, fontSize = Tv.body, maxLines = 5, overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.padding(top = 14.dp), lineHeight = Tv.body * 1.35f)
            }
            if (info != null && info.directors.isNotEmpty()) {
                Field(info.directorLabel.ifBlank { "Director" }, info.directors.joinToString(", "))
            }
            info?.cast?.mapNotNull { c -> c.name?.let { n -> if (c.character.isNullOrBlank()) n else "$n as ${c.character}" } }?.take(6)
                ?.takeIf { it.isNotEmpty() }?.let { Field("Cast", it.joinToString(",  "), lines = 2) }
            Spacer(Modifier.height(16.dp))
            Badges(play)
            fileLines(play).forEach { (k, v) -> Field(k, v, top = 6.dp) }
        }
    }
}

@Composable
private fun Field(name: String, value: String, lines: Int = 1, top: androidx.compose.ui.unit.Dp = 10.dp) {
    Row(Modifier.padding(top = top)) {
        Text(name, color = Palette.text3, fontSize = Tv.small, fontWeight = FontWeight.Bold, modifier = Modifier.width(96.dp))
        Text(value, color = Palette.text2, fontSize = Tv.small, maxLines = lines, overflow = TextOverflow.Ellipsis)
    }
}

/** The file as it plays: picture, sound, subtitle and how it reaches the TV. */
private fun fileLines(play: PlaySession): List<Pair<String, String>> {
    val w = play.watch ?: return emptyList()
    val v = play.videoFormat
    val a = play.audioFormat
    val out = ArrayList<Pair<String, String>>()
    if (v != null) {
        val fps = v.frameRate.takeIf { it > 0 }?.let { "%.3f fps".format(Locale.ROOT, it).replace(".000", "") }
        out += "Picture" to listOfNotNull(videoCodecName(v.sampleMimeType), if (v.width > 0) "${v.width} × ${v.height}" else null,
            hdrBadge(v.sampleMimeType, v.colorInfo?.colorTransfer ?: -1) ?: "SDR", fps).joinToString(" · ")
    }
    if (a != null) {
        val track = w.audio.firstOrNull { it.index == play.audio }
        out += "Sound" to listOfNotNull(audioCodecName(a.sampleMimeType), channelsName(a.channelCount),
            languageName(a.language ?: track?.language), track?.label?.takeIf { w.audio.size > 1 }).distinct().joinToString(" · ")
    }
    val sub = when (val c = play.subtitle) {
        null -> "Off"
        is SubChoice.Track -> w.subtitles.firstOrNull { it.index == c.index }?.label ?: "On"
        is SubChoice.Online -> play.online.firstOrNull { it.id == c.id }?.label ?: "On"
    }
    out += "Subtitles" to (if (play.subtitle != null && play.delayS != 0.0) "$sub · ${signedSeconds(play.delayS)}" else sub)
    out += "Stream" to if (w.mode == "hls") "HLS" else "Direct"
    return out
}
