package com.example.movienight.tv.api

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.fail
import org.junit.Assert.assertTrue
import org.junit.Test

class ApiTest {
    private val server = "https://mn.example.com"

    /** The device token goes to the server's own API only. */
    @Test fun theTokenGoesOnlyToTheServersApi() {
        assertTrue(Api.ownsApi(server, "https://mn.example.com/api/v1/subtitles/12/file"))
        assertTrue(Api.ownsApi(server, "https://mn.example.com/api/v1/img/jf/abc?kind=Backdrop"))
        // The media host's stream, segments and subtitle files: their ticket is enough.
        assertFalse(Api.ownsApi(server, "https://media.example.org/play/t123/master.m3u8"))
        assertFalse(Api.ownsApi(server, "https://media.example.org/api/v1/anything"))
        // The server's pictures outside the API, and look-alike hosts.
        assertFalse(Api.ownsApi(server, "https://mn.example.com/img/w342/x.jpg"))
        assertFalse(Api.ownsApi(server, "https://mn.example.com.evil.net/api/v1/me"))
        assertFalse(Api.ownsApi(server, "https://mn.example.comapi/x"))
        assertFalse(Api.ownsApi(server, "http://mn.example.com/api/v1/me"))
        // No server yet: nothing is ours.
        assertFalse(Api.ownsApi("", "/api/v1/me"))
    }

    /** A broken or unexpected answer is an ApiError (shown), never a crash. */
    @Test fun unreadableAnswersAreApiErrors() {
        assertEquals(PairPoll("pending"), readJson<PairPoll>("""{"status":"pending","extra":1}"""))
        for (bad in listOf("<html>502 Bad Gateway</html>", "", "{\"status\":", "{\"code\":\"x\"}", "[1,2]")) {
            try {
                readJson<PairStart>(bad)
                fail("read: $bad")
            } catch (e: ApiError) {
                assertEquals(UNREADABLE, e.message)
            }
        }
    }

    /** The TV keeps its device id from the code sign-in (signed out by it on older servers). */
    @Test fun theCodeSignInsDeviceIdIsKept() {
        val p = readJson<PairPoll>("""{"status":"ok","token":"mn_app_x","user":"dan","device_id":42}""")
        assertEquals(42, p.deviceId)
        assertEquals(null, readJson<PairPoll>("""{"status":"waiting"}""").deviceId)
    }
}
