package com.example.movienight.tv.api

import android.content.Context
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue

/**
 * Who this TV is signed in as: the server's address and the device token.
 * Kept in the app's private storage (no other app can read it; a TV has no
 * lock screen that a keystore-backed store would add anything to). The
 * address stays after a sign-out, so signing in again needs no typing.
 *
 * `token` is Compose state: signing out anywhere (a 401) sends the app
 * back to sign-in at once.
 */
class Session(context: Context) {
    private val prefs = context.getSharedPreferences("session", Context.MODE_PRIVATE)

    var server: String by mutableStateOf(prefs.getString("server", "") ?: "")
        private set
    var token: String? by mutableStateOf(prefs.getString("token", null))
        private set
    var user: String by mutableStateOf(prefs.getString("user", "") ?: "")
        private set
    /** This TV's entry in the account's Signed-in devices (0: not known,
     * an older server or a test sign-in). */
    var deviceId: Int = prefs.getInt("device", 0)
        private set

    fun useServer(address: String) {
        server = address
        prefs.edit().putString("server", address).apply()
    }

    fun signIn(address: String, newToken: String, newUser: String, newDeviceId: Int? = null) {
        server = address
        token = newToken
        user = newUser
        deviceId = newDeviceId ?: 0
        prefs.edit().putString("server", address).putString("token", newToken).putString("user", newUser).putInt("device", deviceId).apply()
    }

    /** Forgets the token on this TV (the server's side: Api.signOutHere). */
    fun signOut() {
        token = null
        deviceId = 0
        prefs.edit().remove("token").remove("device").apply()
    }

    companion object {
        /**
         * What is wrong with a typed address, or null when it can be used.
         * Only https: the device token and every sign-in go over this
         * address, and plain http would send them readable to anyone on
         * the network.
         */
        fun problem(input: String): String? {
            val s = input.trim()
            return when {
                s.isEmpty() -> "Type your Movie Night address"
                s.startsWith("http://", true) -> "Use the https:// address. Plain http:// would send your sign-in unprotected."
                s.contains("://") && !s.startsWith("https://", true) -> "Use the https:// address"
                else -> null
            }
        }

        /** "movienight.example.com" → "https://movienight.example.com", as the phone app reads it. */
        fun normalize(input: String): String {
            var s = input.trim()
            if (s.isEmpty()) return ""
            if (!s.startsWith("http://", true) && !s.startsWith("https://", true)) s = "https://$s"
            return s.trimEnd('/')
        }
    }
}
