package com.example.movienight.tv.crash

import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonArray
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray
import kotlinx.serialization.json.putJsonObject

/**
 * A crash as a Sentry event, and the envelope it travels in, for the Movie
 * Night server's relay (POST /api/v1/errors/app), which checks it, scrubs it
 * again and forwards it to the collector (GlitchTip) with the real DSN. The
 * same relay and rules as the phone app's reports. Plain functions: the unit
 * tests check what leaves the TV.
 *
 * What goes: the exception's class, its message (scrubbed: [scrub]), the
 * stack, the app's version and the Android version and TV model. Never the
 * person, the device's own name, a token or a query string.
 */

/** Our own code's frames ("in app" in the collector's view of the stack). */
private const val OURS = "com.example.movienight"

/** At most this many causes and frames, so one report stays far under the relay's 200 KB. */
private const val MAX_CAUSES = 5
private const val MAX_FRAMES = 120
private const val MAX_TEXT = 2000

private val tokenRe = Regex("""mn_(app|kodi|scr)_[A-Za-z0-9_\-]+""")
private val bearerRe = Regex("""(?i)bearer\s+\S+""")
private val queryRe = Regex("""(https?://[^\s?#"']+)[?#][^\s"']*""")

/** A message with no secret in it: device tokens and Bearer values go, and
 * an address keeps no query (a stream's ticket, search words). */
fun scrub(text: String): String =
    text.replace(tokenRe, "[token]").replace(bearerRe, "Bearer [token]").replace(queryRe, "$1").take(MAX_TEXT)

/**
 * The event for [t]: Sentry's format, the innermost cause first and the
 * thrown exception last, each stack oldest call first.
 */
fun crashEvent(t: Throwable, id: String, atSeconds: Double, release: String, osVersion: String, model: String): JsonObject {
    val chain = generateSequence(t) { it.cause?.takeIf { c -> c !== it } }.take(MAX_CAUSES).toList().asReversed()
    return buildJsonObject {
        put("event_id", id)
        put("timestamp", atSeconds)
        put("platform", "java")
        put("level", "fatal")
        put("release", release)
        putJsonObject("tags") { put("app", "tv"); put("os", "android"); put("os_version", osVersion) }
        putJsonObject("contexts") {
            putJsonObject("os") { put("name", "Android"); put("version", osVersion) }
            putJsonObject("device") { put("model", model) }
        }
        putJsonObject("exception") {
            put("values", buildJsonArray { chain.forEachIndexed { i, e -> add(exceptionValue(e, outermost = i == chain.lastIndex)) } })
        }
    }
}

private fun exceptionValue(e: Throwable, outermost: Boolean): JsonObject = buildJsonObject {
    put("type", e.javaClass.simpleName)
    put("module", e.javaClass.`package`?.name ?: "")
    put("value", scrub(e.message ?: ""))
    if (outermost) putJsonObject("mechanism") { put("type", "UncaughtExceptionHandler"); put("handled", false) }
    putJsonObject("stacktrace") {
        putJsonArray("frames") {
            e.stackTrace.take(MAX_FRAMES).asReversed().forEach { f ->
                add(buildJsonObject {
                    put("module", f.className)
                    put("function", f.methodName)
                    f.fileName?.let { put("filename", it) }
                    if (f.lineNumber > 0) put("lineno", f.lineNumber)
                    put("in_app", f.className.startsWith(OURS))
                })
            }
        }
    }
}

/**
 * The envelope: its header (the event's id and a placeholder DSN, which the
 * relay swaps for the real one; the TV never holds a collector key), then
 * the one event item.
 */
fun envelope(event: JsonObject, server: String): ByteArray {
    val host = server.substringAfter("://").substringBefore('/')
    val scheme = server.substringBefore("://")
    val payload = event.toString().toByteArray()
    val header = buildJsonObject {
        put("event_id", (event["event_id"] as? JsonPrimitive)?.content ?: "")
        put("dsn", "$scheme://public@$host/0")
    }
    val item = buildJsonObject { put("type", "event"); put("length", payload.size) }
    return (header.toString() + "\n" + item.toString() + "\n").toByteArray() + payload + "\n".toByteArray()
}

/** The frames of an event, for the tests. */
internal fun JsonObject.frames(): List<JsonObject> =
    ((this["exception"] as JsonObject)["values"] as JsonArray).flatMap { ((it as JsonObject)["stacktrace"] as JsonObject)["frames"] as JsonArray }.map { it as JsonObject }
