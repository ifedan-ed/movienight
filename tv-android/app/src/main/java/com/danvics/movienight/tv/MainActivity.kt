package com.example.movienight.tv

import android.content.Intent
import android.net.Uri
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.compose.runtime.mutableStateOf
import com.example.movienight.tv.ui.App
import com.example.movienight.tv.ui.Link
import com.example.movienight.tv.ui.MovieNightTheme

/**
 * The one activity. Links (movienight://...) open a title or a place in the
 * app; test builds (E2E) also take movienight://e2e-signin?token=&server=,
 * which the walkthroughs sign in with, and movienight://e2e-crash, a crash
 * on purpose (the crash report walk). Every other build ignores both.
 */
class MainActivity : ComponentActivity() {
    private val link = mutableStateOf<Link?>(null)

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        handle(intent)
        val app = application as MovieNightApp
        setContent { MovieNightTheme { App(app.session, app.api, app.navStore, link) } }
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        handle(intent)
    }

    private fun handle(intent: Intent?) {
        val uri: Uri = intent?.data ?: return
        if (uri.scheme != "movienight") return
        val app = application as MovieNightApp
        val parts = listOfNotNull(uri.host) + uri.pathSegments
        if (parts.firstOrNull() == "e2e-crash") {
            // Test builds: a crash on purpose, for the walk that checks a
            // crash report reaches the collector. Other builds ignore it.
            if (BuildConfig.E2E) Handler(Looper.getMainLooper()).post { throw IllegalStateException("Test crash from the TV walk (e2e build)") }
            return
        }
        if (parts.firstOrNull() == "e2e-signin") {
            val token = uri.getQueryParameter("token")
            val server = uri.getQueryParameter("server")
            if (BuildConfig.E2E && token != null && server != null) app.session.signIn(server, token, "test")
            return
        }
        link.value = Link.parse(parts)
    }
}
