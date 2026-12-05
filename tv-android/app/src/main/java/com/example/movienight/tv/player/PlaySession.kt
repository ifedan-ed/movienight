package com.example.movienight.tv.player

import com.example.movienight.tv.attempt
import android.content.Context
import android.util.Log
import androidx.annotation.OptIn
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.media3.common.AudioAttributes
import androidx.media3.common.C
import androidx.media3.common.Format
import androidx.media3.common.MediaItem
import androidx.media3.common.MimeTypes
import androidx.media3.common.PlaybackException
import androidx.media3.common.Player
import androidx.media3.common.TrackSelectionOverride
import androidx.media3.common.Tracks
import androidx.media3.common.text.Cue
import androidx.media3.common.util.UnstableApi
import androidx.media3.datasource.okhttp.OkHttpDataSource
import androidx.media3.exoplayer.DefaultRenderersFactory
import androidx.media3.exoplayer.ExoPlayer
import androidx.media3.exoplayer.hls.HlsMediaSource
import androidx.media3.exoplayer.source.MediaSource
import androidx.media3.exoplayer.source.ProgressiveMediaSource
import androidx.media3.session.MediaSession
import com.example.movienight.tv.BuildConfig
import com.example.movienight.tv.api.Api
import com.example.movienight.tv.api.ApiError
import com.example.movienight.tv.api.Episode
import com.example.movienight.tv.api.Ok
import com.example.movienight.tv.api.OnlineSubtitle
import com.example.movienight.tv.api.SeasonOut
import com.example.movienight.tv.api.SubtitleAddIn
import com.example.movienight.tv.api.SubtitleChoiceIn
import com.example.movienight.tv.api.SubtitleDelayIn
import com.example.movienight.tv.api.SubtitleLanguages
import com.example.movienight.tv.api.SubtitleResult
import com.example.movienight.tv.api.SubtitleSearchOut
import com.example.movienight.tv.api.TitleInfo
import com.example.movienight.tv.api.WatchIn
import com.example.movienight.tv.api.WatchNext
import com.example.movienight.tv.api.WatchOut
import com.example.movienight.tv.api.WatchReportIn
import com.example.movienight.tv.api.WatchReportOut
import com.example.movienight.tv.api.await
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import okhttp3.ConnectionPool
import okhttp3.Protocol
import okhttp3.Request
import kotlin.math.roundToLong

enum class Phase { Starting, Playing, Failed }

/** A subtitle chosen in the player: one of the file's (by the server's
 * index) or one added online (by its id). */
sealed interface SubChoice {
    data class Track(val index: Int) : SubChoice
    data class Online(val id: Int) : SubChoice
}

/** Between progress reports while playing, as the website and the phone send them. */
private const val REPORT_EVERY_MS = 10_000L

/** How often the subtitle lines are checked against the position: under
 * two frames at 24 fps, so a line appears with its word. */
private const val CUE_TICK_MS = 40L

/** After the last delay press, how long before the delay is saved. */
private const val DELAY_SAVE_AFTER_MS = 600L

/** The subtitle delay's step and its limit either way, in seconds. */
const val DELAY_STEP = 0.1
private const val DELAY_LIMIT = 60.0

/**
 * Opening paused: how long the stream may go without a frame drawn before it
 * pauses anyway. The first frame drawn is the saved second's, decoded from
 * the keyframe before it (up to about ten seconds of picture decoded and
 * dropped first: three seconds on the emulator's software decoder), so the
 * fallback leaves room for a slow decoder; it is for a surface that never
 * comes.
 */
private const val PRIME_FALLBACK_MS = 15_000L
private const val PRIME_VOLUME = 0.01f

/** The playback speeds the player offers. */
val SPEEDS = listOf(0.75f, 1f, 1.25f, 1.5f, 2f)

/**
 * One play of a title or episode: the watch API on one side, Media3 on the
 * other, and the state the screen draws (Compose state).
 *
 * The stream is what POST /watch gives, the same path the website's and the
 * phone's players use: the media service's file as it is (MP4, WebM or MKV)
 * when this TV plays everything in it (Caps), or HLS. HLS from the media
 * service is read on the file's own clock (FileClockHlsExtractorFactory),
 * so the position is the file's time wherever playback started. A file
 * that turns out not to seek (no index) is swapped for HLS from the same
 * second ([checkSeekable]).
 *
 * Text subtitles are drawn by the player itself ([SubtitleTrack]): the file
 * is fetched and parsed once, and the lines on screen are chosen from the
 * player's position every [CUE_TICK_MS], with the delay. A picture subtitle
 * in an HLS stream is burnt in by the server (a fresh stream from the same
 * second), as is another audio track of an HLS stream (HLS carries one).
 * In a file played as it is, another audio track is picked here, unless
 * this TV can't play it ([playsHere]): then the server sends HLS with it.
 *
 * Subtitles found online (Download subtitles, as on the website): the
 * search, adding one (it shows at once, the film plays on), removing one,
 * and each stored one's delay, saved on the server for every device. The
 * file's own tracks keep one delay per title on this TV. A pick in the
 * menu is remembered by the server for the title's next play.
 *
 * Reports (POST /watch/report): start once the picture moves, progress
 * every 10 s, pause, and stop when the player closes or the film ends; the
 * server records the watch at the end rule and keeps the resume point.
 *
 * Leaving the app (the Home button) pauses ([leave]; the pause report keeps
 * the server's resume point) and [mark] says where it was; coming back
 * ([comeBack]) shows that frame, paused. After Android has ended the
 * process, the screen makes a new session with [resume] (that second, the
 * same audio, subtitle and speed) and [startPaused].
 */
@OptIn(UnstableApi::class)
class PlaySession(
    private val context: Context,
    private val api: Api,
    private val media: String,
    private val tmdbId: Int,
    private val season: Int?,
    private val episode: Int?,
    private val fromStart: Boolean,
    private val resume: Resume? = null,
    private val startPaused: Boolean = false,
    /** The audio language the episode before was playing in (Up next, Next). */
    private val carry: Carry? = null,
    private val onNext: (season: Int, episode: Int, carry: Carry) -> Unit,
) {
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main)
    /** What this TV plays (Caps); [withoutFiles] for the rest of a play
     * whose file can't seek. */
    private var caps = Caps.of(context)
    private val prefs = context.getSharedPreferences("player", Context.MODE_PRIVATE)
    private val base = "/api/v1/title/$media/$tmdbId"
    // The stream's own client: its links carry a ticket; the device token
    // goes only to the server's API (Api.linkHttp), never the media host.
    private val dataSource = OkHttpDataSource.Factory(api.linkHttp)
    // A file played as it is gets a connection of its own, over HTTP/1.1.
    // Media3 reads it as one long response and stops reading whenever its
    // buffer is full; on a shared HTTP/2 connection the unread picture then
    // fills the connection's flow-control window and every other request
    // on it (a subtitle file, say) waits behind it, so subtitles never came
    // during a direct MKV play. HLS reads each segment to its end, so it
    // keeps the shared client.
    private val fileSource = OkHttpDataSource.Factory(
        api.linkHttp.newBuilder().protocols(listOf(Protocol.HTTP_1_1)).connectionPool(ConnectionPool()).build(),
    )

    val player: ExoPlayer = ExoPlayer.Builder(context)
        // Media3's own decoders as a fallback where the TV has none.
        .setRenderersFactory(DefaultRenderersFactory(context).setEnableDecoderFallback(true))
        // Movies: the TV's audio focus and the "pause when headphones go" rule.
        .setAudioAttributes(AudioAttributes.Builder().setUsage(C.USAGE_MEDIA).setContentType(C.AUDIO_CONTENT_TYPE_MOVIE).build(), true)
        .setHandleAudioBecomingNoisy(true)
        .setSeekBackIncrementMs(10_000)
        .setSeekForwardIncrementMs(10_000)
        .build()
        .apply {
            // Subtitles are drawn by the player itself; Media3 decodes none.
            trackSelectionParameters = trackSelectionParameters.buildUpon().setTrackTypeDisabled(C.TRACK_TYPE_TEXT, true).build()
        }

    // The TV's own media session: the remote's media keys, the system's
    // "now playing", Google Assistant's "pause". Made in start(), after the
    // player before this one (the previous episode) has let go of its own.
    private var session: MediaSession? = null

    var phase by mutableStateOf(Phase.Starting); private set
    var error by mutableStateOf<String?>(null); private set
    var watch by mutableStateOf<WatchOut?>(null); private set
    var paused by mutableStateOf(false); private set
    var buffering by mutableStateOf(true); private set
    var ended by mutableStateOf(false); private set
    var position by mutableLongStateOf(0L); private set
    var duration by mutableLongStateOf(0L); private set
    var subtitle by mutableStateOf<SubChoice?>(null); private set
    var audio by mutableStateOf<Int?>(null); private set
    var speed by mutableStateOf(1f); private set
    /** The subtitle delay in seconds (positive shows lines later). */
    var delayS by mutableStateOf(0.0); private set
    /** Subtitles found online for this file, the household's. */
    var online by mutableStateOf<List<OnlineSubtitle>>(emptyList()); private set
    /** What is playing, as Media3 decodes it (the badges and the info screen). */
    var videoFormat by mutableStateOf<Format?>(null); private set
    var audioFormat by mutableStateOf<Format?>(null); private set
    /** The title page's plot, cast and poster, and the episode's own still and plot. */
    var info by mutableStateOf<TitleInfo?>(null); private set
    var episodeInfo by mutableStateOf<Episode?>(null); private set
    /** A short word over the picture ("English · OpenSubtitles"); the screen clears it. */
    var notice by mutableStateOf<Pair<String, Long>?>(null); private set
    /** Test builds: the subtitle text on screen, for the walkthrough's check. */
    var cueText by mutableStateOf(""); private set

    // Download subtitles.
    var languages by mutableStateOf<SubtitleLanguages?>(null); private set
    var language by mutableStateOf("en"); private set
    var machine by mutableStateOf(false); private set
    var found by mutableStateOf<SubtitleSearchOut?>(null); private set
    var searching by mutableStateOf(false); private set
    var picking by mutableStateOf(false); private set

    /** Where the screen's subtitle view takes the lines (set by the screen). */
    var cueSink: ((List<Cue>) -> Unit)? = null

    private var lines: SubtitleTrack? = null
    private var linesJob: Job? = null
    private var lastCues: List<Cue> = emptyList()
    private var delaySave: Job? = null
    private var pendingDelay: Pair<Int, Double>? = null
    /** Which reports go out (Reports.kt). */
    private val reports = Reports()
    /** Whether a failed stream gets a fresh one (Retry.kt). */
    private val retry = RetryBudget()
    private var ticker: Job? = null
    private var cueTicker: Job? = null
    /** The app left the screen while this played ([leave]). */
    private var left = false
    /**
     * Opening paused (coming back after the process ended): Media3 draws no
     * frame for a stream prepared paused, nor after a seek before it has
     * played, so the stream plays (nearly silent: at volume 0 Media3 never
     * started it on the TV) until its first frame is on screen and pauses
     * there (onRenderedFirstFrame), at the saved second: the media service
     * starts a resume's run where it begins. No report goes out for it.
     * Until then the screen says Loading, not Paused: the picture isn't up yet.
     */
    var priming by mutableStateOf(false); private set
    /** Where a paused load opens (for the log). */
    private var primeAt = 0L
    /** Where the stream now playing was asked to start: a file that can't
     * seek ignored it, and its HLS replacement starts there instead. */
    private var loadAt = 0L
    /** The stream now playing has been checked for seeking ([checkSeekable]). */
    private var seekChecked = false

    private val listener = object : Player.Listener {
        // Opening paused: the first frame is on screen, at the second asked
        // for (the media service starts a resume's run there): pause on it.
        override fun onRenderedFirstFrame() { if (priming) endPriming("first frame drawn") }
        override fun onIsPlayingChanged(isPlaying: Boolean) {
            if (priming) Log.i("mn-restore", "opening paused: playing=$isPlaying at ${player.currentPosition} ms, state ${player.playbackState}, suppressed ${player.playbackSuppressionReason}")
            if (priming) return
            paused = !isPlaying && player.playbackState != Player.STATE_BUFFERING && !player.playWhenReady
            if (isPlaying && reports.playing()) send("start")
        }
        override fun onPlayWhenReadyChanged(playWhenReady: Boolean, reason: Int) {
            if (priming) return
            paused = !playWhenReady
            if (!playWhenReady && !ended) report("pause")
        }
        override fun onPlaybackStateChanged(state: Int) {
            if (priming) Log.i("mn-restore", "opening paused: state $state at ${player.currentPosition} ms")
            buffering = state == Player.STATE_BUFFERING
            if (state == Player.STATE_READY) {
                duration = player.duration.coerceAtLeast(0)
                checkSeekable()
            }

            if (state == Player.STATE_ENDED) {
                ended = true
                stop()
                // The end with Up next showing: the next episode at once.
                if (upNext != null) goNext()
            }
        }
        override fun onTracksChanged(tracks: Tracks) {
            videoFormat = selected(tracks, C.TRACK_TYPE_VIDEO)
            audioFormat = selected(tracks, C.TRACK_TYPE_AUDIO)
            applyAudio(tracks)
        }
        override fun onPlayerError(e: PlaybackException) {
            // An expired ticket or a dropped connection gets one fresh stream
            // from the same second; a second failure is shown.
            if (watch != null && retry.failed()) restart(audio = null, burn = watch?.burntSubtitle) else fail("The stream stopped")
        }
    }

    fun start() {
        session = MediaSession.Builder(context, player).setId("movienight-${System.nanoTime()}").build()
        player.addListener(listener)
        val r = resume
        scope.launch {
            // Coming back into an HLS play: the same audio track and burnt-in
            // subtitle are asked for again (a file's tracks are picked here).
            val ask = if (r != null && r.hls) WatchIn(caps, season, episode, audio = r.audio, burnSubtitle = r.burn) else WatchIn(caps, season, episode)
            val w = try {
                api.post<WatchOut, WatchIn>("$base/watch", ask)
            } catch (e: ApiError) { fail(e.message ?: "This can't play"); return@launch }
            watch = w
            online = w.onlineSubtitles
            audio = r?.audio ?: w.audioIndex
            // Coming back: the second it left. Otherwise resume where the
            // last play stopped unless Start over was chosen (a session put
            // back without its second uses the server's, Start over or not).
            val worth = w.resumeS >= 30 && (w.durationS <= 0 || w.resumeS < w.durationS * 0.95)
            val at = when {
                r != null -> r.positionMs
                worth && (!fromStart || startPaused) -> (w.resumeS * 1000).toLong()
                else -> 0L
            }
            load(w, at, play = !startPaused)
            phase = Phase.Playing
            if (r != null && r.speed != 1f) chooseSpeed(r.speed)
            // The next episode in the language the one before was playing in.
            if (r == null) sameLanguageAudio(w.audio, carry?.audioLanguage)?.let { if (it != w.audioIndex) chooseAudio(it) }
            useSubtitle(when {
                r?.subtitle != null -> subChoiceOf(r.subtitle)
                w.subtitleOnlineId != null -> SubChoice.Online(w.subtitleOnlineId)
                w.subtitleIndex != null -> SubChoice.Track(w.subtitleIndex)
                else -> null
            })
        }
        // The title page's plot and cast for the pause and info screens, and
        // an episode's own name, still and plot. Neither holds up the film.
        scope.launch { info = attempt { api.get<TitleInfo>(base) }.getOrNull() }
        if (media == "tv" && season != null && episode != null) {
            scope.launch {
                episodeInfo = attempt { api.get<SeasonOut>("$base/season/$season") }.getOrNull()?.episodes?.firstOrNull { it.number == episode }
            }
        }
        ticker = scope.launch {
            var lastReport = 0L
            while (isActive) {
                position = player.currentPosition.coerceAtLeast(0)
                if (player.duration > 0) duration = player.duration
                val now = System.currentTimeMillis()
                if (player.isPlaying && now - lastReport >= REPORT_EVERY_MS) { lastReport = now; report("progress") }
                // Playing well again: a later failure gets a fresh stream again.
                if (player.isPlaying) retry.played(500)
                checkUpNext()
                delay(500)
            }
        }
        // The subtitle lines follow the player's position at every moment:
        // playing, paused, seeking or restarting from the same second.
        cueTicker = scope.launch {
            while (isActive) {
                showCues()
                delay(CUE_TICK_MS)
            }
        }
    }

    private fun showCues() {
        val l = lines
        val now = if (l == null) emptyList() else l.at(player.currentPosition * 1000, (delayS * 1_000_000).roundToLong())
        if (now == lastCues) return
        lastCues = now
        cueSink?.invoke(now)
        if (BuildConfig.E2E) {
            cueText = now.joinToString(" ") { it.text?.toString().orEmpty() }.replace('\n', ' ').trim()
            Log.i("mn-sync", "cue at %.3f s (delay %.1f s): %s".format(player.currentPosition / 1000.0, delayS, cueText.ifEmpty { "-" }))
        }
    }

    /** The stream: HLS from the media service on the file's own clock
     * (HlsTimeline.kt), Jellyfin's HLS as Media3 reads it, or the file. */
    private fun source(w: WatchOut): MediaSource {
        val uri = api.absolute(w.url)
        return if (w.mode == "hls") {
            val f = HlsMediaSource.Factory(dataSource)
            if (w.source != "jellyfin") f.setExtractorFactory(FileClockHlsExtractorFactory(BuildConfig.E2E))
            f.createMediaSource(MediaItem.Builder().setUri(uri).setMimeType(MimeTypes.APPLICATION_M3U8).build())
        } else {
            ProgressiveMediaSource.Factory(fileSource).createMediaSource(MediaItem.fromUri(uri))
        }
    }

    /** Plays [w] from [atMs]; paused there (its frame shown) unless [play]. */
    private fun load(w: WatchOut, atMs: Long, play: Boolean = true) {
        reports.again()
        ended = false
        loadAt = atMs
        seekChecked = false
        // How the stream comes (the walk's log shows an MKV played as the
        // file); the address's last part only, never its ticket.
        Log.i("mn-play", "${w.mode} ${w.url.substringBefore('?').substringAfterLast('/')} from $atMs ms")
        player.setMediaSource(source(w), atMs)
        player.prepare()
        priming = !play
        primeAt = atMs
        // A fallback: no frame on screen within PRIME_FALLBACK_MS (a surface
        // that never came): pause anyway. Counted from the load, since a
        // stream decoding up to its first frame may not report playing yet.
        if (!play) scope.launch {
            delay(PRIME_FALLBACK_MS)
            if (priming && primeAt == atMs) endPriming("no frame drawn")
        }
        // Nearly silent rather than 0: Media3 may treat a muted player
        // differently (audio focus), and it must really play.
        player.volume = if (play) 1f else PRIME_VOLUME
        player.playWhenReady = true
        paused = !play
    }

    private fun selected(tracks: Tracks, type: Int): Format? {
        for (g in tracks.groups) {
            if (g.type != type || !g.isSelected) continue
            for (i in 0 until g.length) if (g.isTrackSelected(i)) return g.getTrackFormat(i)
        }
        return null
    }

    /**
     * A file played as it is that can't seek: Media3 found no index (cues)
     * in it, which a few MKV and WebM files lack. Seeking, resuming and
     * coming back would all start from the beginning, so the play goes on
     * as HLS (which seeks by the file's own clock) from the second it was
     * asked to start at, and stays HLS until the player closes. Once per
     * stream, on its first ready state, when Media3 has read the file's head.
     */
    private fun checkSeekable() {
        val w = watch ?: return
        if (seekChecked || w.mode == "hls") return
        seekChecked = true
        if (player.isCurrentMediaItemSeekable) return
        Log.i("mn-play", "the file can't seek: HLS from ${loadAt} ms instead")
        caps = caps.withoutFiles()
        // Opening paused stays paused; the new stream primes itself again.
        restart(audio = audio, burn = null, from = loadAt, play = if (priming) false else null)
    }

    /** The file itself (not HLS): its audio tracks in the file's order, as the server lists them. */
    private fun applyAudio(tracks: Tracks) {
        val w = watch ?: return
        if (w.mode == "hls" || w.audio.size <= 1) return
        val i = w.audio.indexOfFirst { it.index == audio }
        val groups = tracks.groups.filter { it.type == C.TRACK_TYPE_AUDIO }
        val g = groups.getOrNull(i) ?: return
        val next = player.trackSelectionParameters.buildUpon().setOverrideForType(TrackSelectionOverride(g.mediaTrackGroup, 0)).build()
        if (next != player.trackSelectionParameters) player.trackSelectionParameters = next
    }

    // ---------------------------------------------------------- subtitles

    /** The subtitle picked in the menu: shown, and remembered by the
     * server for the title's next play (sent alongside, not waited for). */
    fun chooseSubtitle(choice: SubChoice?) {
        useSubtitle(choice)
        remember(choice)
    }

    /** Shows a subtitle: a text one is fetched and drawn here; a picture one
     * the stream can't carry is burnt in by the server. */
    private fun useSubtitle(choice: SubChoice?) {
        val w = watch ?: return
        subtitle = choice
        delayS = when (choice) {
            is SubChoice.Online -> online.firstOrNull { it.id == choice.id }?.delayS ?: 0.0
            else -> prefs.getFloat(delayKey(), 0f).toDouble()
        }
        val track = (choice as? SubChoice.Track)?.let { c -> w.subtitles.firstOrNull { it.index == c.index } }
        when {
            track != null && track.url == null -> { clearLines(); if (w.burntSubtitle != track.index) restart(audio = null, burn = track.index) }
            // Leaving a burnt-in one: a clean stream first (a file track is
            // read from the new stream, whose address it carries).
            w.burntSubtitle != null -> { restart(audio = null, burn = null); if (choice is SubChoice.Track) clearLines() else fetchLines(choice) }
            else -> fetchLines(choice)
        }
    }

    private fun fetchLines(choice: SubChoice?) {
        val w = watch ?: return
        val (url, kind) = when (choice) {
            null -> null to null
            is SubChoice.Track -> w.subtitles.firstOrNull { it.index == choice.index }?.let { it.url to it.kind } ?: (null to null)
            is SubChoice.Online -> online.firstOrNull { it.id == choice.id }?.let { it.url to it.kind } ?: (null to null)
        }
        clearLines()
        if (url == null) return
        linesJob = scope.launch {
            try {
                val bytes = withContext(Dispatchers.IO) {
                    val req = Request.Builder().url(api.absolute(url)).header("X-Requested-With", "movienight").build()
                    api.linkHttp.newCall(req).await().use { r ->
                        if (!r.isSuccessful) throw ApiError(r.code, "Subtitles didn't load (${r.code})")
                        // At most SUBTITLE_MAX_BYTES: anything bigger isn't a subtitle file.
                        val body = r.body ?: return@use ByteArray(0)
                        if (body.contentLength() > SUBTITLE_MAX_BYTES) throw ApiError(0, "Subtitles didn't load")
                        body.byteStream().use { readAtMost(it, SUBTITLE_MAX_BYTES) } ?: throw ApiError(0, "Subtitles didn't load")
                    }
                }
                val parsed = withContext(Dispatchers.Default) { SubtitleTrack.parse(bytes, kind, url) }
                if (subtitle == choice) lines = parsed
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                say((e as? ApiError)?.message ?: "Subtitles didn't load")
            }
        }
    }

    private fun clearLines() {
        linesJob?.cancel()
        lines = null
    }

    private fun remember(choice: SubChoice?) {
        val w = watch ?: return
        val body = when (choice) {
            null -> SubtitleChoiceIn(w.ticket, "")
            is SubChoice.Track -> w.subtitles.firstOrNull { it.index == choice.index }.let { t ->
                SubtitleChoiceIn(w.ticket, choice.index.toString(), t?.language.orEmpty(), t?.forced == true, t?.hearingImpaired == true)
            }
            is SubChoice.Online -> online.firstOrNull { it.id == choice.id }.let { t ->
                SubtitleChoiceIn(w.ticket, "o${choice.id}", t?.language.orEmpty(), false, t?.hearingImpaired == true)
            }
        }
        scope.launch { attempt { api.put<Ok, SubtitleChoiceIn>("$base/subtitle-choice", body) }.onFailure { say(it.message ?: "Not saved") } }
    }

    /** Moves the subtitles by `by` seconds (positive: later). A stored online
     * subtitle's delay is saved on the server for every device once the
     * presses stop; the file's own tracks keep one per title on this TV. */
    fun shiftDelay(by: Double) {
        val d = ((delayS + by) * 10).roundToLong() / 10.0
        delayS = d.coerceIn(-DELAY_LIMIT, DELAY_LIMIT)
        when (val c = subtitle) {
            is SubChoice.Online -> {
                online = online.map { if (it.id == c.id) it.copy(delayS = delayS) else it }
                delaySave?.cancel()
                pendingDelay = c.id to delayS
                delaySave = scope.launch {
                    delay(DELAY_SAVE_AFTER_MS)
                    saveDelay()
                }
            }
            else -> prefs.edit().apply { if (delayS == 0.0) remove(delayKey()) else putFloat(delayKey(), delayS.toFloat()) }.apply()
        }
        showCues()
    }

    /** Sends the delay waiting to be saved, if any. */
    private suspend fun saveDelay() {
        val (id, value) = pendingDelay ?: return
        pendingDelay = null
        attempt { api.put<Ok, SubtitleDelayIn>("/api/v1/subtitles/$id/delay", SubtitleDelayIn(value)) }.onFailure { say(it.message ?: "Not saved") }
    }

    private fun delayKey() = "subdelay:$media:$tmdbId"

    /** Opens Download subtitles: the languages once, then a search at once. */
    fun openSearch() {
        if (found != null || searching) return
        scope.launch {
            if (languages == null) {
                try {
                    val l = api.get<SubtitleLanguages>("/api/v1/subtitles/languages")
                    languages = l
                    language = l.default
                } catch (e: ApiError) {
                    found = SubtitleSearchOut(notes = listOf(e.message ?: "Search isn't available"))
                    return@launch
                }
            }
            search()
        }
    }

    fun chooseLanguage(code: String) { language = code; machine = false; search() }

    /** Machine-translated results, only when asked for (as on the website). */
    fun showMachine() { machine = true; search() }

    private fun search() {
        val w = watch ?: return
        searching = true
        found = null
        scope.launch {
            found = try {
                api.get<SubtitleSearchOut>("$base/subtitles/search?ticket=${Api.enc(w.ticket)}&language=${Api.enc(language)}" + if (machine) "&machine=true" else "")
            } catch (e: ApiError) {
                SubtitleSearchOut(notes = listOf(e.message ?: "The search failed"))
            }
            searching = false
        }
    }

    /** Downloads a result, keeps it as a track of this file and shows it;
     * the film plays on. `done` closes the menu once it shows. */
    fun pick(r: SubtitleResult, done: () -> Unit) {
        val w = watch ?: return
        if (picking) return
        picking = true
        scope.launch {
            try {
                val t = api.post<OnlineSubtitle, SubtitleAddIn>("$base/subtitles", SubtitleAddIn(w.ticket, r.source, r.id))
                online = online.filter { it.id != t.id } + t
                picking = false
                chooseSubtitle(SubChoice.Online(t.id))
                say(t.label)
                done()
            } catch (e: ApiError) {
                picking = false
                say(e.message ?: "It didn't download")
            }
        }
    }

    /** Removes a stored online subtitle for everyone (its adder or an admin). */
    fun remove(t: OnlineSubtitle) {
        scope.launch {
            try {
                api.delete("/api/v1/subtitles/${t.id}")
            } catch (e: ApiError) { say(e.message ?: "Not removed"); return@launch }
            online = online.filter { it.id != t.id }
            if (subtitle == SubChoice.Online(t.id)) chooseSubtitle(null)
            say("Removed")
        }
    }

    fun say(text: String) { notice = text to System.currentTimeMillis() }
    fun clearNotice() { notice = null }

    // ------------------------------------------------------- the rest

    /**
     * Another audio track. In a file played as it is, the switch is made
     * here when this TV plays the track ([playsHere]); otherwise, and always
     * in HLS (which carries one track), the server sends a fresh stream with
     * it from the same second, converting it if it must. Back on a track the
     * TV plays, that stream may be the file itself again.
     */
    fun chooseAudio(index: Int) {
        val w = watch ?: return
        if (index == audio) return
        audio = index
        val track = w.audio.firstOrNull { it.index == index }
        if (w.mode != "hls" && track != null && playsHere(track, caps)) applyAudio(player.currentTracks)
        else restart(audio = index, burn = w.burntSubtitle)
    }

    fun chooseSpeed(x: Float) { speed = x; player.setPlaybackSpeed(x) }

    /** A fresh stream of the same play from the same second (another audio
     * track or burnt-in subtitle for HLS, or after a failure). [audio] null
     * keeps the track chosen when the new stream is HLS for sure (the old
     * one was, or a picture subtitle is burnt in); a file played as it is
     * again asks for none and its track is picked here ([applyAudio]). */
    private fun restart(audio: Int?, burn: Int?, from: Long? = null, play: Boolean? = null) {
        val w = watch ?: return
        val at = from ?: player.currentPosition
        // Paused stays paused (a stream refreshed after coming back).
        val playing = play ?: player.playWhenReady
        stop()
        scope.launch {
            try {
                val fresh = api.post<WatchOut, WatchIn>("$base/watch",
                    WatchIn(caps, season, episode, audio = audio ?: this@PlaySession.audio.takeIf { w.mode == "hls" || burn != null }, burnSubtitle = burn, replace = w.ticket))
                watch = fresh
                online = fresh.onlineSubtitles
                load(fresh, at, play = playing)
                // A file track's address carries the ticket: read it from the new stream.
                if (subtitle is SubChoice.Track && fresh.burntSubtitle == null) fetchLines(subtitle)
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                // The old stream is already stopped: any failure here is shown
                // (an expired link, the server unreachable), never a silent black screen.
                fail((e as? ApiError)?.message ?: "The stream stopped")
            }
        }
    }

    fun toggle() {
        if (ended) { replay(); return }
        // Play pressed before the paused frame came up: it just plays on, with sound.
        if (priming) { priming = false; player.volume = 1f; paused = false; if (reports.playing()) send("start"); return }
        if (player.playWhenReady) player.pause() else player.play()
        viewerPaused = !player.playWhenReady
    }

    /**
     * Play/pause after the end: the film again from the start, reported as
     * a new play (start, progress, stop), as the first one was. The end's
     * stop ended an HLS stream's conversion on the server, so HLS gets a
     * fresh stream; a file plays on from its first second.
     */
    private fun replay() {
        val w = watch ?: return
        ended = false
        reports.again()
        if (w.mode == "hls") restart(audio = null, burn = w.burntSubtitle, from = 0L, play = true)
        else { player.seekTo(0); player.play() }
    }

    fun jump(seconds: Int) = seekTo(player.currentPosition + seconds * 1000L)

    fun seekTo(ms: Long) {
        // Back from the end: a new play, reported from its own start.
        if (ended && ms < player.currentPosition) reports.again()
        if (ms < player.currentPosition) ended = false
        val to = ms.coerceIn(0, if (player.duration > 0) player.duration else Long.MAX_VALUE)
        player.seekTo(to)
        position = to
    }

    /** The app leaves the screen: pause here (the pause report keeps the
     * server's resume point). The process may end after this. */
    fun leave() {
        left = true
        if (priming) { priming = false; player.volume = 1f }
        if (player.playWhenReady && !ended) player.pause()
        viewerPaused = true
    }

    /** Back on screen after [leave]: the video has a new surface, so the
     * paused frame is drawn again (a seek to the same spot), and a stream
     * that expired meanwhile gets a fresh one again. True when it had left. */
    fun comeBack(): Boolean {
        if (!left) return false
        left = false
        retry.reset()
        if (phase == Phase.Playing && !ended) player.seekTo(player.currentPosition)
        return true
    }

    /** Where this play is, for coming back to it; null before it has a stream. */
    fun mark(): Resume? {
        val w = watch ?: return null
        if (phase != Phase.Playing) return null
        return Resume(
            positionMs = player.currentPosition.coerceAtLeast(0), audio = audio, subtitle = subtitle.code(),
            burn = w.burntSubtitle, speed = speed, hls = w.mode == "hls", ended = ended,
        )
    }

    /** Opening paused is done: paused on the frame now on screen, sound back. */
    private fun endPriming(why: String) {
        if (!priming) return
        priming = false
        player.pause()
        player.volume = 1f
        Log.i("mn-restore", "opened paused at ${player.currentPosition} ms (saved $primeAt ms): $why")
    }

    /** The next episode, with the audio language that was playing (the
     * server keeps the subtitle choice for the show). Leaving now sends
     * the stop report, which records this episode as watched at the
     * credits or near the end. */
    fun goNext() {
        val n = watch?.next ?: return
        upNextJob?.cancel()
        Log.i("mn-upnext", "next: S${n.season}E${n.episode}")
        val lang = watch?.audio?.firstOrNull { it.index == audio }?.language
        onNext(n.season, n.episode, Carry(lang))
    }

    // ------------------------------------------------------- Up next

    /** The next episode's card (at the credits, or 30 s before the end); null while not shown. */
    var upNext by mutableStateOf<WatchNext?>(null); private set
    /** Seconds before the next episode plays by itself. */
    var upNextLeft by mutableIntStateOf(UP_NEXT_COUNTDOWN_S); private set
    /** The next episode's still for the card. */
    var upNextStill by mutableStateOf<String?>(null); private set
    private var upNextDismissed = false
    /** The viewer paused (play/pause, leaving the app): holds the Up next countdown. */
    private var viewerPaused = false
    private var upNextJob: Job? = null

    /** Shows the card once the position reaches the credits (or 30 s
     * before the end) while playing; hides it again after a seek back. */
    private fun checkUpNext() {
        val w = watch ?: return
        val at = upNextAtMs(duration, w.segments, w.next != null) ?: return
        val past = player.currentPosition >= at
        if (!past) { if (upNext != null) { upNext = null; upNextJob?.cancel() }; return }
        if (upNext != null || upNextDismissed || !player.isPlaying) return
        val n = w.next ?: return
        upNext = n
        upNextLeft = UP_NEXT_COUNTDOWN_S
        if (upNextStill == null) scope.launch {
            upNextStill = attempt { api.get<SeasonOut>("$base/season/${n.season}") }.getOrNull()
                ?.episodes?.firstOrNull { it.number == n.episode }?.still?.let { api.image(it, "w300") }
        }
        upNextJob = scope.launch {
            // Counts down unless the viewer paused (a stall or buffering at
            // the end of a stream doesn't hold it), then plays the next.
            while (upNextLeft > 0) {
                delay(1000)
                if (!viewerPaused) upNextLeft--
                Log.i("mn-upnext", "left ${upNextLeft} s, at ${player.currentPosition} ms, state ${player.playbackState}, playWhenReady ${player.playWhenReady}")
            }
            if (upNext != null) goNext()
        }
    }

    /** Cancel on the card: this episode plays to its end, and stays there. */
    fun cancelUpNext() {
        upNextDismissed = true
        upNext = null
        upNextJob?.cancel()
    }

    /** "progress" or "pause", while the play is live (Reports). */
    private fun report(event: String) { if (reports.live()) send(event) }

    private fun send(event: String) {
        val w = watch ?: return
        val body = WatchReportIn(
            ticket = w.ticket, event = event, positionS = player.currentPosition.coerceAtLeast(0) / 1000.0,
            durationS = (if (player.duration > 0) player.duration / 1000.0 else w.durationS), paused = !player.playWhenReady,
            transcoded = w.mode == "hls", audio = audio, subtitle = (subtitle as? SubChoice.Track)?.index,
        )
        // Not on the screen's scope: the last report must go out after the screen has closed.
        CoroutineScope(Dispatchers.IO).launch { attempt { api.post<WatchReportOut, WatchReportIn>("/api/v1/watch/report", body) } }
    }

    private fun stop() { if (reports.stopping()) send("stop") }

    private fun fail(message: String) {
        stop()
        error = message
        phase = Phase.Failed
    }

    fun release() {
        stop()
        // A delay changed just before leaving still reaches the server.
        if (pendingDelay != null) CoroutineScope(Dispatchers.IO).launch { saveDelay() }
        ticker?.cancel()
        cueTicker?.cancel()
        scope.cancel()
        session?.release()
        player.removeListener(listener)
        player.release()
    }
}
