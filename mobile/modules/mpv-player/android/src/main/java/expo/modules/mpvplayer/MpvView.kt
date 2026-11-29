package expo.modules.mpvplayer

import android.content.Context
import android.media.AudioAttributes
import android.media.AudioFocusRequest
import android.media.AudioManager
import android.os.Build
import android.os.Handler
import android.os.Looper
import android.os.SystemClock
import android.util.Log
import android.view.SurfaceHolder
import android.view.SurfaceView
import android.view.ViewGroup
import dev.jdtech.mpv.MPVLib
import dev.jdtech.mpv.MPVLib.MpvEvent
import dev.jdtech.mpv.MPVLib.MpvFormat
import expo.modules.kotlin.AppContext
import expo.modules.kotlin.viewevent.EventDispatcher
import expo.modules.kotlin.views.ExpoView
import java.io.File
import kotlin.concurrent.thread

// One mpv player drawing into a SurfaceView. Every view has its own libmpv
// instance (libmpv-android 1.x is instance based), so nothing is shared
// between screens and a closed player frees everything it held.
//
// Threads: libmpv calls are thread safe and made from the UI thread; mpv
// reports from its own event thread, and every event is posted to the UI
// thread before it reaches React.
class MpvView(context: Context, appContext: AppContext) :
  ExpoView(context, appContext), MPVLib.EventObserver, MPVLib.LogObserver, SurfaceHolder.Callback {

  companion object {
    private const val TAG = "MpvView"
    val EVENTS = arrayOf("onLoad", "onProgress", "onPlayback", "onBuffering", "onEnded", "onTracks", "onChapters", "onError")
  }

  private val onLoad by EventDispatcher()
  private val onProgress by EventDispatcher()
  private val onPlayback by EventDispatcher()
  private val onBuffering by EventDispatcher()
  private val onEnded by EventDispatcher()
  private val onTracks by EventDispatcher()
  private val onChapters by EventDispatcher()
  private val onError by EventDispatcher()

  // React lays the view out; the SurfaceView inside needs Android's own
  // measure pass to fill it.
  override val shouldUseAndroidLayout = true

  private val main = Handler(Looper.getMainLooper())
  private val surface = SurfaceView(context)
  private var mpv: MPVLib? = null
  private var hwdec = "auto-safe"

  // time-pos changes on every frame; React hears it at most this often.
  var progressIntervalMs = 500
  private var lastProgressAt = 0L
  private var position = 0.0
  private var duration = 0.0

  // Buffering is "loading the file", "seeking" or "waiting for the cache".
  private var loading = false
  private var seeking = false
  private var cacheWait = false
  private var buffering = false

  // The last error line mpv logged, so a failed load says why.
  @Volatile private var lastError: String? = null

  // libmpv-android 1.0 reports the end of a file without its reason, so the
  // reason is worked out here: a file ends on purpose only when this view
  // replaced or stopped it; with keep-open the end of the film keeps it
  // open. Any other end is a stream that failed. UI thread only.
  private var fileActive = false
  private var endExpected = false

  private val audio = context.getSystemService(Context.AUDIO_SERVICE) as AudioManager
  private var focusRequest: AudioFocusRequest? = null
  private var pausedByFocusLoss = false
  private var ducked = false

  // libmpv could not be created (see init): every load says so. Declared
  // before init, which sets it (Kotlin runs initialisers in order).
  private var startFailed = false

  init {
    setBackgroundColor(android.graphics.Color.BLACK)
    surface.holder.addCallback(this)
    addView(surface, ViewGroup.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT))
    try {
      // libmpv-android needs Android 8 (API 26); the app offers this player
      // only there, so this is a guard, not a path anyone should reach.
      if (Build.VERSION.SDK_INT < Build.VERSION_CODES.O) throw IllegalStateException("Android 8 or later needed")
      mpv = create()
    } catch (e: Throwable) {
      // A missing or broken native library must not take the app down: the
      // screen shows the error and offers the way back. Said when the screen
      // asks for a file (load), not now: an event sent from the constructor
      // goes out before React is listening to this view and is lost, which
      // left a black player with no word of what went wrong.
      Log.e(TAG, "libmpv did not start", e)
      startFailed = true
    }
  }


  // Called once, from init. Everything mpv needs before init() is set on a
  // local non-null instance; the view keeps it only once it is running.
  private fun create(): MPVLib {
    // libmpv-android 1.0 returns null when its native side can't start.
    val lib = MPVLib.create(context) ?: throw IllegalStateException("libmpv could not be created")
    val configDir = File(context.filesDir, "mpv").apply { mkdirs() }
    val cacheDir = File(context.cacheDir, "mpv").apply { mkdirs() }
    Fonts.writeConfig(context, configDir)

    // config=yes only so mpv finds fonts.conf in config-dir (libass on
    // Android has no system font configuration); there is no mpv.conf.
    lib.setOptionString("config", "yes")
    lib.setOptionString("config-dir", configDir.path)
    lib.setOptionString("gpu-shader-cache-dir", cacheDir.path)
    lib.setOptionString("icc-cache-dir", cacheDir.path)
    lib.setOptionString("vo", "gpu-next")
    lib.setOptionString("gpu-context", "android")
    lib.setOptionString("opengl-es", "yes")
    lib.setOptionString("hwdec", hwdec)
    lib.setOptionString("ao", "aaudio,audiotrack")
    lib.setOptionString("audio-set-media-role", "yes")
    // HTTPS is verified against the phone's own trust store, user-added
    // certificates included, so a self-hosted server with its own CA plays
    // too. The bearer token goes in the request headers, so never skip this.
    TrustStore.caFile(context)?.let {
      lib.setOptionString("tls-verify", "yes")
      lib.setOptionString("tls-ca-file", it.path)
    }
    lib.setOptionString("cache", "yes")
    lib.setOptionString("demuxer-max-bytes", "64MiB")
    lib.setOptionString("demuxer-max-back-bytes", "32MiB")
    lib.setOptionString("keep-open", "yes")
    lib.setOptionString("force-window", "no")
    lib.setOptionString("save-position-on-quit", "no")
    lib.setOptionString("input-default-bindings", "no")
    lib.setOptionString("ytdl", "no")
    lib.setOptionString("sub-scale-with-window", "yes")
    lib.init()

    lib.addObserver(this)
    // The library's own JNI layer already asks mpv for its log messages.
    lib.addLogObserver(this)
    lib.observeProperty("time-pos", MpvFormat.MPV_FORMAT_DOUBLE)
    lib.observeProperty("duration", MpvFormat.MPV_FORMAT_DOUBLE)
    lib.observeProperty("pause", MpvFormat.MPV_FORMAT_FLAG)
    lib.observeProperty("paused-for-cache", MpvFormat.MPV_FORMAT_FLAG)
    lib.observeProperty("seeking", MpvFormat.MPV_FORMAT_FLAG)
    lib.observeProperty("eof-reached", MpvFormat.MPV_FORMAT_FLAG)
    // Node properties come as JSON when asked for as a string.
    lib.observeProperty("track-list", MpvFormat.MPV_FORMAT_STRING)
    lib.observeProperty("chapter-list", MpvFormat.MPV_FORMAT_STRING)
    return lib
  }

  // ---------------------------------------------------------------- calls from JS

  fun setHwdec(value: String) {
    hwdec = value
    mpv?.setPropertyString("hwdec", value)
  }

  fun load(url: String, headers: Map<String, String>, start: Double) {
    val lib = mpv
    if (lib == null) {
      if (startFailed) onError(mapOf("message" to "The player could not start on this device"))
      return
    }
    lastError = null
    // change-list append takes one header whole: a value with a comma in it
    // would be split by a plain list option.
    lib.command(arrayOf("change-list", "http-header-fields", "clr", ""))
    for ((name, value) in headers) lib.command(arrayOf("change-list", "http-header-fields", "append", "$name: $value"))
    setLoading(true)
    if (fileActive) endExpected = true
    val opts = if (start > 0) "start=$start" else ""
    lib.command(arrayOf("loadfile", url, "replace", "-1", opts))
  }

  fun command(args: List<String>) {
    val name = args.firstOrNull() ?: ""
    if (fileActive && (name == "stop" || name == "loadfile" || name == "playlist-next" || name == "playlist-prev")) endExpected = true
    mpv?.command(args.toTypedArray())
  }

  fun setProperty(name: String, value: String) {
    val lib = mpv ?: return
    lib.setPropertyString(name, value)
    if (name == "pause" && value == "no") takeAudioFocus()
  }

  fun release() {
    val lib = mpv ?: return
    mpv = null
    main.removeCallbacksAndMessages(null)
    releaseAudioFocus()
    lib.removeObserver(this)
    lib.removeLogObserver(this)
    lib.setOptionString("vo", "null")
    lib.setOptionString("force-window", "no")
    lib.detachSurface()
    // destroy() waits for mpv's threads to stop; off the UI thread so
    // leaving the player never stalls the screen.
    thread(name = "mpv-destroy") { lib.destroy() }
  }

  // ---------------------------------------------------------------- surface

  override fun surfaceCreated(holder: SurfaceHolder) {
    val lib = mpv ?: return
    lib.attachSurface(holder.surface)
    lib.setOptionString("force-window", "yes")
    lib.setOptionString("vo", "gpu-next")
  }

  override fun surfaceChanged(holder: SurfaceHolder, format: Int, width: Int, height: Int) {
    mpv?.setPropertyString("android-surface-size", "${width}x$height")
  }

  // The app went to the background (or the view is going away): mpv stops
  // drawing but keeps its place; a new surface picks up where it left off.
  override fun surfaceDestroyed(holder: SurfaceHolder) {
    val lib = mpv ?: return
    lib.setOptionString("vo", "null")
    lib.setOptionString("force-window", "no")
    lib.detachSurface()
  }

  // ---------------------------------------------------------------- mpv events (mpv's thread)

  override fun event(eventId: Int) {
    when (eventId) {
      MpvEvent.MPV_EVENT_FILE_LOADED -> main.post {
        duration = mpv?.getPropertyDouble("duration") ?: duration
        onLoad(mapOf("duration" to duration))
      }
      MpvEvent.MPV_EVENT_PLAYBACK_RESTART -> main.post {
        setLoading(false)
        emitProgress(force = true)
      }
      MpvEvent.MPV_EVENT_START_FILE -> main.post { fileActive = true }
      MpvEvent.MPV_EVENT_END_FILE -> main.post {
        fileActive = false
        if (endExpected) {
          endExpected = false
        } else {
          setLoading(false)
          onError(mapOf("message" to (lastError ?: "The file could not be played")))
        }
      }
    }
  }

  override fun eventProperty(property: String) {}

  override fun eventProperty(property: String, value: Long) {}

  override fun eventProperty(property: String, value: Double) {
    main.post {
      when (property) {
        "time-pos" -> { position = value; emitProgress(force = false) }
        "duration" -> duration = value
      }
    }
  }

  override fun eventProperty(property: String, value: Boolean) {
    main.post {
      when (property) {
        "pause" -> {
          if (!value) takeAudioFocus()
          onPlayback(mapOf("paused" to value))
        }
        "paused-for-cache" -> { cacheWait = value; updateBuffering() }
        "seeking" -> { seeking = value; updateBuffering() }
        "eof-reached" -> if (value) onEnded(mapOf("position" to position))
      }
    }
  }

  override fun eventProperty(property: String, value: String) {
    main.post {
      when (property) {
        "track-list" -> onTracks(mapOf("json" to value))
        "chapter-list" -> onChapters(mapOf("json" to value))
      }
    }
  }

  override fun logMessage(prefix: String, level: Int, text: String) {
    if (level <= MPVLib.MpvLogLevel.MPV_LOG_LEVEL_ERROR) lastError = "$prefix: ${text.trim()}"
  }

  // ---------------------------------------------------------------- helpers (UI thread)

  private fun emitProgress(force: Boolean) {
    val now = SystemClock.uptimeMillis()
    if (!force && now - lastProgressAt < progressIntervalMs) return
    lastProgressAt = now
    val cached = mpv?.getPropertyDouble("demuxer-cache-time") ?: 0.0
    onProgress(mapOf("position" to position, "duration" to duration, "cached" to cached))
  }

  private fun setLoading(value: Boolean) {
    loading = value
    updateBuffering()
  }

  private fun updateBuffering() {
    val now = loading || seeking || cacheWait
    if (now == buffering) return
    buffering = now
    onBuffering(mapOf("buffering" to now))
  }

  // Audio focus: another app's sound (a call, a voice note) pauses the film,
  // a short one resumes it afterwards, and a navigation prompt only ducks it.
  private val focusListener = AudioManager.OnAudioFocusChangeListener { change ->
    val lib = mpv ?: return@OnAudioFocusChangeListener
    when (change) {
      AudioManager.AUDIOFOCUS_LOSS -> {
        pausedByFocusLoss = false
        lib.setPropertyBoolean("pause", true)
        releaseAudioFocus()
      }
      AudioManager.AUDIOFOCUS_LOSS_TRANSIENT -> {
        if (lib.getPropertyBoolean("pause") == false) {
          pausedByFocusLoss = true
          lib.setPropertyBoolean("pause", true)
        }
      }
      AudioManager.AUDIOFOCUS_LOSS_TRANSIENT_CAN_DUCK -> {
        if (!ducked) { ducked = true; lib.command(arrayOf("multiply", "volume", "0.5")) }
      }
      AudioManager.AUDIOFOCUS_GAIN -> {
        if (ducked) { ducked = false; lib.command(arrayOf("multiply", "volume", "2")) }
        if (pausedByFocusLoss) { pausedByFocusLoss = false; lib.setPropertyBoolean("pause", false) }
      }
    }
  }

  private fun takeAudioFocus() {
    if (focusRequest != null || Build.VERSION.SDK_INT < Build.VERSION_CODES.O) return
    val req = AudioFocusRequest.Builder(AudioManager.AUDIOFOCUS_GAIN)
      .setAudioAttributes(
        AudioAttributes.Builder().setUsage(AudioAttributes.USAGE_MEDIA).setContentType(AudioAttributes.CONTENT_TYPE_MOVIE).build()
      )
      .setOnAudioFocusChangeListener(focusListener, main)
      .build()
    if (audio.requestAudioFocus(req) == AudioManager.AUDIOFOCUS_REQUEST_GRANTED) focusRequest = req
    else mpv?.setPropertyBoolean("pause", true)
  }

  private fun releaseAudioFocus() {
    if (Build.VERSION.SDK_INT < Build.VERSION_CODES.O) return
    focusRequest?.let { audio.abandonAudioFocusRequest(it) }
    focusRequest = null
  }
}
