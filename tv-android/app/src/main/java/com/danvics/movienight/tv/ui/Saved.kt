package com.example.movienight.tv.ui

import com.example.movienight.tv.attempt
import android.content.Context
import com.example.movienight.tv.player.Resume
import kotlinx.serialization.Serializable
import kotlinx.serialization.Transient
import kotlinx.serialization.json.Json
import java.security.MessageDigest

/**
 * Coming back to the app where it was left.
 *
 * Android may end a TV app's process while it is in the background (the
 * Home button, another app, the TV asleep), and a fresh start used to open
 * on Home. The screens open (Home, a title, the player), what had the focus
 * on each, and where the player was are saved here and put back on the next
 * start, unless they are stale: older than [SAVED_FOR_MS], from another
 * sign-in, or from another profile. Then the app starts on Home as before.
 *
 * The rules are plain functions ([SavedNav.usable]) so the unit tests can
 * check them without a TV; [NavStore] only keeps the JSON.
 */

/** How long a saved place counts as "where you were". */
const val SAVED_FOR_MS = 24 * 60 * 60 * 1000L

/**
 * A page's own place, put back when the page is shown again: what had the
 * focus (a key the page gives: "title-play", "episodes|3", a Home row and
 * card), its index in its row, and a page's sub-choice (Home's For You,
 * Movies or Shows; a title's season).
 */
@Serializable
class Place(
    var focus: String? = null,
    var col: Int = 0,
    var sub: String? = null,
) {
    /** The page is being shown again: its focus goes back to [focus]
     * instead of the page's first button or card. Cleared once it has. */
    @Transient var restoring: Boolean = false
}

/** One screen in the app's stack, with its place (and the player's resume). */
@Serializable
class Entry(
    val screen: Screen,
    val place: Place = Place(),
    var resume: Resume? = null,
)

/** The saved stack, with who and when it belongs to. */
@Serializable
data class SavedNav(
    /** When it was saved (milliseconds since 1970). */
    val at: Long,
    val server: String,
    val user: String,
    /** [tokenTag] of the sign-in: a sign-out and in again starts fresh. */
    val token: String,
    /** The profile in use, when known. */
    val profile: Int? = null,
    val stack: List<Entry>,
) {
    /**
     * The screens to put back, or null to start on Home: too old (or saved
     * "in the future", a clock that jumped), another server, user or
     * sign-in, another profile (when both are known), or nothing sensible.
     * A player whose film had ended is left out (its title page shows).
     */
    fun usable(now: Long, server: String, user: String, token: String, profile: Int?): List<Entry>? {
        if (now - at !in 0..SAVED_FOR_MS) return null
        if (server != this.server || user != this.user || token != this.token) return null
        if (profile != null && this.profile != null && profile != this.profile) return null
        val s = stack.filterNot { it.screen is Screen.Player && it.resume?.ended == true }
        if (s.isEmpty() || s.first().screen !is Screen.Main) return null
        return s
    }

    fun encode(): String = json.encodeToString(serializer(), this)

    companion object {
        private val json = Json { ignoreUnknownKeys = true }

        /** The saved JSON, or null when it is missing or unreadable (an
         * older or newer app's): a fresh start, never a crash. */
        fun decode(text: String?): SavedNav? =
            if (text.isNullOrEmpty()) null else attempt { json.decodeFromString(serializer(), text) }.getOrNull()
    }
}

/** More than Home itself: a title, the player, or another place. The
 * "Who's watching?" question is skipped when this is put back. */
fun List<Entry>.deep(): Boolean = size > 1 || (firstOrNull()?.screen as? Screen.Main)?.tab != Tab.Home

/** A short fingerprint of the sign-in's token (never the token itself). */
fun tokenTag(token: String): String =
    MessageDigest.getInstance("SHA-256").digest(token.toByteArray()).take(8).joinToString("") { "%02x".format(it) }

/** The saved stack in the app's private storage. */
class NavStore(context: Context) {
    private val prefs = context.getSharedPreferences("nav", Context.MODE_PRIVATE)

    fun read(): SavedNav? = SavedNav.decode(prefs.getString(KEY, null))

    fun write(saved: SavedNav) { prefs.edit().putString(KEY, saved.encode()).apply() }

    private companion object { const val KEY = "saved" }
}
