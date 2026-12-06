package com.example.movienight.tv.ui

import android.util.Log
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.MutableState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.Modifier
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.testTagsAsResourceId
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LifecycleEventEffect
import com.example.movienight.tv.api.Api
import com.example.movienight.tv.api.Profiles
import com.example.movienight.tv.api.Session
import com.example.movienight.tv.crash.CrashReports
import com.example.movienight.tv.player.PlayerScreen
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

/** Where the app is: the places under the rail, a title, the player.
 * Serializable: the stack is saved for coming back (Saved.kt). */
@Serializable
sealed interface Screen {
    @Serializable @SerialName("main")
    data class Main(val tab: Tab = Tab.Home) : Screen
    @Serializable @SerialName("title")
    data class Title(val media: String, val id: Int, val season: Int? = null, val episode: Int? = null) : Screen
    @Serializable @SerialName("player")
    data class Player(val media: String, val id: Int, val season: Int?, val episode: Int?, val fromStart: Boolean) : Screen
    /** A whole collection as a grid: kind is watchlist, favorites, ratings,
     * list (with its id), history, requests, or browse: a Home row's See
     * all, the row's [key] on Home's [tab] (Grid.kt). */
    @Serializable @SerialName("grid")
    data class Grid(val kind: String, val name: String, val id: Int? = null, val key: String? = null, val tab: String? = null) : Screen
}

@Serializable
enum class Tab(val label: String, val icon: String) {
    Home("Home", "home"), Search("Search", "search"), Movies("Movies", "film"), Shows("Shows", "tv"), Lists("My lists", "lists"), Profile("Profile", "user")
}

/** A movienight:// link (a title, or a place). */
sealed interface Link {
    data class ToTitle(val media: String, val id: Int) : Link
    data class ToTab(val tab: Tab) : Link

    companion object {
        fun parse(parts: List<String>): Link? = when (parts.firstOrNull()) {
            "title" -> parts.getOrNull(2)?.toIntOrNull()?.let { id -> parts[1].takeIf { it == "movie" || it == "tv" }?.let { ToTitle(it, id) } }
            "search" -> ToTab(Tab.Search)
            "discover", "movies" -> ToTab(Tab.Movies)
            "shows" -> ToTab(Tab.Shows)
            "lists" -> ToTab(Tab.Lists)
            "profile" -> ToTab(Tab.Profile)
            "", null -> ToTab(Tab.Home)
            else -> null
        }
    }
}

/**
 * What every screen reaches: the API, and how to go somewhere. The stack
 * is saved (to [store]) on every move and when the app leaves the screen,
 * so a fresh start after Android ended the process comes back to it.
 */
class Nav(val api: Api, val session: Session, private val store: NavStore?) {
    val stack = mutableStateListOf(Entry(Screen.Main()))
    /** Opens [s]; a screen already in the stack is gone back to instead
     * of opened twice (stackWith), so Back always reaches the screen before. */
    fun push(s: Screen) {
        val next = stackWith(stack.toList(), s)
        // Gone back to an entry that stays: its focus comes back.
        if (next.size <= stack.size && next.last() === stack.getOrNull(next.lastIndex)) next.last().place.restoring = true
        stack.clear()
        stack.addAll(next)
        save()
    }
    fun back(): Boolean {
        if (stack.size <= 1) return false
        stack.removeAt(stack.lastIndex)
        // The page under it is shown again: its focus goes back where it was.
        stack.last().place.restoring = true
        save()
        return true
    }
    fun tab(t: Tab) { stack.clear(); stack.add(Entry(Screen.Main(t))); save() }
    fun title(media: String, id: Int, season: Int? = null, episode: Int? = null) = push(Screen.Title(media, id, season, episode))
    fun play(media: String, id: Int, season: Int? = null, episode: Int? = null, fromStart: Boolean = false) =
        push(Screen.Player(media, id, season, episode, fromStart))
    fun grid(kind: String, name: String, id: Int? = null) = push(Screen.Grid(kind, name, id))

    /** "Who's watching?" again (Profile → Switch profile). */
    var picking by mutableStateOf(false)

    /** Handed from an episode's player to the next one's (Up next, Next): the audio language. */
    var carry: com.example.movienight.tv.player.Carry? = null

    /** The profile in use, when the server has said (kept with the saved stack). */
    var profile: Int? = null

    /** Saving starts once the start has decided what to show: until then
     * a save would overwrite the stack about to be put back with Home. */
    var ready = false

    /** Puts a saved stack back; every page in it restores its focus. */
    fun restore(entries: List<Entry>) {
        entries.forEach { it.place.restoring = true }
        stack.clear()
        stack.addAll(entries)
        Log.i("mn-restore", "put back: " + entries.joinToString(" > ") { it.screen.toString() } +
            (entries.last().resume?.let { " at ${it.positionMs} ms" } ?: ""))
    }

    /** Writes the stack as it is now (cheap: a few hundred bytes, written in the background). */
    fun save() {
        val token = session.token ?: return
        if (!ready || store == null) return
        store.write(SavedNav(System.currentTimeMillis(), session.server, session.user, tokenTag(token), profile, stack.toList()))
    }
}

/** The same place: a title (any season or episode of it), the same
 * player, the same collection. Pages under the rail are never pushed. */
fun Screen.sameAs(o: Screen): Boolean = when (this) {
    is Screen.Title -> o is Screen.Title && o.media == media && o.id == id
    is Screen.Player -> o is Screen.Player && o.media == media && o.id == id && o.season == season && o.episode == episode
    is Screen.Grid -> o is Screen.Grid && o.kind == kind && o.id == id && o.key == key && o.tab == tab
    is Screen.Main -> o is Screen.Main && o.tab == tab
}

/**
 * The stack after opening [s]: when the same place is already in it, the
 * stack goes back to it (what was above goes) instead of growing, so a
 * title opened from its own "More like this" chain, or a link sent twice,
 * never makes Back loop. The same title with another season or episode
 * to show starts afresh in that place.
 */
fun stackWith(stack: List<Entry>, s: Screen): List<Entry> {
    val at = stack.indexOfLast { it.screen.sameAs(s) }
    if (at < 0) return stack + Entry(s)
    val kept = stack.take(at)
    val old = stack[at]
    val sameView = old.screen == s || (s is Screen.Title && s.season == null && s.episode == null)
    return kept + (if (sameView) old else Entry(s))
}

/** The page being drawn's own place (its saved focus); each stack entry provides its own. */
val LocalPlace = staticCompositionLocalOf { Place() }

val LocalNav = staticCompositionLocalOf<Nav> { error("no Nav") }

/**
 * The app: sign-in while there is no token, then "Who's watching?" once per
 * start on an account with more than one profile, then the places and pages.
 * Back pops a page; on the places it goes to the rail first (Main), then
 * leaves the app.
 */
@OptIn(ExperimentalComposeUiApi::class)
@Composable
fun App(session: Session, api: Api, store: NavStore, link: MutableState<Link?>) {
    // Back is always the app's Back (the BackHandlers below, then leaving
    // the app), sent on the key's release as Android does. Compose would
    // otherwise first use it to move the focus out of a row or a group (its
    // TV focus "exit"), so one press of Back sometimes did nothing visible.
    val back = androidx.activity.compose.LocalOnBackPressedDispatcherOwner.current?.onBackPressedDispatcher
    // Crash reports: whether this server takes them, and the ones waiting
    // from an earlier crash (crash/CrashReports.kt). Signed in or not.
    val context = androidx.compose.ui.platform.LocalContext.current
    LaunchedEffect(session.server) { CrashReports.refreshAndSend(context, api, session.server) }
    // testTagsAsResourceId: the walkthroughs (Maestro) find buttons by their test tags.
    Box(
        Modifier.fillMaxSize().background(Palette.bg).semantics { testTagsAsResourceId = true }
            .onPreviewKeyEvent { e ->
                if (e.key != Key.Back) return@onPreviewKeyEvent false
                if (e.type == KeyEventType.KeyUp) back?.onBackPressed()
                true
            },
    ) {
        if (session.token == null) {
            SignInScreen(session, api)
            return@Box
        }
        val nav = remember(session.token) { Nav(api, session, store) }
        // Once per start (and after each sign-in): put back where the app
        // was left, when that is fresh and still this sign-in and profile;
        // otherwise ask who is watching when the account has more than one
        // profile. Coming back into a title or the player skips the question.
        var checked by remember(session.token) { mutableStateOf(false) }
        LaunchedEffect(session.token) {
            val p = try {
                api.get<Profiles>("/api/v1/profiles")
            } catch (_: Exception) {
                null // Offline or an older server: go on as the profile in use.
            }
            nav.profile = p?.items?.firstOrNull { it.active }?.id ?: p?.active?.takeIf { it > 0 }
            val token = session.token
            val back = if (token == null) null else
                store.read()?.usable(System.currentTimeMillis(), session.server, session.user, tokenTag(token), nav.profile)
            if (back != null) nav.restore(back)
            nav.picking = (p?.items?.size ?: 0) > 1 && back?.deep() != true
            nav.ready = true
            checked = true
        }
        LaunchedEffect(link.value, checked) {
            if (!checked) return@LaunchedEffect
            when (val l = link.value) {
                is Link.ToTitle -> nav.title(l.media, l.id)
                is Link.ToTab -> nav.tab(l.tab)
                null -> {}
            }
            link.value = null
        }
        if (!checked) return@Box
        CompositionLocalProvider(LocalNav provides nav) {
            if (nav.picking) {
                WhoScreen(onDone = { nav.picking = false; nav.tab(Tab.Home) })
                return@CompositionLocalProvider
            }
            // Leaving the screen (Home, another app): the stack is saved as it
            // is, with each page's focus (the player saves its second itself).
            LifecycleEventEffect(Lifecycle.Event.ON_STOP) { nav.save() }
            BackHandler(enabled = nav.stack.size > 1) { nav.back() }
            val entry = nav.stack.last()
            // One composition per entry: a page shown again starts afresh and
            // puts its focus back from its place.
            key(entry) {
                CompositionLocalProvider(LocalPlace provides entry.place) {
                    when (val s = entry.screen) {
                        is Screen.Main -> MainScreen(s.tab)
                        is Screen.Title -> TitleScreen(s)
                        is Screen.Player -> PlayerScreen(s, entry)
                        is Screen.Grid -> GridScreen(s)
                    }
                }
            }
        }
    }
}
