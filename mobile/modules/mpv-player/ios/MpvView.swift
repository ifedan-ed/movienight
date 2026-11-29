import AVFoundation
import ExpoModulesCore
import Libmpv
import UIKit

// One mpv player drawing into a CAMetalLayer (mpv's gpu-next output on
// Vulkan through MoltenVK, as MPVKit's own demo does). The view owns an
// MpvCore; the core owns the libmpv handle, its event queue and the layer
// mpv draws into, so that tearing down after the view is gone stays safe.
public final class MpvView: ExpoView {
  static let events = ["onLoad", "onProgress", "onPlayback", "onBuffering", "onEnded", "onTracks", "onChapters", "onError"]

  let onLoad = EventDispatcher()
  let onProgress = EventDispatcher()
  let onPlayback = EventDispatcher()
  let onBuffering = EventDispatcher()
  let onEnded = EventDispatcher()
  let onTracks = EventDispatcher()
  let onChapters = EventDispatcher()
  let onError = EventDispatcher()

  private let videoLayer = MpvMetalLayer()
  private var core: MpvCore?

  // time-pos changes on every frame; React hears it at most this often.
  var progressInterval: CFTimeInterval = 0.5
  private var lastProgressAt: CFTimeInterval = 0
  private var position = 0.0
  private var duration = 0.0

  // Buffering is "loading the file", "seeking" or "waiting for the cache".
  private var loading = false
  private var seeking = false
  private var cacheWait = false
  private var buffering = false

  // Paused by a phone call or another app's audio: resumed when it ends.
  private var pausedByInterruption = false

  public required init(appContext: AppContext? = nil) {
    super.init(appContext: appContext)
    clipsToBounds = true
    backgroundColor = .black
    videoLayer.contentsScale = UIScreen.main.nativeScale
    videoLayer.framebufferOnly = true
    videoLayer.backgroundColor = UIColor.black.cgColor
    layer.addSublayer(videoLayer)

    core = MpvCore(layer: videoLayer, owner: self)
    if core?.handle == nil {
      core = nil
      DispatchQueue.main.async { [weak self] in
        self?.onError(["message": "The player could not start on this device"])
      }
    }

    let center = NotificationCenter.default
    center.addObserver(self, selector: #selector(enteredBackground), name: UIApplication.didEnterBackgroundNotification, object: nil)
    center.addObserver(self, selector: #selector(enteringForeground), name: UIApplication.willEnterForegroundNotification, object: nil)
    center.addObserver(self, selector: #selector(audioInterrupted(_:)), name: AVAudioSession.interruptionNotification, object: nil)
  }

  deinit {
    NotificationCenter.default.removeObserver(self)
    core?.shutdown()
    try? AVAudioSession.sharedInstance().setActive(false, options: .notifyOthersOnDeactivation)
  }

  public override func layoutSubviews() {
    super.layoutSubviews()
    // No implicit animation: the picture follows a rotation at once.
    CATransaction.begin()
    CATransaction.setDisableActions(true)
    videoLayer.frame = bounds
    CATransaction.commit()
  }

  // MARK: calls from JS (main thread)

  func setHwdec(_ value: String) {
    core?.setOption("hwdec", value)
  }

  func load(url: String, headers: [String: String], start: Double) {
    guard let core else { return }
    // Sound plays with the ringer switch on silent, as video apps do.
    try? AVAudioSession.sharedInstance().setCategory(.playback, mode: .moviePlayback)
    try? AVAudioSession.sharedInstance().setActive(true)
    // change-list append takes one header whole: a value with a comma in it
    // would be split by a plain list option.
    core.command(["change-list", "http-header-fields", "clr", ""])
    for (name, value) in headers {
      core.command(["change-list", "http-header-fields", "append", "\(name): \(value)"])
    }
    setLoading(true)
    core.command(["loadfile", url, "replace", "-1", start > 0 ? "start=\(start)" : ""])
  }

  func command(_ args: [String]) {
    core?.command(args)
  }

  func setProperty(_ name: String, _ value: String) {
    core?.setProperty(name, value)
  }

  // MARK: app life

  // The Metal layer can't be drawn in the background; without video mpv
  // keeps its place and picks the picture up again on return (MPVKit's fix
  // for a black screen after coming back).
  @objc private func enteredBackground() {
    core?.setProperty("vid", "no")
  }

  @objc private func enteringForeground() {
    core?.setProperty("vid", "auto")
  }

  @objc private func audioInterrupted(_ note: Notification) {
    guard let raw = note.userInfo?[AVAudioSessionInterruptionTypeKey] as? UInt,
          let type = AVAudioSession.InterruptionType(rawValue: raw) else { return }
    switch type {
    case .began:
      if core?.flag("pause") == false {
        pausedByInterruption = true
        core?.setProperty("pause", "yes")
      }
    case .ended:
      let opts = (note.userInfo?[AVAudioSessionInterruptionOptionKey] as? UInt).map(AVAudioSession.InterruptionOptions.init)
      if pausedByInterruption && opts?.contains(.shouldResume) == true {
        core?.setProperty("pause", "no")
      }
      pausedByInterruption = false
    @unknown default:
      break
    }
  }

  // MARK: events from MpvCore (main thread)

  func fileLoaded() {
    duration = core?.double("duration") ?? duration
    onLoad(["duration": duration])
  }

  func playbackRestarted() {
    setLoading(false)
    emitProgress(force: true)
  }

  func failed(_ message: String, code: Int32) {
    setLoading(false)
    onError(["message": message, "code": Int(code)])
  }

  func property(_ name: String, double value: Double) {
    switch name {
    case "time-pos":
      position = value
      emitProgress(force: false)
    case "duration":
      duration = value
    default:
      break
    }
  }

  func property(_ name: String, flag value: Bool) {
    switch name {
    case "pause":
      onPlayback(["paused": value])
    case "paused-for-cache":
      cacheWait = value
      updateBuffering()
    case "seeking":
      seeking = value
      updateBuffering()
    case "eof-reached":
      if value { onEnded(["position": position]) }
    default:
      break
    }
  }

  func property(_ name: String, string value: String) {
    switch name {
    case "track-list":
      onTracks(["json": value])
    case "chapter-list":
      onChapters(["json": value])
    default:
      break
    }
  }

  private func emitProgress(force: Bool) {
    let now = CACurrentMediaTime()
    if !force && now - lastProgressAt < progressInterval { return }
    lastProgressAt = now
    onProgress(["position": position, "duration": duration, "cached": core?.double("demuxer-cache-time") ?? 0])
  }

  private func setLoading(_ value: Bool) {
    loading = value
    updateBuffering()
  }

  private func updateBuffering() {
    let now = loading || seeking || cacheWait
    if now == buffering { return }
    buffering = now
    onBuffering(["buffering": now])
  }
}

// Works around MoltenVK setting the drawable to 1x1 to finish a frame, which
// flickers and can leave it at that size (mpv-player/mpv#13651).
final class MpvMetalLayer: CAMetalLayer {
  override var drawableSize: CGSize {
    get { super.drawableSize }
    set {
      if Int(newValue.width) > 1 && Int(newValue.height) > 1 {
        super.drawableSize = newValue
      }
    }
  }
}

// The libmpv handle and its event loop. mpv wakes us on its own thread; the
// events are read on a serial queue and handed to the view on the main
// thread. The wakeup callback holds this object unretained, so shutdown()
// clears it before anything else and the queue keeps the core alive until
// mpv is destroyed.
final class MpvCore {
  private(set) var handle: OpaquePointer?
  private let queue = DispatchQueue(label: "movienight.mpv", qos: .userInitiated)
  private let layer: CAMetalLayer
  private weak var owner: MpvView?
  // The last error line mpv logged, so a failed load says why.
  private var lastError: String?

  init(layer: CAMetalLayer, owner: MpvView) {
    self.layer = layer
    self.owner = owner
    guard let mpv = mpv_create() else { return }
    handle = mpv

    var wid = Int64(Int(bitPattern: Unmanaged.passUnretained(layer).toOpaque()))
    mpv_set_option(mpv, "wid", MPV_FORMAT_INT64, &wid)
    setOption("vo", "gpu-next")
    setOption("gpu-api", "vulkan")
    setOption("gpu-context", "moltenvk")
    setOption("hwdec", "auto-safe")
    setOption("video-rotate", "no")
    // HTTPS is verified against Mozilla's roots, bundled with the pod: the
    // bearer token goes in the request headers, so never skip this.
    if let bundle = Bundle(for: MpvCore.self).url(forResource: "MpvPlayer", withExtension: "bundle").flatMap(Bundle.init(url:)),
       let ca = bundle.path(forResource: "cacert", ofType: "pem") {
      setOption("tls-verify", "yes")
      setOption("tls-ca-file", ca)
    }
    setOption("cache", "yes")
    setOption("demuxer-max-bytes", "64MiB")
    setOption("demuxer-max-back-bytes", "32MiB")
    setOption("keep-open", "yes")
    setOption("save-position-on-quit", "no")
    setOption("input-default-bindings", "no")
    setOption("ytdl", "no")
    setOption("sub-scale-with-window", "yes")

    if mpv_initialize(mpv) < 0 {
      mpv_terminate_destroy(mpv)
      handle = nil
      return
    }
    mpv_request_log_messages(mpv, "error")
    mpv_observe_property(mpv, 0, "time-pos", MPV_FORMAT_DOUBLE)
    mpv_observe_property(mpv, 0, "duration", MPV_FORMAT_DOUBLE)
    mpv_observe_property(mpv, 0, "pause", MPV_FORMAT_FLAG)
    mpv_observe_property(mpv, 0, "paused-for-cache", MPV_FORMAT_FLAG)
    mpv_observe_property(mpv, 0, "seeking", MPV_FORMAT_FLAG)
    mpv_observe_property(mpv, 0, "eof-reached", MPV_FORMAT_FLAG)
    // Node properties come as JSON when asked for as a string.
    mpv_observe_property(mpv, 0, "track-list", MPV_FORMAT_STRING)
    mpv_observe_property(mpv, 0, "chapter-list", MPV_FORMAT_STRING)
    mpv_set_wakeup_callback(mpv, { ctx in
      guard let ctx else { return }
      Unmanaged<MpvCore>.fromOpaque(ctx).takeUnretainedValue().wake()
    }, Unmanaged.passUnretained(self).toOpaque())
  }

  func shutdown() {
    guard let mpv = handle else { return }
    handle = nil
    mpv_set_wakeup_callback(mpv, nil, nil)
    // mpv_terminate_destroy waits for mpv's threads; on the queue, so a
    // closing player never stalls the screen. The block keeps self, and with
    // it the layer mpv draws into, alive until mpv is gone.
    queue.async { [self] in
      mpv_terminate_destroy(mpv)
      _ = self.layer
    }
  }

  func setOption(_ name: String, _ value: String) {
    guard let handle else { return }
    mpv_set_option_string(handle, name, value)
  }

  func setProperty(_ name: String, _ value: String) {
    guard let handle else { return }
    mpv_set_property_string(handle, name, value)
  }

  func command(_ args: [String]) {
    guard let handle else { return }
    var cargs: [UnsafePointer<CChar>?] = args.map { UnsafePointer(strdup($0)) }
    cargs.append(nil)
    defer { cargs.forEach { free(UnsafeMutablePointer(mutating: $0)) } }
    mpv_command(handle, &cargs)
  }

  func double(_ name: String) -> Double? {
    guard let handle else { return nil }
    var value = 0.0
    return mpv_get_property(handle, name, MPV_FORMAT_DOUBLE, &value) >= 0 ? value : nil
  }

  func flag(_ name: String) -> Bool? {
    guard let handle else { return nil }
    var value: Int32 = 0
    return mpv_get_property(handle, name, MPV_FORMAT_FLAG, &value) >= 0 ? value != 0 : nil
  }

  private func wake() {
    queue.async { [weak self] in self?.drain() }
  }

  // Runs on the queue until mpv has nothing more to say.
  private func drain() {
    while let mpv = handle {
      guard let event = mpv_wait_event(mpv, 0)?.pointee, event.event_id != MPV_EVENT_NONE else { return }
      switch event.event_id {
      case MPV_EVENT_PROPERTY_CHANGE:
        guard let prop = event.data?.assumingMemoryBound(to: mpv_event_property.self).pointee else { break }
        deliverProperty(prop)
      case MPV_EVENT_FILE_LOADED:
        toOwner { $0.fileLoaded() }
      case MPV_EVENT_PLAYBACK_RESTART:
        toOwner { $0.playbackRestarted() }
      case MPV_EVENT_END_FILE:
        guard let end = event.data?.assumingMemoryBound(to: mpv_event_end_file.self).pointee,
              end.reason == MPV_END_FILE_REASON_ERROR else { break }
        let message = lastError ?? String(cString: mpv_error_string(end.error))
        toOwner { $0.failed(message, code: end.error) }
      case MPV_EVENT_LOG_MESSAGE:
        guard let log = event.data?.assumingMemoryBound(to: mpv_event_log_message.self).pointee,
              let prefix = log.prefix, let text = log.text else { break }
        lastError = "\(String(cString: prefix)): \(String(cString: text).trimmingCharacters(in: .whitespacesAndNewlines))"
      default:
        break
      }
    }
  }

  private func deliverProperty(_ prop: mpv_event_property) {
    let name = String(cString: prop.name)
    guard let data = prop.data else { return } // MPV_FORMAT_NONE: not available now
    switch prop.format {
    case MPV_FORMAT_DOUBLE:
      let value = data.assumingMemoryBound(to: Double.self).pointee
      toOwner { $0.property(name, double: value) }
    case MPV_FORMAT_FLAG:
      let value = data.assumingMemoryBound(to: Int32.self).pointee != 0
      toOwner { $0.property(name, flag: value) }
    case MPV_FORMAT_STRING:
      guard let cstr = data.assumingMemoryBound(to: UnsafePointer<CChar>?.self).pointee else { return }
      let value = String(cString: cstr)
      toOwner { $0.property(name, string: value) }
    default:
      break
    }
  }

  private func toOwner(_ body: @escaping (MpvView) -> Void) {
    DispatchQueue.main.async { [weak owner] in
      if let owner { body(owner) }
    }
  }
}
