package com.example.movienight.tv.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.tv.material3.ClickableSurfaceDefaults
import androidx.tv.material3.Surface
import androidx.tv.material3.Text
import com.example.movienight.tv.api.ApiError
import com.example.movienight.tv.api.Profile
import com.example.movienight.tv.api.Profiles
import kotlinx.coroutines.launch
import kotlinx.serialization.Serializable

// The website's profile colours (top and bottom of the gradient).
private val COLOURS = mapOf(
    "red" to (0xFFF2555A to 0xFFB4232C), "orange" to (0xFFFF8A3D to 0xFFC94F0C),
    "amber" to (0xFFF7C04A to 0xFFD28A07), "green" to (0xFF3CC982 to 0xFF16834C),
    "teal" to (0xFF27C2B0 to 0xFF0B7A6E), "blue" to (0xFF5B82F0 to 0xFF2846B5),
    "violet" to (0xFFA46EE0 to 0xFF6A2EA3), "pink" to (0xFFF2609C to 0xFFB51F66),
)

/** A profile's round picture: its colour and its first letter. */
@Composable
fun Avatar(name: String, colour: String, size: Dp) {
    val (a, b) = COLOURS[colour] ?: COLOURS.getValue("amber")
    Box(Modifier.size(size).background(Brush.linearGradient(listOf(Color(a), Color(b))), CircleShape), contentAlignment = Alignment.Center) {
        Text(name.take(1).uppercase(), color = Color.White, fontSize = (size.value * 0.42f).sp, fontWeight = FontWeight.Black)
    }
}

@Serializable
private data class PinIn(val pin: String)

/**
 * "Who's watching?": the account's profiles as large round tiles, the one
 * in use focused first; a profile with a PIN asks for it on a number pad.
 */
@Composable
fun WhoScreen(onDone: () -> Unit) {
    val nav = LocalNav.current
    var profiles by remember { mutableStateOf<List<Profile>?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    var pinFor by remember { mutableStateOf<Profile?>(null) }
    val scope = rememberCoroutineScope()
    LaunchedEffect(Unit) {
        try { profiles = nav.api.get<Profiles>("/api/v1/profiles").items } catch (e: ApiError) { error = e.message }
    }
    val select: (Profile, String) -> Unit = { p, pin ->
        scope.launch {
            try {
                nav.api.post<kotlinx.serialization.json.JsonObject, PinIn>("/api/v1/profiles/${p.id}/select", PinIn(pin))
                // Kept with the saved screens: another profile never comes back into this one's.
                nav.profile = p.id
                onDone()
            } catch (e: ApiError) { error = e.message }
        }
    }
    Box(Modifier.fillMaxSize().background(Palette.bg), contentAlignment = Alignment.Center) {
        val p = pinFor
        if (p != null) {
            androidx.activity.compose.BackHandler { pinFor = null; error = null }
            PinPad(p, error) { pin -> select(p, pin) }
            return@Box
        }
        Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(36.dp)) {
            Text("Who's watching?", color = Palette.text, fontSize = Tv.hero, fontWeight = FontWeight.Black)
            val list = profiles
            if (list != null) {
                val first = remember { FocusRequester() }
                LaunchedEffect(list) { first.requestFocus() }
                Row(horizontalArrangement = Arrangement.spacedBy(36.dp)) {
                    list.forEach { pr ->
                        Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(12.dp)) {
                            Surface(
                                onClick = { if (pr.pin) pinFor = pr else select(pr, "") },
                                modifier = Modifier.size(120.dp).testTag("profile-${pr.id}")
                                    .then(if (pr.active || pr == list.first() && list.none { it.active }) Modifier.focusRequester(first) else Modifier),
                                shape = ClickableSurfaceDefaults.shape(CircleShape),
                                scale = ClickableSurfaceDefaults.scale(focusedScale = 1.12f),
                                border = ClickableSurfaceDefaults.border(focusedBorder = androidx.tv.material3.Border(
                                    androidx.compose.foundation.BorderStroke(4.dp, Color.White), shape = CircleShape)),
                                colors = ClickableSurfaceDefaults.colors(containerColor = Color.Transparent, focusedContainerColor = Color.Transparent),
                            ) { Avatar(pr.name, pr.colour, 120.dp) }
                            Text(pr.name + if (pr.pin) " · PIN" else "", color = Palette.text, fontSize = Tv.body, fontWeight = FontWeight.Bold)
                        }
                    }
                }
            }
            if (error != null) Text(error!!, color = Palette.danger, fontSize = Tv.body)
        }
    }
}

/** Four digits on a remote: a number pad, as TV apps ask for a PIN. */
@Composable
private fun PinPad(p: Profile, error: String?, onPin: (String) -> Unit) {
    var pin by remember(p.id) { mutableStateOf("") }
    val first = remember { FocusRequester() }
    LaunchedEffect(p.id) { first.requestFocus() }
    Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(18.dp)) {
        Avatar(p.name, p.colour, 84.dp)
        Text(p.name, color = Palette.text, fontSize = Tv.title, fontWeight = FontWeight.Black)
        Text("●".repeat(pin.length) + "○".repeat(4 - pin.length), color = Palette.accent, fontSize = 30.sp, letterSpacing = 8.sp)
        if (error != null) Text(error, color = Palette.danger, fontSize = Tv.body)
        listOf(listOf("1", "2", "3"), listOf("4", "5", "6"), listOf("7", "8", "9"), listOf("⌫", "0", "")).forEach { row ->
            Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                row.forEach { k ->
                    if (k.isEmpty()) {
                        Box(Modifier.size(64.dp))
                    } else {
                        Surface(
                            onClick = {
                                if (k == "⌫") pin = pin.dropLast(1)
                                else if (pin.length < 4) {
                                    pin += k
                                    if (pin.length == 4) { onPin(pin); pin = "" }
                                }
                            },
                            modifier = Modifier.size(64.dp).testTag("pin-$k").then(if (k == "1") Modifier.focusRequester(first) else Modifier),
                            shape = ClickableSurfaceDefaults.shape(CircleShape),
                            colors = ClickableSurfaceDefaults.colors(containerColor = Palette.surface2, focusedContainerColor = Color.White,
                                contentColor = Palette.text, focusedContentColor = Color(0xFF0B0D12)),
                        ) {
                            Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                                Text(k, fontSize = 24.sp, fontWeight = FontWeight.Bold)
                            }
                        }
                    }
                }
            }
        }
    }
}
