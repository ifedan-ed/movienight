package com.example.movienight.tv

import android.app.Application
import coil3.ImageLoader
import coil3.PlatformContext
import coil3.SingletonImageLoader
import coil3.network.okhttp.OkHttpNetworkFetcherFactory
import coil3.request.crossfade
import com.example.movienight.tv.api.Api
import com.example.movienight.tv.api.Session
import com.example.movienight.tv.crash.CrashReports
import com.example.movienight.tv.ui.NavStore

/**
 * The app's one session and API client, the saved screens, and Coil's image loader on the same
 * OkHttp connections. Pictures from the server's own image store need no
 * token; the few from /api/v1 (Jellyfin's pictures of an episode) get it.
 */
class MovieNightApp : Application(), SingletonImageLoader.Factory {
    lateinit var session: Session
        private set
    lateinit var api: Api
        private set
    /** The saved screens, for coming back where the app was left (ui/Saved.kt). */
    lateinit var navStore: NavStore
        private set

    override fun onCreate() {
        super.onCreate()
        session = Session(this)
        api = Api(session)
        navStore = NavStore(this)
        // Crashes are written down from the very start (sent on the next one).
        CrashReports.install(this, session)
    }

    override fun newImageLoader(context: PlatformContext): ImageLoader {
        // Pictures through the same client as every link the server gives:
        // the token only for the server's own API (Jellyfin's pictures of an episode).
        val client = api.linkHttp
        return ImageLoader.Builder(context)
            .components { add(OkHttpNetworkFetcherFactory(callFactory = { client })) }
            .crossfade(true)
            .build()
    }
}
