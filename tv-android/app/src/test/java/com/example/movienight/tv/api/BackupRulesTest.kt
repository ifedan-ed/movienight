package com.example.movienight.tv.api

import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.File
import javax.xml.parsers.DocumentBuilderFactory

/** The device token's file never leaves the TV (backup or device transfer). */
class BackupRulesTest {
    private fun excluded(file: String, section: String?): Set<String> {
        val doc = DocumentBuilderFactory.newInstance().newDocumentBuilder().parse(File("src/main/res/xml/$file"))
        val root = if (section == null) doc.documentElement else doc.getElementsByTagName(section).item(0) as org.w3c.dom.Element
        val ex = root.getElementsByTagName("exclude")
        return (0 until ex.length).map { ex.item(it) as org.w3c.dom.Element }
            .filter { it.getAttribute("domain") == "sharedpref" }.map { it.getAttribute("path") }.toSet()
    }

    @Test fun theSignInIsExcludedEverywhere() {
        for (s in listOf("cloud-backup", "device-transfer")) {
            assertTrue(s, excluded("data_extraction_rules.xml", s).containsAll(setOf("session.xml", "nav.xml")))
        }
        assertTrue(excluded("backup_rules.xml", null).containsAll(setOf("session.xml", "nav.xml")))
        val manifest = File("src/main/AndroidManifest.xml").readText()
        assertTrue(manifest.contains("android:dataExtractionRules=\"@xml/data_extraction_rules\""))
        assertTrue(manifest.contains("android:allowBackup=\"false\""))
    }
}
