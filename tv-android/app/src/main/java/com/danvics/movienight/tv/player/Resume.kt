package com.example.movienight.tv.player

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

/**
 * Where a play was when the app left the screen (the Home button, another
 * app, the TV going to sleep), kept with the player's place in the saved
 * screens (ui/Saved.kt). Coming back, even after Android has ended the
 * app's process, the player opens here, paused, with the same choices.
 *
 * The server's resume point is a separate thing: it is what the title page
 * and Continue watching offer on every device. This one is only this TV's
 * way back into the exact second it left.
 */
@Serializable
data class Resume(
    @SerialName("position_ms") val positionMs: Long,
    /** The audio track chosen (the server's index), or none chosen. */
    val audio: Int? = null,
    /** The subtitle: [code] of a [SubChoice]; null means none was known. */
    val subtitle: String? = null,
    /** A picture subtitle the server was burning into the HLS stream. */
    val burn: Int? = null,
    val speed: Float = 1f,
    /** The stream was HLS: the audio track and a burnt-in subtitle are asked
     * of the server again (a file plays as it is; its tracks are picked here). */
    val hls: Boolean = false,
    /** The film had ended: coming back goes to its title page instead. */
    val ended: Boolean = false,
)

/** A subtitle choice as a short word for [Resume.subtitle]: "off", "t3"
 * (the file's track 3), "o12" (online subtitle 12). */
fun SubChoice?.code(): String = when (this) {
    null -> "off"
    is SubChoice.Track -> "t$index"
    is SubChoice.Online -> "o$id"
}

/** The choice a [code] names; "off" and anything unreadable are no subtitle. */
fun subChoiceOf(code: String): SubChoice? {
    val n = code.drop(1).toIntOrNull() ?: return null
    return when (code.firstOrNull()) {
        't' -> SubChoice.Track(n)
        'o' -> SubChoice.Online(n)
        else -> null
    }
}
