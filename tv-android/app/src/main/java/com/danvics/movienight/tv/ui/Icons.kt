package com.example.movienight.tv.ui

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawscope.Fill
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.drawscope.scale
import androidx.compose.ui.graphics.vector.PathParser
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp

// The website's and the phone app's icon set (24-unit line icons), the same
// shapes drawn natively: one path list per icon, stroked or filled. Made from
// mobile/src/components/Icon.tsx; the "10" in back 10 / forward 10 is left
// out (the button's name says it).

class IconPart(val d: String, val fill: Boolean, val stroke: Boolean, val width: Float)

private val ICONS: Map<String, List<IconPart>> = mapOf(
    "home" to listOf(
        IconPart("M3 10.5 12 3l9 7.5", fill = false, stroke = true, width = 1.8f),
        IconPart("M5 9v12h14V9", fill = false, stroke = true, width = 1.8f),
        IconPart("M10 21v-6h4v6", fill = false, stroke = true, width = 1.8f),
    ),
    "compass" to listOf(
        IconPart("M3.0 12.0a9.0 9.0 0 1 0 18.0 0a9.0 9.0 0 1 0 -18.0 0z", fill = false, stroke = true, width = 1.8f),
        IconPart("m15.6 8.4-2.1 5.1-5.1 2.1 2.1-5.1z", fill = false, stroke = true, width = 1.8f),
    ),
    "search" to listOf(
        IconPart("M4.0 11.0a7.0 7.0 0 1 0 14.0 0a7.0 7.0 0 1 0 -14.0 0z", fill = false, stroke = true, width = 1.8f),
        IconPart("m20 20-3.6-3.6", fill = false, stroke = true, width = 1.8f),
    ),
    "lists" to listOf(
        IconPart("M9 6h12M9 12h12M9 18h12", fill = false, stroke = true, width = 1.8f),
        IconPart("M4 6h.01M4 12h.01M4 18h.01", fill = false, stroke = true, width = 3.0f),
    ),
    "user" to listOf(
        IconPart("M8.0 8.0a4.0 4.0 0 1 0 8.0 0a4.0 4.0 0 1 0 -8.0 0z", fill = false, stroke = true, width = 1.8f),
        IconPart("M4 21c0-4.2 3.6-7 8-7s8 2.8 8 7", fill = false, stroke = true, width = 1.8f),
    ),
    "play" to listOf(
        IconPart("M7 4.6v14.8L19.5 12z", fill = true, stroke = false, width = 1.8f),
    ),
    "pause" to listOf(
        IconPart("M7 4.5h3.2v15H7zM13.8 4.5H17v15h-3.2z", fill = true, stroke = false, width = 1.8f),
    ),
    "back10" to listOf(
        IconPart("M4.5 12a7.5 7.5 0 1 0 2.2-5.3", fill = false, stroke = true, width = 1.8f),
        IconPart("M4 3.5v4h4", fill = false, stroke = true, width = 1.8f),
    ),
    "fwd10" to listOf(
        IconPart("M19.5 12a7.5 7.5 0 1 1-2.2-5.3", fill = false, stroke = true, width = 1.8f),
        IconPart("M20 3.5v4h-4", fill = false, stroke = true, width = 1.8f),
    ),
    "subtitles" to listOf(
        IconPart("M5.5 5.0h13.0a2.5 2.5 0 0 1 2.5 2.5v9.0a2.5 2.5 0 0 1 -2.5 2.5h-13.0a2.5 2.5 0 0 1 -2.5 -2.5v-9.0a2.5 2.5 0 0 1 2.5 -2.5z", fill = false, stroke = true, width = 1.8f),
        IconPart("M7 15h4M13 15h4M7 11h2M11 11h6", fill = false, stroke = true, width = 1.8f),
    ),
    "audio" to listOf(
        IconPart("M3 12h2M7 8v8M11 5v14M15 9v6M19 7v10M21 12h0", fill = false, stroke = true, width = 1.8f),
    ),
    "gear" to listOf(
        IconPart("M9.0 12.0a3.0 3.0 0 1 0 6.0 0a3.0 3.0 0 1 0 -6.0 0z", fill = false, stroke = true, width = 1.8f),
        IconPart("M19.4 15a1.7 1.7 0 0 0 .3 1.8l.1.1a2 2 0 1 1-2.8 2.8l-.1-.1a1.7 1.7 0 0 0-1.8-.3 1.7 1.7 0 0 0-1 1.5V21a2 2 0 1 1-4 0v-.1a1.7 1.7 0 0 0-1.1-1.5 1.7 1.7 0 0 0-1.8.3l-.1.1a2 2 0 1 1-2.8-2.8l.1-.1a1.7 1.7 0 0 0 .3-1.8 1.7 1.7 0 0 0-1.5-1H3a2 2 0 1 1 0-4h.1a1.7 1.7 0 0 0 1.5-1.1 1.7 1.7 0 0 0-.3-1.8l-.1-.1a2 2 0 1 1 2.8-2.8l.1.1a1.7 1.7 0 0 0 1.8.3H9a1.7 1.7 0 0 0 1-1.5V3a2 2 0 1 1 4 0v.1a1.7 1.7 0 0 0 1 1.5 1.7 1.7 0 0 0 1.8-.3l.1-.1a2 2 0 1 1 2.8 2.8l-.1.1a1.7 1.7 0 0 0-.3 1.8V9a1.7 1.7 0 0 0 1.5 1H21a2 2 0 1 1 0 4h-.1a1.7 1.7 0 0 0-1.5 1z", fill = false, stroke = true, width = 1.8f),
    ),
    "skipNext" to listOf(
        IconPart("M5 5.5v13l9.5-6.5z", fill = true, stroke = false, width = 1.8f),
        IconPart("M18 5.5v13", fill = false, stroke = true, width = 2.6f),
    ),
    "bookmark" to listOf(
        IconPart("M6 3h12v18l-6-4.2L6 21z", fill = false, stroke = true, width = 1.8f),
    ),
    "bookmarkFill" to listOf(
        IconPart("M6 3h12v18l-6-4.2L6 21z", fill = true, stroke = true, width = 1.8f),
    ),
    "heart" to listOf(
        IconPart("M12 20.3s-7.6-4.6-9.6-9.2C.9 7.6 3.1 4 6.7 4c2.2 0 3.6 1.2 5.3 3.1C13.7 5.2 15.1 4 17.3 4c3.6 0 5.8 3.6 4.3 7.1-2 4.6-9.6 9.2-9.6 9.2z", fill = false, stroke = true, width = 1.8f),
    ),
    "heartFill" to listOf(
        IconPart("M12 20.3s-7.6-4.6-9.6-9.2C.9 7.6 3.1 4 6.7 4c2.2 0 3.6 1.2 5.3 3.1C13.7 5.2 15.1 4 17.3 4c3.6 0 5.8 3.6 4.3 7.1-2 4.6-9.6 9.2-9.6 9.2z", fill = true, stroke = true, width = 1.8f),
    ),
    "refresh" to listOf(
        IconPart("M20 11.5A8 8 0 1 1 17.7 6", fill = false, stroke = true, width = 1.8f),
        IconPart("M20 4v6h-6", fill = false, stroke = true, width = 1.8f),
    ),
    "check" to listOf(
        IconPart("m4.5 12.5 5 5 10-11", fill = false, stroke = true, width = 1.8f),
    ),
    "left" to listOf(
        IconPart("m15 5-7 7 7 7", fill = false, stroke = true, width = 1.8f),
    ),
    "x" to listOf(
        IconPart("M6 6l12 12M18 6 6 18", fill = false, stroke = true, width = 1.8f),
    ),
    "download" to listOf(
        IconPart("M12 3v12", fill = false, stroke = true, width = 1.8f),
        IconPart("m7 10 5 5 5-5", fill = false, stroke = true, width = 1.8f),
        IconPart("M5 20h14", fill = false, stroke = true, width = 1.8f),
    ),
    "clock" to listOf(
        IconPart("M3.0 12.0a9.0 9.0 0 1 0 18.0 0a9.0 9.0 0 1 0 -18.0 0z", fill = false, stroke = true, width = 1.8f),
        IconPart("M12 7v5l3.2 2", fill = false, stroke = true, width = 1.8f),
    ),
    "film" to listOf(
        IconPart("M5.5 4.0h13.0a2.5 2.5 0 0 1 2.5 2.5v11.0a2.5 2.5 0 0 1 -2.5 2.5h-13.0a2.5 2.5 0 0 1 -2.5 -2.5v-11.0a2.5 2.5 0 0 1 2.5 -2.5z", fill = false, stroke = true, width = 1.8f),
        IconPart("M7.5 4v16M16.5 4v16M3 9h4.5M3 15h4.5M16.5 9H21M16.5 15H21", fill = false, stroke = true, width = 1.8f),
    ),
    "tv" to listOf(
        IconPart("M5.5 6.5h13.0a2.5 2.5 0 0 1 2.5 2.5v7.5a2.5 2.5 0 0 1 -2.5 2.5h-13.0a2.5 2.5 0 0 1 -2.5 -2.5v-7.5a2.5 2.5 0 0 1 2.5 -2.5z", fill = false, stroke = true, width = 1.8f),
        IconPart("m8.5 2.5 3.5 4 3.5-4", fill = false, stroke = true, width = 1.8f),
    ),
    "eye" to listOf(
        IconPart("M2 12s3.6-7 10-7 10 7 10 7-3.6 7-10 7S2 12 2 12z", fill = false, stroke = true, width = 1.8f),
        IconPart("M9.0 12.0a3.0 3.0 0 1 0 6.0 0a3.0 3.0 0 1 0 -6.0 0z", fill = false, stroke = true, width = 1.8f),
    ),
    "info" to listOf(
        IconPart("M3.0 12.0a9.0 9.0 0 1 0 18.0 0a9.0 9.0 0 1 0 -18.0 0z", fill = false, stroke = true, width = 1.8f),
        IconPart("M12 11v6M12 7.5v.01", fill = false, stroke = true, width = 1.8f),
    ),
    "star" to listOf(
        IconPart("m12 2.8 2.8 5.8 6.3.9-4.6 4.4 1.1 6.3L12 17.2l-5.6 3 1.1-6.3-4.6-4.4 6.3-.9z", fill = false, stroke = true, width = 1.8f),
    ),
    "trash" to listOf(
        IconPart("M4 7h16M9.5 7V4h5v3M6.5 7l1 13h9l1-13", fill = false, stroke = true, width = 1.8f),
    ),
    "plus" to listOf(
        IconPart("M12 5v14M5 12h14", fill = false, stroke = true, width = 1.8f),
    ),
    "minus" to listOf(
        IconPart("M5 12h14", fill = false, stroke = true, width = 1.8f),
    ),
    "right" to listOf(
        IconPart("m9 5 7 7-7 7", fill = false, stroke = true, width = 1.8f),
    ),
    "sliders" to listOf(
        IconPart("M4 7h9M17 7h3M4 12h3M11 12h9M4 17h11M19 17h1", fill = false, stroke = true, width = 1.8f),
        IconPart("M13 7a2 2 0 1 0 4 0a2 2 0 1 0 -4 0z", fill = false, stroke = true, width = 1.8f),
        IconPart("M7 12a2 2 0 1 0 4 0a2 2 0 1 0 -4 0z", fill = false, stroke = true, width = 1.8f),
        IconPart("M15 17a2 2 0 1 0 4 0a2 2 0 1 0 -4 0z", fill = false, stroke = true, width = 1.8f),
    ),
    // Search's keyboard: the space bar, delete (backspace), voice, the TV's own keyboard.
    "space" to listOf(
        IconPart("M4 10v4h16v-4", fill = false, stroke = true, width = 1.8f),
    ),
    "backspace" to listOf(
        IconPart("M21 5H9l-7 7 7 7h12z", fill = false, stroke = true, width = 1.8f),
        IconPart("m12 9 6 6M18 9l-6 6", fill = false, stroke = true, width = 1.8f),
    ),
    "mic" to listOf(
        IconPart("M9 5a3 3 0 0 1 6 0v6a3 3 0 0 1-6 0z", fill = false, stroke = true, width = 1.8f),
        IconPart("M5 11a7 7 0 0 0 14 0M12 18v3", fill = false, stroke = true, width = 1.8f),
    ),
    "keyboard" to listOf(
        IconPart("M3 6h18v12H3z", fill = false, stroke = true, width = 1.8f),
        IconPart("M7 10h.01M11 10h.01M15 10h.01M7 14h10", fill = false, stroke = true, width = 1.8f),
    ),
    "globe" to listOf(
        IconPart("M3.0 12.0a9.0 9.0 0 1 0 18.0 0a9.0 9.0 0 1 0 -18.0 0z", fill = false, stroke = true, width = 1.8f),
        IconPart("M3 12h18", fill = false, stroke = true, width = 1.8f),
        IconPart("M12 3a14 14 0 0 1 0 18 14 14 0 0 1 0-18z", fill = false, stroke = true, width = 1.8f),
    ),
)

/** One icon, `size` square, in `color`. */
@Composable
fun Icon(name: String, color: Color, modifier: Modifier = Modifier, size: Dp = 24.dp) {
    val parts = ICONS[name] ?: return
    // Parsed once per icon on screen, not on every frame.
    val paths = remember(name) { parts.map { PathParser().parsePathString(it.d).toPath() to it } }
    Canvas(modifier.size(size)) {
        scale(this.size.width / 24f, pivot = androidx.compose.ui.geometry.Offset.Zero) {
            for ((path, p) in paths) {
                if (p.fill) drawPath(path, color, style = Fill)
                if (p.stroke && !p.fill) {
                    drawPath(path, color, style = Stroke(width = p.width, cap = StrokeCap.Round, join = StrokeJoin.Round))
                }
            }
        }
    }
}
