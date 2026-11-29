package expo.modules.mpvplayer

import android.content.Context
import android.util.Log
import java.io.File

// libass finds fonts through fontconfig, which knows nothing of Android's
// font folders. A fonts.conf in mpv's config folder points it there, so
// subtitles without fonts of their own still draw (as Findroid does).
internal object Fonts {
  fun writeConfig(context: Context, configDir: File) {
    val file = File(configDir, "fonts.conf")
    if (file.exists()) return
    val cache = File(context.cacheDir, "fontconfig").apply { mkdirs() }
    val xml = """
      <?xml version="1.0"?>
      <fontconfig>
        <dir>/system/fonts</dir>
        <dir>/product/fonts</dir>
        <cachedir>${cache.path}</cachedir>
        <alias><family>sans-serif</family><prefer><family>Roboto</family><family>Noto Sans</family></prefer></alias>
        <alias><family>serif</family><prefer><family>Noto Serif</family></prefer></alias>
        <alias><family>monospace</family><prefer><family>Droid Sans Mono</family></prefer></alias>
      </fontconfig>
    """.trimIndent()
    try {
      file.writeText(xml)
    } catch (e: Exception) {
      Log.w("MpvFonts", "fonts.conf not written", e)
    }
  }
}
