package com.example.movienight.tv.crash

import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class CrashEventTest {
    private fun boom(): Throwable = try {
        try {
            throw java.io.IOException("read https://media.example.org/play/abc/seg1.ts?ticket=secret123 failed")
        } catch (e: java.io.IOException) {
            throw IllegalStateException("player broke with Bearer mn_app_AbCdEf123_- inside", e)
        }
    } catch (e: IllegalStateException) { e }

    private val event = crashEvent(boom(), "0123456789abcdef0123456789abcdef", 1_800_000_000.5, "movienight-tv@2.1.1+1003", "14", "SHIELD Android TV")

    private fun values() = (event["exception"]!!.jsonObject["values"] as JsonArray).map { it as JsonObject }

    @Test fun theCauseComesFirstAndTheThrownExceptionLast() {
        val v = values()
        assertEquals(listOf("IOException", "IllegalStateException"), v.map { it["type"]!!.jsonPrimitive.content })
        assertEquals("java.lang", v[1]["module"]!!.jsonPrimitive.content)
        // Only the thrown one carries how it was caught.
        assertFalse(v[0].containsKey("mechanism"))
        assertEquals("false", v[1]["mechanism"]!!.jsonObject["handled"]!!.jsonPrimitive.content)
        assertEquals("fatal", event["level"]!!.jsonPrimitive.content)
        assertEquals("movienight-tv@2.1.1+1003", event["release"]!!.jsonPrimitive.content)
    }

    @Test fun noTokenOrQueryLeavesTheTv() {
        val text = event.toString()
        assertFalse(text, text.contains("mn_app_"))
        assertFalse(text, text.contains("secret123"))
        assertTrue(text.contains("Bearer [token]"))
        assertTrue(text.contains("https://media.example.org/play/abc/seg1.ts failed"))
        // No person and no device name in it.
        assertFalse(event.containsKey("user"))
        assertFalse(event["contexts"]!!.jsonObject["device"]!!.jsonObject.containsKey("name"))
    }

    @Test fun ourFramesAreMarkedAndTheStackRunsOldestFirst() {
        val frames = event.frames()
        assertTrue(frames.isNotEmpty())
        val ours = frames.filter { it["in_app"]!!.jsonPrimitive.content == "true" }
        assertTrue(ours.all { it["module"]!!.jsonPrimitive.content.startsWith("com.example.movienight") })
        // The thrown exception's last frame is where it was thrown (boom).
        val thrown = (values()[1]["stacktrace"]!!.jsonObject["frames"] as JsonArray).last().jsonObject
        assertTrue(thrown["function"]!!.jsonPrimitive.content.contains("boom"))
    }

    @Test fun theEnvelopeIsWhatTheRelayReads() {
        val lines = String(envelope(event, "https://mn.example.com")).split("\n")
        val header = Json.parseToJsonElement(lines[0]).jsonObject
        assertEquals("https://public@mn.example.com/0", (header["dsn"] as JsonPrimitive).content)
        assertEquals("0123456789abcdef0123456789abcdef", (header["event_id"] as JsonPrimitive).content)
        val item = Json.parseToJsonElement(lines[1]).jsonObject
        assertEquals("event", item["type"]!!.jsonPrimitive.content)
        assertEquals(lines[2].toByteArray().size, item["length"]!!.jsonPrimitive.content.toInt())
        assertEquals(event, Json.parseToJsonElement(lines[2]))
    }

    @Test fun scrubKeepsPlainWords() {
        assertEquals("Index 3 out of bounds for length 2", scrub("Index 3 out of bounds for length 2"))
        assertEquals("GET https://mn.example.com/api/v1/search", scrub("GET https://mn.example.com/api/v1/search?q=private+words"))
        assertEquals("[token] and [token]", scrub("mn_app_x1 and mn_kodi_y2"))
    }
}
