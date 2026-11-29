import AVKit
import SwiftUI
import MovieNightKit
import MovieNightPlayback

/// The player: the picture, the app's own subtitle lines over it, and a
/// Kodi-style panel at the bottom adapted to touch, as the TV app's.
///
/// - A tap shows or hides the controls (they hide by themselves after a few
///   seconds of playing); a double tap on the left or right third jumps
///   10 seconds back or forward, and taps in a row add up (−30 s).
/// - The panel: the title and the episode, its poster or still, badges for
///   the picture (4K, HDR10, Dolby Vision), the sound and the subtitle, the
///   clock and "Ends at", the seek bar with chapter marks and, while it is
///   dragged, a bubble with the time and chapter it lands on (the seek
///   happens on release, exactly there), then back and forward 10 s,
///   play/pause, Subtitles, Audio, Chapters, Speed, Info and the next
///   episode.
/// - At the top: close, AirPlay and picture in picture.
/// - Paused, the picture dims and the plot shows, as Kodi's pause screen.
struct PlayerScreen: View {
    @Environment(AppModel.self) private var model
    @Environment(\.dismiss) private var dismiss
    let request: PlayRequest
    @State private var play: PlayerModel?
    @State private var controls = true
    @State private var lastTouch = Date()
    @State private var menu: PlayerMenu?
    @State private var scrub: Double?
    @State private var jumpSide = 0
    @State private var jumpSeconds = 0
    @State private var pip = PiPState()
    /// The controls panel's height, so the subtitle lines sit just above it.
    @State private var panelHeight: CGFloat = 0

    var body: some View {
        ZStack {
            Color.black.ignoresSafeArea()
            if let play {
                PlayerLayerView(player: play.player, pip: pip)
                    .ignoresSafeArea()
                    .accessibilityHidden(true)
                if play.paused && !play.buffering && controls {
                    Color.black.opacity(0.35).ignoresSafeArea().allowsHitTesting(false)
                }
                SubtitleOverlay(cues: play.cues, raised: controls ? panelHeight : 0)
                    .allowsHitTesting(false)
                touchLayer(play)
                if play.buffering && play.phase == .playing {
                    ProgressView().controlSize(.large).tint(.white).allowsHitTesting(false)
                }
                if jumpSide != 0 { jumpBubble }
                if controls {
                    PlayerControls(play: play, scrub: $scrub, menu: $menu, close: close, pip: pip, touched: touched, panelHeight: $panelHeight)
                        .transition(.opacity)
                }
                if let n = play.upNext { UpNextCard(play: play, next: n) }
                else if let s = play.segment, !controls { skipButton(play, s) }
                if case let .failed(message) = play.phase { failed(message) }
                if let n = play.notice { noticeView(n, play) }
                #if E2E
                // Test builds: the exact position and the line on screen, for
                // the walkthrough's checks (seek ±10 s, sync after a pause).
                VStack {
                    Text(String(format: "%.2f", play.position)).accessibilityIdentifier("player-exact")
                    Text(play.cues.map(\.plainText).joined(separator: " ")).accessibilityIdentifier("player-cue-text")
                }
                .font(.system(size: 6)).foregroundStyle(.white.opacity(0.03)).allowsHitTesting(false)
                .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
                #endif
            } else {
                ProgressView().tint(.white)
            }
        }
        .preferredColorScheme(.dark)
        .statusBarHidden(!controls)
        .persistentSystemOverlays(.hidden)
        .sheet(item: $menu) { m in
            if let play { PlayerMenuSheet(play: play, menu: m) }
        }
        .task {
            Orientation.landscape()
            let p = PlayerModel(api: model.api, request: request)
            play = p
            await p.start()
        }
        .task(id: lastTouch) {
            #if E2E
            // Test builds keep the controls up: the walkthrough's taps then
            // never race the fade.
            return
            #endif
            // The controls go after 4 s of playing untouched.
            try? await Task.sleep(nanoseconds: 4_000_000_000)
            if Task.isCancelled { return }
            if let p = play, !p.paused, menu == nil, scrub == nil { withAnimation(.easeOut(duration: 0.3)) { controls = false } }
        }
        // The next episode (the countdown ran out, the episode ended, Play
        // now or Next): this player closes and a new one opens on it, which
        // may be the first episode of the next season.
        .onChange(of: play?.goNext) { _, n in
            guard let n else { return }
            let req = PlayRequest(media: request.media, tmdbId: request.tmdbId, season: n.season, episode: n.episode)
            play?.close()
            model.play = nil
            Task {
                try? await Task.sleep(nanoseconds: 600_000_000)
                model.play = req
            }
        }
        .onDisappear {
            play?.close()
            Orientation.portrait()
        }
    }

    private func touched() { lastTouch = Date() }

    private func close() {
        play?.close()
        dismiss()
    }

    /// Taps: one shows or hides the controls; two on a side jump 10 s, and
    /// more in a row add up.
    private func touchLayer(_ play: PlayerModel) -> some View {
        GeometryReader { g in
            HStack(spacing: 0) {
                zone(play, side: -1)
                Color.clear.contentShape(Rectangle())
                    .onTapGesture { toggleControls() }
                    .frame(width: g.size.width * 0.34)
                zone(play, side: 1)
            }
        }
        .ignoresSafeArea()
        .accessibilityHidden(true)
    }

    private func zone(_ play: PlayerModel, side: Int) -> some View {
        Color.clear.contentShape(Rectangle())
            .gesture(
                TapGesture(count: 2).onEnded {
                    let add = jumpSide == side ? jumpSeconds + 10 : 10
                    withAnimation(.easeOut(duration: 0.15)) {
                        jumpSide = side
                        jumpSeconds = add
                    }
                    play.jump(Double(10 * side))
                    UIImpactFeedbackGenerator(style: .light).impactOccurred()
                    Task {
                        try? await Task.sleep(nanoseconds: 900_000_000)
                        if jumpSeconds == add && jumpSide == side { withAnimation { jumpSide = 0; jumpSeconds = 0 } }
                    }
                }
                .exclusively(before: TapGesture(count: 1).onEnded { toggleControls() })
            )
    }

    private func toggleControls() {
        withAnimation(.easeInOut(duration: 0.25)) { controls.toggle() }
        touched()
    }

    private var jumpBubble: some View {
        HStack {
            if jumpSide > 0 { Spacer() }
            Label(jumpSide > 0 ? "+\(jumpSeconds) s" : "\u{2212}\(jumpSeconds) s", systemImage: jumpSide > 0 ? "goforward" : "gobackward")
                .font(.title3.weight(.bold)).foregroundStyle(.white)
                .padding(.horizontal, 18).padding(.vertical, 12)
                .background(.ultraThinMaterial, in: Capsule())
                .padding(.horizontal, 60)
            if jumpSide < 0 { Spacer() }
        }
        .allowsHitTesting(false)
        .transition(.opacity)
    }

    private func skipButton(_ play: PlayerModel, _ s: WatchSegment) -> some View {
        VStack {
            Spacer()
            HStack {
                Spacer()
                Button { play.seek(to: s.endS) } label: {
                    Label(s.kind == "credits" ? "Skip credits" : s.kind == "recap" ? "Skip recap" : "Skip intro", systemImage: "forward.end.fill")
                        .font(.headline)
                }
                .buttonStyle(.borderedProminent)
                .tint(.white)
                .foregroundStyle(.black)
                .padding(.trailing, 40).padding(.bottom, 40)
                .accessibilityIdentifier("player-skip")
            }
        }
    }

    private func failed(_ message: String) -> some View {
        VStack(spacing: 16) {
            Image(systemName: "exclamationmark.triangle.fill").font(.largeTitle).foregroundStyle(.yellow)
            Text(message).font(.headline).foregroundStyle(.white).multilineTextAlignment(.center)
            Button("Back") { close() }.buttonStyle(.borderedProminent)
        }
        .padding(30)
        .background(.ultraThinMaterial, in: RoundedRectangle(cornerRadius: 20))
    }

    private func noticeView(_ text: String, _ play: PlayerModel) -> some View {
        VStack {
            Text(text).font(.subheadline.weight(.semibold)).foregroundStyle(.white)
                .padding(.horizontal, 16).padding(.vertical, 10)
                .background(.ultraThinMaterial, in: Capsule())
                .padding(.top, 20)
            Spacer()
        }
        .allowsHitTesting(false)
        .task(id: text) {
            try? await Task.sleep(nanoseconds: 2_500_000_000)
            if play.notice == text { withAnimation { play.notice = nil } }
        }
    }
}

/// The subtitle lines over the picture: white with a soft shadow, at the
/// bottom (raised above the controls while they show) or at the top for a
/// line placed there.
struct SubtitleOverlay: View {
    let cues: [Cue]
    /// How far the lines rise: the controls panel's height while it shows.
    let raised: CGFloat

    var body: some View {
        GeometryReader { g in
            // Sized by the screen's short side: the same on a phone held
            // either way, and never wider than a phone upright can take.
            let size = max(16, min(30, min(g.size.width, g.size.height) * 0.055))
            VStack {
                lines(cues.filter(\.top), size: size).padding(.top, 24)
                Spacer()
                lines(cues.filter { !$0.top }, size: size)
                    .padding(.bottom, max(30, raised + 8))
                    .animation(.easeInOut(duration: 0.25), value: raised)
            }
            .frame(maxWidth: .infinity)
            .padding(.horizontal, g.size.width > g.size.height ? 60 : 20)
        }
    }

    @ViewBuilder private func lines(_ cs: [Cue], size: CGFloat) -> some View {
        if !cs.isEmpty {
            VStack(spacing: 2) {
                ForEach(Array(cs.enumerated()), id: \.offset) { _, c in
                    c.runs.reduce(Text("")) { acc, r in
                        var t = Text(r.text)
                        if r.italic { t = t.italic() }
                        if r.bold { t = t.bold() }
                        return acc + t
                    }
                }
            }
            .font(.system(size: size, weight: .semibold))
            .foregroundStyle(.white)
            .multilineTextAlignment(.center)
            .shadow(color: .black.opacity(0.9), radius: 2, x: 0, y: 1)
            .shadow(color: .black.opacity(0.6), radius: 6)
            .accessibilityIdentifier("player-cue")
        }
    }
}

/// Turning the screen: landscape for the player, portrait again after.
@MainActor
enum Orientation {
    static func landscape() { set(.landscape) }
    static func portrait() { set(.portrait) }

    private static func set(_ mask: UIInterfaceOrientationMask) {
        #if E2E
        // Test builds keep the phone as it is: the walkthrough's tool taps
        // a turned screen in the wrong place (the controls are the same,
        // laid out for portrait).
        return
        #endif
        AppDelegate.orientations = mask
        guard let scene = UIApplication.shared.connectedScenes.first as? UIWindowScene else { return }
        scene.windows.first?.rootViewController?.setNeedsUpdateOfSupportedInterfaceOrientations()
        scene.requestGeometryUpdate(.iOS(interfaceOrientations: mask)) { _ in }
    }
}

/// The player's per-phone settings (a file track's subtitle delay per
/// title), cleared at sign-out and at a profile switch.
enum PlayerPrefs {
    static func clear() {
        for k in UserDefaults.standard.dictionaryRepresentation().keys where k.hasPrefix("player.") {
            UserDefaults.standard.removeObject(forKey: k)
        }
    }
}

/// Up next, over the credits: the next episode's still and name, a
/// countdown (it runs only while the film plays), Play now and Cancel.
/// Cancel lets this episode play to its end and stop there.
struct UpNextCard: View {
    let play: PlayerModel
    let next: WatchNext

    var body: some View {
        VStack {
            HStack {
                Spacer()
                VStack(alignment: .leading, spacing: 10) {
                    if play.upNextStill != nil {
                    ZStack(alignment: .bottomLeading) {
                        RemoteImage(path: play.upNextStill, size: "w300", width: 240)
                            .frame(width: 240, height: 135)
                            .clipShape(RoundedRectangle(cornerRadius: 10, style: .continuous))
                        // How much of the countdown has gone, along the bottom.
                        GeometryReader { g in
                            Rectangle().fill(Color.accentColor)
                                .frame(width: g.size.width * (1 - play.upNextLeft / PlayerModel.upNextSeconds), height: 4)
                                .frame(maxHeight: .infinity, alignment: .bottom)
                        }
                        .frame(width: 240, height: 135)
                        .clipShape(RoundedRectangle(cornerRadius: 10, style: .continuous))
                    }
                    }
                    Text("Up next · S\(next.season) E\(next.episode) · \(Int(play.upNextLeft.rounded(.up))) s").font(.caption.weight(.heavy)).foregroundStyle(.white.opacity(0.75))
                        .monospacedDigit()
                        .accessibilityIdentifier("upnext-countdown")
                    Text(next.title).font(.headline).foregroundStyle(.white).lineLimit(2).frame(width: 240, alignment: .leading)
                    HStack(spacing: 8) {
                        Button { play.playNextNow() } label: { Label("Play now", systemImage: "play.fill").frame(maxWidth: .infinity) }
                            .buttonStyle(.borderedProminent)
                            .accessibilityIdentifier("upnext-play")
                        Button("Cancel") { withAnimation { play.cancelUpNext() } }
                            .buttonStyle(.bordered).tint(.white)
                            .accessibilityIdentifier("upnext-cancel")
                    }
                    .frame(width: 240)
                }
                .padding(14)
                .background(.ultraThinMaterial.opacity(0.9), in: RoundedRectangle(cornerRadius: 16, style: .continuous))
                .environment(\.colorScheme, .dark)
                .padding(.trailing, 24)
                .padding(.top, 60)
            }
            Spacer()
        }
        .transition(.move(edge: .trailing).combined(with: .opacity))
    }
}
