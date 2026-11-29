import ExpoModulesCore

// The <MpvView> native view. The module stays a thin bridge: load, command
// and setProperty reach libmpv as they are, and the typed methods (seek,
// tracks, delay, aspect...) are written once in TypeScript
// (modules/mpv-player/src/MpvView.tsx) for both platforms.
public class MpvPlayerModule: Module {
  public func definition() -> ModuleDefinition {
    Name("MpvPlayer")

    View(MpvView.self) {
      Events(MpvView.events)

      Prop("hwdec") { (view: MpvView, value: String) in
        view.setHwdec(value)
      }
      Prop("progressInterval") { (view: MpvView, ms: Int) in
        view.progressInterval = Double(max(ms, 100)) / 1000
      }

      AsyncFunction("load") { (view: MpvView, url: String, headers: [String: String], start: Double) in
        view.load(url: url, headers: headers, start: start)
      }
      AsyncFunction("command") { (view: MpvView, args: [String]) in
        view.command(args)
      }
      AsyncFunction("setProperty") { (view: MpvView, name: String, value: String) in
        view.setProperty(name, value)
      }
    }
  }
}
