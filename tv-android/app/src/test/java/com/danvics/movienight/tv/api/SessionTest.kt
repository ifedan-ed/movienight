package com.example.movienight.tv.api

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Test

class SessionTest {
    @Test fun httpsAndBareAddressesAreUsed() {
        assertNull(Session.problem("movienight.example.com"))
        assertNull(Session.problem("  https://movienight.example.com/ "))
        assertNull(Session.problem("HTTPS://mn.example.com:8443"))
        assertEquals("https://movienight.example.com", Session.normalize("movienight.example.com/"))
        assertEquals("https://mn.example.com:8443", Session.normalize("https://mn.example.com:8443"))
    }

    /** Plain http would carry the sign-in and the device token readable. */
    @Test fun plainHttpIsRefusedWithAClearMessage() {
        assertEquals("Use the https:// address. Plain http:// would send your sign-in unprotected.", Session.problem("http://192.168.1.5:8080"))
        assertNotNull(Session.problem("HTTP://mn.example.com"))
        assertNotNull(Session.problem("ftp://mn.example.com"))
        assertNotNull(Session.problem("   "))
    }
}
