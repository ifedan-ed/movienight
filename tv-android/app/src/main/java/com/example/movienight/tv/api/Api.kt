package com.example.movienight.tv.api

import android.content.Context
import android.os.Build
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.TimeoutCancellationException
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withTimeout
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.intOrNull
import kotlinx.serialization.json.decodeFromJsonElement
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.serializer
import okhttp3.Call
import okhttp3.Callback
import okhttp3.Dispatcher
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import okhttp3.Response
import java.io.IOException
import java.util.concurrent.TimeUnit
import kotlin.coroutines.resumeWithException

/** A refusal or failure, in the server's own words when it gave some. */
class ApiError(val status: Int, message: String) : Exception(message)

/** The JSON reader: unknown fields are ignored (a newer server), nulls are
 * left out when sending (the server reads a missing field as none). */
val json = Json {
    ignoreUnknownKeys = true
    explicitNulls = false
    encodeDefaults = true
    coerceInputValues = true
}

private val JSON = "application/json".toMediaType()

/** How long "Sign out of this TV" waits for the server before signing out here anyway. */
private const val SIGN_OUT_WAIT_MS = 5000L

/** How long a slow call (the AI's best guess) waits for the server's answer. */
private const val SLOW_READ_S = 190L

/** What a caller sees when an answer arrives but can't be read. */
const val UNREADABLE = "The server's answer couldn't be read"

/**
 * Reads an answer as [T]. An answer that isn't what the app expects (an
 * older or broken server, a proxy's error page) is an [ApiError] like any
 * refusal, which every caller already shows, never a crash.
 */
inline fun <reified T> readJson(text: String): T = try {
    json.decodeFromString(serializer<T>(), text)
} catch (e: IllegalArgumentException) { // SerializationException among them
    throw ApiError(0, UNREADABLE)
}

/**
 * The Movie Night API, as the TV uses it. One OkHttp client for the whole
 * app (the API, the pictures through Coil, and the player's own streams use
 * their own clients built from it, sharing its connection pool).
 *
 * Every call carries the device token and "X-Requested-With: movienight",
 * as the phone app's do. A 401 means the token is gone (signed out on the
 * website, or the device removed): the session is cleared and the app goes
 * back to sign-in.
 */
class Api(private val session: Session) {
    val http: OkHttpClient = OkHttpClient.Builder()
        .connectTimeout(15, TimeUnit.SECONDS)
        .readTimeout(30, TimeUnit.SECONDS)
        .build()

    /**
     * The client for a call that may wait long: the AI's best guess, which
     * waits as long as the server lets the model think (the phone app
     * waits as long). It shares the connection pool, but has a dispatcher
     * of its own, so a guess still being asked never takes one of the
     * places (five per host) that Search's next words and the posters
     * need: the normal results are never slower for it.
     */
    private val slowHttp: OkHttpClient by lazy { slowClient(http) }

    val server: String get() = session.server

    /**
     * The client for addresses the server hands out (pictures, the
     * player's stream and subtitle files): the device token is added only
     * to this server's own API ([ownsApi]). The stream and subtitle links
     * may be on another host (the media service's public address) and
     * carry their own short-lived ticket; the token never goes there.
     */
    val linkHttp: OkHttpClient by lazy {
        http.newBuilder().addInterceptor { chain ->
            val req = chain.request()
            val token = session.token
            chain.proceed(if (token != null && ownsApi(session.server, req.url.toString())) req.newBuilder().header("Authorization", "Bearer $token").build() else req)
        }.build()
    }

    /** An absolute address for a path the server gave ("/img/...", "/api/v1/..."). */
    fun absolute(path: String): String = if (path.startsWith("http://") || path.startsWith("https://")) path else server + path

    /** TMDB's pictures from the server's own store, as the phone app asks for them. */
    fun image(path: String?, size: String = "w342"): String? = path?.let { if (it.startsWith("http")) it else "$server/img/$size$it" }

    suspend inline fun <reified T> get(path: String): T = decode(call("GET", path, null))
    /** A GET that may wait long (the AI's best guess), on [slowHttp]. */
    suspend inline fun <reified T> getSlow(path: String): T = decode(call("GET", path, null, slow = true))
    suspend inline fun <reified T, reified B> post(path: String, body: B): T = decode(call("POST", path, json.encodeToString(serializer<B>(), body)))
    suspend inline fun <reified T, reified B> put(path: String, body: B): T = decode(call("PUT", path, json.encodeToString(serializer<B>(), body)))
    suspend fun postEmpty(path: String) { call("POST", path, "{}") }
    suspend fun delete(path: String) { call("DELETE", path, null) }

    inline fun <reified T> decode(text: String): T = readJson(text)

    /** Home's rows: poster rows and Continue watching rows in one list. */
    suspend fun rows(key: String, tab: String): List<Row> {
        val text = call("GET", "/api/v1/rows/${enc(key)}?tab=$tab", null)
        return try { parseRows(text) } catch (e: IllegalArgumentException) { throw ApiError(0, UNREADABLE) }
    }

    suspend fun call(method: String, path: String, body: String?, slow: Boolean = false): String {
        val token = session.token ?: throw ApiError(401, "Signed out")
        return send(method, server + path, body, token, if (slow) slowHttp else http)
    }

    /**
     * "Sign out of this TV": the token is signed out on the server too, so
     * it stops working and leaves the account's Signed-in devices
     * (POST /api/v1/app/sign-out; a server from before that route takes
     * DELETE /api/v1/me/devices/{id}). The TV forgets it whatever the
     * server answers: offline, it is still signed out here, and the token
     * runs out unused on the server by itself.
     */
    suspend fun signOutHere() {
        val device = session.deviceId
        try {
            withTimeout(SIGN_OUT_WAIT_MS) {
                try {
                    call("POST", "/api/v1/app/sign-out", "{}")
                } catch (e: ApiError) {
                    if (e.status == 404 && device > 0) call("DELETE", "/api/v1/me/devices/$device", null) else throw e
                }
            }
        } catch (_: ApiError) {
        } catch (_: TimeoutCancellationException) {
        } finally {
            session.signOut()
        }
    }

    /** Calls made before there is a token: sign-in by code or password. */
    suspend fun open(method: String, server: String, path: String, body: String?): String = send(method, server + path, body, null)

    private suspend fun send(method: String, url: String, body: String?, token: String?, client: OkHttpClient = http): String = withContext(Dispatchers.IO) {
        val req = Request.Builder().url(url)
            .header("X-Requested-With", "movienight")
            .apply { if (token != null) header("Authorization", "Bearer $token") }
            .method(method, body?.toRequestBody(JSON) ?: if (method == "POST") "{}".toRequestBody(JSON) else null)
            .build()
        val res = try {
            client.newCall(req).await()
        } catch (e: IOException) {
            throw ApiError(0, "No connection. Check the network.")
        }
        res.use { r ->
            // The connection can drop halfway through the answer.
            val text = try { r.body?.string().orEmpty() } catch (e: IOException) { throw ApiError(0, "No connection. Check the network.") }
            if (r.code == 401 && token != null) {
                session.signOut()
                throw ApiError(401, "Signed out")
            }
            if (!r.isSuccessful) throw ApiError(r.code, detail(text) ?: "Something went wrong (${r.code})")
            text
        }
    }

    private fun detail(text: String): String? = try {
        (json.parseToJsonElement(text) as? JsonObject)?.get("detail")?.jsonPrimitive?.content
    } catch (_: Exception) {
        null
    }

    companion object {
        /** Whether [url] is under [server]'s own API ("<server>/api/..."), the
         * only place the device token is sent. A look-alike host
         * ("https://mn.example.com.evil/api/") is not. */
        fun ownsApi(server: String, url: String): Boolean = server.isNotEmpty() && url.startsWith("$server/api/")

        /** [base]'s connection pool and settings, with a dispatcher of its
         * own and the long read timeout of a slow call ([slowHttp]). */
        fun slowClient(base: OkHttpClient): OkHttpClient =
            base.newBuilder().dispatcher(Dispatcher()).readTimeout(SLOW_READ_S, TimeUnit.SECONDS).build()

        fun enc(s: String): String = java.net.URLEncoder.encode(s, "UTF-8").replace("+", "%20")

        /** The name this TV shows under the account's signed-in devices. */
        fun deviceName(context: Context): String =
            (android.provider.Settings.Global.getString(context.contentResolver, "device_name") ?: Build.MODEL).let { "Reelwise on $it" }
    }
}

/**
 * GET /api/v1/rows/{key}'s answer: poster rows and Continue watching
 * ("landscape") rows in one list. A poster row keeps the server's `more`
 * (it has more than it shows: its See all) and `list_id` (one of the
 * person's lists). Throws IllegalArgumentException on an unreadable answer.
 */
fun parseRows(text: String): List<Row> {
    val obj = json.parseToJsonElement(text) as? JsonObject ?: return emptyList()
    val rows = obj["rows"] as? JsonArray ?: return emptyList()
    return rows.mapNotNull { el ->
        val o = el as? JsonObject ?: return@mapNotNull null
        val id = o["id"]?.jsonPrimitive?.content ?: return@mapNotNull null
        val title = o["title"]?.jsonPrimitive?.content ?: ""
        val items = o["items"] as? JsonArray ?: return@mapNotNull null
        if (o["style"]?.jsonPrimitive?.content == "landscape") {
            WideRow(id, title, items.map { json.decodeFromJsonElement<UpNext>(it) })
        } else {
            val more = (o["more"] as? JsonObject)?.let { json.decodeFromJsonElement<RowMore>(it) }
            val listId = (o["list_id"] as? JsonPrimitive)?.intOrNull
            PosterRow(id, title, items.map { json.decodeFromJsonElement<Card>(it) }, more, listId)
        }
    }
}

/** OkHttp's callback as a suspending call that a cancelled screen stops. */
suspend fun Call.await(): Response = suspendCancellableCoroutine { cont ->
    enqueue(object : Callback {
        override fun onResponse(call: Call, response: Response) = cont.resume(response) { _: Throwable -> response.close() }
        override fun onFailure(call: Call, e: IOException) {
            if (!cont.isCancelled) cont.resumeWithException(e)
        }
    })
    cont.invokeOnCancellation { cancel() }
}
