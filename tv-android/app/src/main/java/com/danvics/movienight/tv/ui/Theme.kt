package com.example.movienight.tv.ui

import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.text.TextStyle
import androidx.tv.material3.LocalTextStyle
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.tv.material3.MaterialTheme
import androidx.tv.material3.darkColorScheme

// The website's palette (web/static/css), so the TV looks like the same
// product: near-black, warm amber for what is chosen.
object Palette {
    val bg = Color(0xFF0D0F14)
    val surface = Color(0xFF171B24)
    val surface2 = Color(0xFF1E2330)
    val line = Color(0x26FFFFFF)
    val text = Color(0xFFF3F4F7)
    val text2 = Color(0xFFB9BFCB)
    val text3 = Color(0xFF8A91A1)
    val accent = Color(0xFFF5B73B)
    val accentInk = Color(0xFF1B1303)
    val ok = Color(0xFF3AD483)
    val info = Color(0xFF79A8FF)
    val danger = Color(0xFFFF6464)
}

// Sizes for a TV seen from across a room (docs/tv-design.md). A 1080p TV
// lays out 960 x 540 dp: body text 16 sp is 32 pixels, the smallest 13 sp
// 26 pixels; content stays inside the 5 % TV-safe margin.
object Tv {
    val safeX = 48.dp
    val safeY = 27.dp
    val hero = 34.sp
    val title = 26.sp
    val row = 18.sp
    val body = 16.sp
    val small = 13.sp
}

@Composable
fun MovieNightTheme(content: @Composable () -> Unit) {
    MaterialTheme(
        colorScheme = darkColorScheme(
            primary = Palette.accent,
            onPrimary = Palette.accentInk,
            background = Palette.bg,
            onBackground = Palette.text,
            surface = Palette.surface,
            onSurface = Palette.text,
            surfaceVariant = Palette.surface2,
            onSurfaceVariant = Palette.text2,
        ),
    ) {
        // Text takes its line height from its own size (the font's), not
        // from the theme's body style: large titles that wrap to two lines
        // would otherwise overlap themselves (34 sp text on 24 sp lines).
        CompositionLocalProvider(LocalTextStyle provides TextStyle(), content = content)
    }
}
