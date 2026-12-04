package com.example.movienight.tv.player

import com.example.movienight.tv.attempt
import android.view.KeyEvent as AndroidKeyEvent
import android.util.Log
import android.view.View
import androidx.activity.compose.BackHandler
import androidx.annotation.OptIn
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.animateDpAsState
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInHorizontally
import androidx.compose.animation.slideOutHorizontally
import androidx.compose.foundation.background
import androidx.compose.foundation.focusable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.ui.draw.clip
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.nativeKeyCode
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LifecycleEventEffect
import androidx.media3.common.util.UnstableApi
import androidx.media3.ui.AspectRatioFrameLayout
import androidx.media3.ui.PlayerView
import androidx.media3.ui.SubtitleView
import androidx.tv.material3.Text
import com.example.movienight.tv.BuildConfig
import com.example.movienight.tv.ui.Entry
import com.example.movienight.tv.ui.Icon
import com.example.movienight.tv.ui.LocalNav
import com.example.movienight.tv.ui.Palette
import com.example.movienight.tv.ui.Screen
import com.example.movienight.tv.ui.Tv
import com.example.movienight.tv.ui.TvButton
import kotlinx.coroutines.delay

/** How long the controls stay up without a key press. */
private const val IDLE_MS = 5000L

/** After the last left or right on the seek bar, how long before the
 * preview becomes the seek (OK seeks at once). */
private const val SCRUB_COMMIT_MS = 900L

/** How many frames a focus request is retried while its target comes on screen. */
private const val FOCUS_TRIES = 15

/** How long a notice ("English · OpenSubtitles") stays on the picture. */
private const val NOTICE_MS = 2500L

/** How far the subtitle lines rise while the bottom panel is up (its
 * height), and paused, when the panel also has the plot. */
private val SUB_LIFT = 250.dp
private val SUB_LIFT_PAUSED = 300.dp

/** The player's fades, in milliseconds. */
internal const val FADE_IN_MS = 220
internal const val FADE_OUT_MS = 320

/** The menus on the right: the subtitle list and its search pages, audio,
 * chapters and speed. */
enum class Menu { Subtitles, Search, Languages, Audio, Chapters, Speed }

/**
 * The player, Kodi-like: the picture full screen and, over it, a translucent
 * panel at the bottom (title, episode, picture, badges, the seek bar with
 * its preview, the clock and when the film ends) with a row of controls; a
 * pause screen (the picture dimmed under the panel); an info screen (plot,
 * cast, the file); menus on the right. Everything fades in and out.
 *
 * The remote, with the controls hidden: left and right jump 10 seconds, up
 * (or the Info key) opens the info screen, OK or down bring the controls
 * with the focus on play/pause, the play/pause key pauses. With the focus on
 * the seek bar, left and right move a preview (faster while held), which
 * becomes the seek on OK or a moment after the last press. Back closes a
 * menu or the info screen, then hides the controls, then leaves (the last
 * report says where it stopped, and the title page then offers Resume).
 *
 * Leaving the app (the Home button) pauses the film and saves the second
 * with the screens ([entry]); coming back shows that frame, paused, with the
 * controls up and play/pause focused. If Android ended the app meanwhile,
 * the player is put back from the saved screens and opens at that second
 * the same way (with the same audio, subtitle and speed).
 */
@OptIn(UnstableApi::class)
@Composable
fun PlayerScreen(s: Screen.Player, entry: Entry) {
    val nav = LocalNav.current
    val context = LocalContext.current
    // Put back from the saved screens (the app came back after its process
    // ended): open paused at the saved second. Read once.
    val restored = remember { entry.place.restoring.also { entry.place.restoring = false } }
    // What the episode before handed on (its audio language), read once.
    val carry = remember { nav.carry.also { nav.carry = null } }
    val play = remember(s) {
        PlaySession(context, nav.api, s.media, s.id, s.season, s.episode, s.fromStart,
            resume = if (restored) entry.resume else null, startPaused = restored, carry = carry) { season, episode, next ->
            // The next episode: this player is replaced by a fresh one.
            nav.back()
            nav.carry = next
            nav.play(s.media, s.id, season, episode)
        }
    }
    DisposableEffect(play) {
        play.start()
        onDispose { play.release() }
    }

    var shown by remember { mutableStateOf(true) }
    var lastKey by remember { mutableLongStateOf(System.currentTimeMillis()) }
    var menu by remember { mutableStateOf<Menu?>(null) }
    var infoOpen by remember { mutableStateOf(false) }
    var seekFocused by remember { mutableStateOf(false) }
    // The seek preview: where left and right on the seek bar have moved to.
    var scrub by remember { mutableStateOf<Long?>(null) }
    var scrubRepeats by remember { mutableIntStateOf(0) }
    var scrubAt by remember { mutableLongStateOf(0L) }
    val toggleFocus = remember { FocusRequester() }
    val root = remember { FocusRequester() }
    // Whether the focus request below took (play/pause, or the screen itself).
    var toggleFocused by remember { mutableStateOf(false) }
    var rootFocused by remember { mutableStateOf(false) }
    val wake = { shown = true; lastKey = System.currentTimeMillis() }

    // The app leaves the screen: pause, and save where it is with the
    // screens (the process may be ended before it comes back).
    LifecycleEventEffect(Lifecycle.Event.ON_STOP) {
        play.leave()
        entry.resume = play.mark()
        nav.save()
        Log.i("mn-restore", "left the player at ${entry.resume?.positionMs} ms")
    }
    // Back: the paused frame with the controls up, play/pause focused.
    LifecycleEventEffect(Lifecycle.Event.ON_START) {
        if (play.comeBack()) { menu = null; infoOpen = false; wake() }
    }
    val commitScrub = { scrub?.let { play.seekTo(it) }; scrub = null; scrubRepeats = 0 }

    // The controls go after a while without a key, unless paused, a menu is
    // open or a seek is being previewed.
    LaunchedEffect(shown, lastKey, play.paused, menu, play.phase, scrub) {
        if (!shown || play.paused || menu != null || play.phase != Phase.Playing || scrub != null) return@LaunchedEffect
        delay(IDLE_MS)
        shown = false
    }
    // The preview becomes the seek a moment after the last press.
    LaunchedEffect(scrubAt) {
        if (scrub == null) return@LaunchedEffect
        delay(SCRUB_COMMIT_MS)
        commitScrub()
    }
    // Hidden or the info screen: the screen itself takes the keys; shown:
    // the focus goes to play/pause.
    LaunchedEffect(shown, menu, infoOpen, play.phase) {
        if (play.phase != Phase.Playing) return@LaunchedEffect
        // An open menu takes the focus itself (PlayerMenu).
        if (menu != null && !infoOpen) return@LaunchedEffect
        val target = if (shown && !infoOpen) toggleFocus else root
        // Play/pause can leave the screen focused (the panel fading out)
        // without a focus change being told: its flag starts over here.
        if (target === toggleFocus) toggleFocused = false
        // Play/pause may not be on screen yet (the panel fading in after a
        // menu closes): try again over the next few frames, or the remote
        // would have nothing focused.
        repeat(FOCUS_TRIES) {
            attempt { target.requestFocus() }
            delay(32)
            if (if (target === root) rootFocused else toggleFocused) return@LaunchedEffect
        }
    }
    // The Up next card gone (Cancel, a seek back): the remote's focus comes
    // back to the player (play/pause, or the screen itself).
    var hadUpNext by remember { mutableStateOf(false) }
    LaunchedEffect(play.upNext == null) {
        if (play.upNext != null) { hadUpNext = true; return@LaunchedEffect }
        if (!hadUpNext) return@LaunchedEffect
        hadUpNext = false
        attempt { (if (shown && !infoOpen) toggleFocus else root).requestFocus() }
    }
    // A notice clears itself.
    LaunchedEffect(play.notice) {
        if (play.notice == null) return@LaunchedEffect
        delay(NOTICE_MS)
        play.clearNotice()
    }

    BackHandler(enabled = play.upNext != null || menu != null || infoOpen || scrub != null || (shown && play.phase == Phase.Playing && !play.paused)) {
        when {
            play.upNext != null -> play.cancelUpNext()
            menu == Menu.Languages -> menu = Menu.Search
            menu == Menu.Search -> menu = Menu.Subtitles
            menu != null -> { menu = null; wake() }
            infoOpen -> infoOpen = false
            scrub != null -> { scrub = null; scrubRepeats = 0 }
            else -> shown = false
        }
    }

    // The picture dims while paused (Kodi's pause screen) and under the info screen.
    val dim by animateFloatAsState(
        when {
            infoOpen -> 0.78f
            play.paused && play.phase == Phase.Playing && menu == null -> 0.45f
            else -> 0f
        }, tween(if (play.paused || infoOpen) FADE_IN_MS else FADE_OUT_MS), label = "dim",
    )
    val panelShown = shown && menu == null && !infoOpen && play.phase == Phase.Playing
    // The seek bar leaves with the panel without telling: its flag (which
    // turns left and right into the seek preview) goes with it.
    LaunchedEffect(panelShown) { if (!panelShown) { seekFocused = false; toggleFocused = false } }
    // The subtitle lines move up above the panel while it is up, and back down after.
    val subLift by animateDpAsState(if (!panelShown) 0.dp else if (play.paused) SUB_LIFT_PAUSED else SUB_LIFT, tween(if (panelShown) FADE_IN_MS else FADE_OUT_MS), label = "subLift")

    Box(
        Modifier.fillMaxSize().background(Color.Black)
            .focusRequester(root).onFocusChanged { rootFocused = it.isFocused }.focusable()
            .onPreviewKeyEvent { ev ->
                if (ev.type != KeyEventType.KeyDown) return@onPreviewKeyEvent false
                val code = ev.key.nativeKeyCode
                val playing = play.phase == Phase.Playing
                // The Up next card has the remote: its buttons take the arrows and OK.
                if (play.upNext != null && menu == null && (code in DIRECTIONS || code in OKS)) return@onPreviewKeyEvent false
                when (code) {
                    AndroidKeyEvent.KEYCODE_MEDIA_PLAY_PAUSE, AndroidKeyEvent.KEYCODE_MEDIA_PLAY, AndroidKeyEvent.KEYCODE_MEDIA_PAUSE -> {
                        play.toggle(); if (!infoOpen) wake(); true
                    }
                    AndroidKeyEvent.KEYCODE_MEDIA_FAST_FORWARD -> { play.jump(10); wake(); true }
                    AndroidKeyEvent.KEYCODE_MEDIA_REWIND -> { play.jump(-10); wake(); true }
                    AndroidKeyEvent.KEYCODE_INFO, AndroidKeyEvent.KEYCODE_GUIDE -> {
                        if (playing && menu == null) { infoOpen = !infoOpen; if (!infoOpen) wake() }
                        true
                    }
                    else -> when {
                        !playing -> false
                        // The info screen: any direction or OK closes it (Back too, above).
                        infoOpen -> {
                            if (code in DIRECTIONS || code in OKS) { infoOpen = false; wake(); true } else false
                        }
                        menu != null -> false
                        !shown -> when (code) {
                            // Hidden: a jump, the controls stay away; the time shows for a moment.
                            AndroidKeyEvent.KEYCODE_DPAD_LEFT, AndroidKeyEvent.KEYCODE_DPAD_RIGHT -> {
                                play.jump(if (code == AndroidKeyEvent.KEYCODE_DPAD_LEFT) -10 else 10)
                                play.say("${clock(play.position)} / ${clock(play.duration)}")
                                true
                            }
                            AndroidKeyEvent.KEYCODE_DPAD_UP -> { infoOpen = true; true }
                            in OKS, AndroidKeyEvent.KEYCODE_DPAD_DOWN -> { wake(); true }
                            else -> false
                        }
                        // The seek bar: left and right move the preview, OK seeks there.
                        seekFocused && (code == AndroidKeyEvent.KEYCODE_DPAD_LEFT || code == AndroidKeyEvent.KEYCODE_DPAD_RIGHT) -> {
                            val step = scrubStepS(scrubRepeats) * 1000L * (if (code == AndroidKeyEvent.KEYCODE_DPAD_LEFT) -1 else 1)
                            val from = scrub ?: play.position
                            scrub = (from + step).coerceIn(0, if (play.duration > 0) play.duration else Long.MAX_VALUE)
                            scrubRepeats = if (ev.nativeKeyEvent.repeatCount > 0) scrubRepeats + 1 else 0
                            scrubAt = System.currentTimeMillis()
                            wake()
                            true
                        }
                        seekFocused && code in OKS -> { if (scrub != null) commitScrub() else play.toggle(); wake(); true }
                        else -> { lastKey = System.currentTimeMillis(); false }
                    }
                }
            },
    ) {
        AndroidView(
            factory = { ctx ->
                PlayerView(ctx).apply {
                    useController = false
                    resizeMode = AspectRatioFrameLayout.RESIZE_MODE_FIT
                    keepScreenOn = true
                    // The player draws the subtitles itself (the view below).
                    subtitleView?.visibility = View.GONE
                    // The remote's keys belong to the Compose controls: the
                    // video views never take the focus (a focused view here
                    // swallowed left, right and OK after a menu closed).
                    isFocusable = false
                    isFocusableInTouchMode = false
                    descendantFocusability = android.view.ViewGroup.FOCUS_BLOCK_DESCENDANTS
                    player = play.player
                }
            },
            update = { it.player = play.player },
            modifier = Modifier.fillMaxSize(),
        )
        // The subtitle lines, drawn from the player's position (PlaySession);
        // raised above the panel while it is up.
        AndroidView(
            factory = { ctx ->
                SubtitleView(ctx).apply {
                    isFocusable = false
                    setUserDefaultStyle()
                    // A little larger than the phone's: read from the sofa.
                    setFractionalTextSize(SubtitleView.DEFAULT_TEXT_SIZE_FRACTION * 1.25f)
                    play.cueSink = { cues -> setCues(cues) }
                }
            },
            // Moved, not shrunk: the lines keep their size (it follows the view's height).
            modifier = Modifier.fillMaxSize().offset(y = -subLift),
        )
        if (dim > 0f) Box(Modifier.fillMaxSize().background(Color.Black.copy(alpha = dim)))

        when (play.phase) {
            Phase.Starting -> Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                Text("Starting…", color = Palette.text2, fontSize = Tv.row)
            }
            Phase.Failed -> {
                val back = remember { FocusRequester() }
                LaunchedEffect(Unit) { attempt { back.requestFocus() } }
                Column(Modifier.fillMaxSize(), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.Center) {
                    Text(play.error ?: "The stream stopped", color = Color.White, fontSize = Tv.row, fontWeight = FontWeight.Bold)
                    Spacer(Modifier.height(18.dp))
                    TvButton("Back", { nav.back() }, Modifier.focusRequester(back), icon = "left", tag = "player-back")
                }
            }
            Phase.Playing -> {
                // Loading while the stream fills, and while a paused return
                // decodes up to its first frame (no picture yet to mark Paused).
                if ((play.buffering && !play.paused) || play.priming) {
                    Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                        Text("Loading…", color = Color.White, fontSize = Tv.row, modifier = Modifier.background(Color(0x88000000), RoundedCornerShape(12.dp)).padding(14.dp))
                    }
                }
                // Kodi's pause mark, top left, over the dimmed picture.
                AnimatedVisibility(play.paused && !play.priming && menu == null && !infoOpen, enter = fadeIn(tween(FADE_IN_MS)), exit = fadeOut(tween(FADE_OUT_MS)),
                    modifier = Modifier.align(Alignment.TopStart)) {
                    PausedMark()
                }
                AnimatedVisibility(panelShown, enter = fadeIn(tween(FADE_IN_MS)), exit = fadeOut(tween(FADE_OUT_MS)), modifier = Modifier.fillMaxSize()) {
                    Osd(play, toggleFocus, { toggleFocused = it }, scrub, onMenu = { menu = it; wake() }, onInfo = { infoOpen = true }, onSeekFocus = { seekFocused = it; if (!it) scrub = null })
                }
                AnimatedVisibility(infoOpen, enter = fadeIn(tween(FADE_IN_MS)), exit = fadeOut(tween(FADE_OUT_MS)), modifier = Modifier.fillMaxSize()) {
                    InfoScreen(play)
                }
                AnimatedVisibility(menu != null, enter = fadeIn(tween(FADE_IN_MS)) + slideInHorizontally(tween(FADE_IN_MS)) { it / 6 },
                    exit = fadeOut(tween(FADE_OUT_MS)) + slideOutHorizontally(tween(FADE_OUT_MS)) { it / 6 }, modifier = Modifier.fillMaxSize()) {
                    // The last menu stays drawn while it fades out (a plain
                    // holder: no state write during composition).
                    val last = remember { arrayOf(Menu.Subtitles) }
                    menu?.let { last[0] = it }
                    PlayerMenu(play, last[0], go = { menu = it }, close = { menu = null; wake() })
                }
                // Up next: the next episode's still, name and number, a
                // countdown, Play now (focused) and Cancel.
                AnimatedVisibility(play.upNext != null, enter = fadeIn(tween(FADE_IN_MS)), exit = fadeOut(tween(FADE_OUT_MS)),
                    modifier = Modifier.align(Alignment.TopEnd)) {
                    val last = remember { arrayOf<com.example.movienight.tv.api.WatchNext?>(null) }
                    play.upNext?.let { last[0] = it }
                    last[0]?.let { UpNextCard(play, it) }
                }
                AnimatedVisibility(play.notice != null, enter = fadeIn(tween(FADE_IN_MS)), exit = fadeOut(tween(FADE_OUT_MS)),
                    modifier = Modifier.align(Alignment.TopCenter)) {
                    val lastNotice = remember { arrayOf("") }
                    play.notice?.let { lastNotice[0] = it.first }
                    Text(lastNotice[0], color = Color.White, fontSize = Tv.body, fontWeight = FontWeight.Bold,
                        modifier = Modifier.padding(top = Tv.safeY).background(Color(0xD90B0D12), RoundedCornerShape(22.dp))
                            .padding(horizontal = 20.dp, vertical = 10.dp).testTag("player-notice"))
                }
            }
        }
        // Test builds: the subtitle text on screen, for the walkthrough's
        // sync check (almost invisible; release builds never have it).
        if (BuildConfig.E2E) {
            Text(play.cueText.ifEmpty { "no subtitle" }, color = Color(0x10FFFFFF), fontSize = 6.sp,
                modifier = Modifier.align(Alignment.TopStart).width(300.dp).alpha(0.99f).testTag("player-cue"))
        }
    }
}

private val DIRECTIONS = setOf(AndroidKeyEvent.KEYCODE_DPAD_LEFT, AndroidKeyEvent.KEYCODE_DPAD_RIGHT, AndroidKeyEvent.KEYCODE_DPAD_UP, AndroidKeyEvent.KEYCODE_DPAD_DOWN)
private val OKS = setOf(AndroidKeyEvent.KEYCODE_DPAD_CENTER, AndroidKeyEvent.KEYCODE_ENTER, AndroidKeyEvent.KEYCODE_NUMPAD_ENTER)

/** "Paused", top left, as Kodi marks it. */
@Composable
private fun PausedMark() {
    Row(
        Modifier.padding(horizontal = Tv.safeX, vertical = Tv.safeY).background(Color(0xB30B0D12), RoundedCornerShape(24.dp))
            .padding(horizontal = 16.dp, vertical = 8.dp).testTag("player-paused"),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Icon("pause", Color.White, size = 22.dp)
        Spacer(Modifier.width(8.dp))
        Text("Paused", color = Color.White, fontSize = Tv.row, fontWeight = FontWeight.Bold)
    }
}

/** The Up next card, top right over the picture. */
@Composable
private fun UpNextCard(play: PlaySession, n: com.example.movienight.tv.api.WatchNext) {
    val playNow = remember { FocusRequester() }
    LaunchedEffect(n) { repeat(FOCUS_TRIES) { attempt { playNow.requestFocus() }; delay(32) } }
    Column(
        Modifier.padding(horizontal = Tv.safeX, vertical = Tv.safeY).width(320.dp)
            .background(Color(0xE60B0D12), RoundedCornerShape(16.dp)).padding(14.dp).testTag("upnext-card"),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Text("Up next", color = Palette.accent, fontSize = Tv.small, fontWeight = FontWeight.Bold)
        Box(Modifier.fillMaxWidth().height(164.dp).background(Color(0xFF1A1D24), RoundedCornerShape(10.dp))) {
            play.upNextStill?.let {
                coil3.compose.AsyncImage(model = it, contentDescription = null, contentScale = androidx.compose.ui.layout.ContentScale.Crop,
                    modifier = Modifier.fillMaxSize().clip(RoundedCornerShape(10.dp)))
            }
        }
        Text(episodeCode(n.season, n.episode), color = Palette.text2, fontSize = Tv.small, fontWeight = FontWeight.Bold, modifier = Modifier.testTag("upnext-code"))
        Text(n.title, color = Color.White, fontSize = Tv.body, fontWeight = FontWeight.Bold, maxLines = 2,
            overflow = androidx.compose.ui.text.style.TextOverflow.Ellipsis)
        Text("Plays in ${play.upNextLeft} s", color = Palette.text2, fontSize = Tv.small, modifier = Modifier.testTag("upnext-count"))
        Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
            TvButton("Play now", { play.goNext() }, Modifier.focusRequester(playNow), icon = "play", accent = true, tag = "upnext-play")
            TvButton("Cancel", { play.cancelUpNext() }, tag = "upnext-cancel")
        }
    }
}
