package com.example.movienight.tv.crash

import com.example.movienight.tv.attempt
import android.content.Context
import android.os.Build
import android.util.Log
import com.example.movienight.tv.BuildConfig
import com.example.movienight.tv.api.Api
import com.example.movienight.tv.api.Session
import com.example.movienight.tv.api.readJson
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import java.io.File
import java.util.UUID

@Serializable
private data class ErrorReportsOut(val app: Boolean = false)

@Serializable
private data class MethodsOut(@SerialName("error_reports") val errorReports: ErrorReportsOut = ErrorReportsOut())

/**
 * Crash reports from the TV app, as the phone app sends them: to the Movie
 * Night server it is signed in to (POST /api/v1/errors/app), which checks
 * and limits them and forwards them to the collector (GlitchTip) with its
 * own DSN. Off until that server says it takes them (GET
 * /api/v1/auth/methods, error_reports.app); the answer is kept, so a crash
 * in the first seconds of the next start is caught too.
 *
 * A crash is written to the app's private storage as it happens (no
 * network at that moment: the process is ending) and sent on the next
 * start. Only crashes go: the exception, its stack and the versions
 * (CrashEvent.kt), never the person, a token or an address's query.
 */
object CrashReports {
    private const val PREFS = "crash"
    private const val ON_FOR = "on_for"
    private const val MAX_WAITING = 5
    private val ENVELOPE = "application/x-sentry-envelope".toMediaType()

    private fun dir(context: Context) = File(context.filesDir, "crashes").apply { mkdirs() }

    /** Catches crashes from now on (each written down while reports are on
     * for the server in use), then lets Android end the app as before. */
    fun install(context: Context, session: Session) {
        val app = context.applicationContext
        val before = Thread.getDefaultUncaughtExceptionHandler()
        Thread.setDefaultUncaughtExceptionHandler { thread, e ->
            attempt { record(app, session, e) }
            before?.uncaughtException(thread, e)
        }
    }

    private fun record(context: Context, session: Session, e: Throwable) {
        val prefs = context.getSharedPreferences(PREFS, Context.MODE_PRIVATE)
        if (session.server.isEmpty() || prefs.getString(ON_FOR, null) != session.server) return
        val files = dir(context)
        if ((files.list()?.size ?: 0) >= MAX_WAITING) return // a crash loop: the first few say enough
        val id = UUID.randomUUID().toString().replace("-", "")
        val event = crashEvent(e, id, System.currentTimeMillis() / 1000.0, release(), Build.VERSION.RELEASE ?: "", Build.MODEL ?: "")
        File(files, "$id.json").writeText(event.toString())
    }

    private fun release() = "movienight-tv@${BuildConfig.VERSION_NAME}+${BuildConfig.VERSION_CODE}"

    /**
     * Asks the server whether it takes reports, keeps the answer, and sends
     * the crashes waiting (or drops them when it doesn't take them). Quiet on
     * every failure: reports never get in the way of the app.
     */
    suspend fun refreshAndSend(context: Context, api: Api, server: String) = withContext(Dispatchers.IO) {
        if (server.isEmpty()) return@withContext
        val prefs = context.getSharedPreferences(PREFS, Context.MODE_PRIVATE)
        val on = attempt { readJson<MethodsOut>(api.open("GET", server, "/api/v1/auth/methods", null)).errorReports.app }.getOrNull()
            ?: return@withContext // offline: decide next time
        prefs.edit().apply { if (on) putString(ON_FOR, server) else remove(ON_FOR) }.apply()
        val waiting = dir(context).listFiles().orEmpty().filter { it.name.endsWith(".json") }
        if (!on) { waiting.forEach { it.delete() }; return@withContext }
        for (f in waiting) {
            val event = attempt { readJson<kotlinx.serialization.json.JsonObject>(f.readText()) }.getOrNull()
            if (event == null) { f.delete(); continue }
            val req = Request.Builder().url("$server/api/v1/errors/app")
                // Every /api write carries it (the server's CSRF guard); no token.
                .header("X-Requested-With", "movienight")
                .post(envelope(event, server).toRequestBody(ENVELOPE)).build()
            val code = attempt { api.http.newCall(req).execute().use { it.code } }.getOrDefault(0)
            Log.i("mn-crash", "crash report sent: $code")
            // Sent, or refused for good (too large, not an envelope): gone.
            // Busy (429, 503) or offline: tried again next start.
            if (code in 200..499 && code != 429) f.delete()
        }
    }
}
