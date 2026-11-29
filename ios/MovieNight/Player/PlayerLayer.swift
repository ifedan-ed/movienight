import AVKit
import Observation
import SwiftUI

/// The picture: an AVPlayerLayer (aspect fit), the layer picture in
/// picture is started from. AVKit's own AVPlayerViewController would bring
/// its own controls and subtitle rendering, and neither follows the app's
/// subtitle delay or its look, so the layer is hosted directly.
struct PlayerLayerView: UIViewRepresentable {
    let player: AVPlayer
    let pip: PiPState

    func makeUIView(context: Context) -> LayerView {
        let v = LayerView()
        v.playerLayer.player = player
        v.playerLayer.videoGravity = .resizeAspect
        v.backgroundColor = .black
        pip.attach(v.playerLayer)
        return v
    }

    func updateUIView(_ v: LayerView, context: Context) {
        if v.playerLayer.player !== player { v.playerLayer.player = player }
    }

    final class LayerView: UIView {
        override class var layerClass: AnyClass { AVPlayerLayer.self }
        var playerLayer: AVPlayerLayer { layer as! AVPlayerLayer }
    }
}

/// Picture in picture: started from the button, and by itself when the
/// app goes to the background while a film plays.
@MainActor
@Observable
final class PiPState: NSObject, AVPictureInPictureControllerDelegate {
    private(set) var possible = false
    private(set) var active = false
    @ObservationIgnored private var controller: AVPictureInPictureController?
    @ObservationIgnored private var watch: NSKeyValueObservation?

    func attach(_ layer: AVPlayerLayer) {
        guard controller == nil, AVPictureInPictureController.isPictureInPictureSupported(),
              let c = AVPictureInPictureController(playerLayer: layer) else { return }
        c.delegate = self
        c.canStartPictureInPictureAutomaticallyFromInline = true
        controller = c
        watch = c.observe(\.isPictureInPicturePossible, options: [.initial, .new]) { [weak self] c, _ in
            let p = c.isPictureInPicturePossible
            Task { @MainActor in self?.possible = p }
        }
    }

    func toggle() {
        guard let c = controller else { return }
        if c.isPictureInPictureActive { c.stopPictureInPicture() } else { c.startPictureInPicture() }
    }

    nonisolated func pictureInPictureControllerDidStartPictureInPicture(_ c: AVPictureInPictureController) {
        Task { @MainActor in self.active = true }
    }

    nonisolated func pictureInPictureControllerDidStopPictureInPicture(_ c: AVPictureInPictureController) {
        Task { @MainActor in self.active = false }
    }
}

/// AirPlay: the system's route picker (speakers and Apple TVs nearby).
struct AirPlayButton: UIViewRepresentable {
    func makeUIView(context: Context) -> AVRoutePickerView {
        let v = AVRoutePickerView()
        v.tintColor = .white
        v.activeTintColor = UIColor(named: "AccentColor") ?? .systemYellow
        v.prioritizesVideoDevices = true
        return v
    }

    func updateUIView(_ uiView: AVRoutePickerView, context: Context) {}
}
