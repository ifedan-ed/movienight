package expo.modules.mpvplayer

import expo.modules.kotlin.modules.Module
import expo.modules.kotlin.modules.ModuleDefinition

// The <MpvView> native view. The module stays a thin bridge: load, command
// and setProperty reach libmpv as they are, and the typed methods (seek,
// tracks, delay, aspect...) are written once in TypeScript
// (modules/mpv-player/src/MpvView.tsx) for both platforms.
class MpvPlayerModule : Module() {
  override fun definition() = ModuleDefinition {
    Name("MpvPlayer")

    View(MpvView::class) {
      Events(*MpvView.EVENTS)

      Prop("hwdec") { view: MpvView, value: String -> view.setHwdec(value) }
      Prop("progressInterval") { view: MpvView, ms: Int -> view.progressIntervalMs = ms.coerceAtLeast(100) }

      AsyncFunction("load") { view: MpvView, url: String, headers: Map<String, String>, start: Double ->
        view.load(url, headers, start)
      }
      AsyncFunction("command") { view: MpvView, args: List<String> -> view.command(args) }
      AsyncFunction("setProperty") { view: MpvView, name: String, value: String -> view.setProperty(name, value) }

      OnViewDestroys { view: MpvView -> view.release() }
    }
  }
}
