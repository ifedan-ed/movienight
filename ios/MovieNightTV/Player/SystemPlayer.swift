import AVKit
import Combine
import SwiftUI
import UIKit
import MovieNightKit
import MovieNightPlayback

/// The picture and the controls: tvOS's own player (AVPlayerViewController)
/// over the iPhone app's player engine (PlayerModel: the watch API, exact
/// seeks, the app's own subtitle lines, reports, Now Playing).
///
/// Why the system player and not controls of the app's own, as on the
/// iPhone and the Android TV app: on an Apple TV it is what every film app
/// uses, so the Siri Remote does what people expect without learning
/// anything (click or swipe to scrub with previews, left and right for
/// 10 seconds, swipe down for the info panel, Menu to hide the controls
/// and then to leave), and it matches the TV's frame rate and dynamic range
/// to the film's. What it doesn't know about Movie Night is added through
/// its own extension points:
///
/// - the transport bar's own menus (transportBarCustomMenuItems):
///   Subtitles (the file's tracks, those found online, the delay, Download
///   Subtitles), Audio for a converted stream (the server makes a fresh
///   stream for another track; for the file itself the player's own Audio
///   menu does it), Speed, and Next Episode;
/// - contextual buttons (contextualActions): Skip Intro or Recap, and at
///   an episode's credits Play Next Episode and Cancel;
/// - the info panel: the title, the episode and the plot
///   (externalMetadata), the film's chapters (navigationMarkerGroups) and
///   a Details tab with the cast and the stream (customInfoViewControllers);
/// - the subtitle lines, drawn by the app from the player's own clock in
///   the content overlay (under the controls), raised while the transport
///   bar shows.
struct SystemPlayer: UIViewControllerRepresentable {
    let play: PlayerModel
    /// Opens Download Subtitles (a sheet of the screen above).
    let downloadSubtitles: () -> Void
    func makeCoordinator() -> Coordinator { Coordinator(play: play, downloadSubtitles: downloadSubtitles) }

    func makeUIViewController(context: Context) -> AVPlayerViewController {
        let vc = AVPlayerViewController()
        vc.player = play.player
        // Now Playing (the TV's Control Center, a paired iPhone's remote) is
        // the system player's own on tvOS, from the item's metadata set
        // below; PlayerModel's lock-screen controls stand aside there.
        // The TV switches to the film's frame rate and dynamic range (when
        // its settings allow), as the TV's own apps do.
        vc.appliesPreferredDisplayCriteriaAutomatically = true
        // Picture in picture would show the film without the app's subtitle lines.
        vc.allowsPictureInPicturePlayback = false
        vc.delegate = context.coordinator
        context.coordinator.attach(vc)
        return vc
    }

    func updateUIViewController(_ vc: AVPlayerViewController, context: Context) {}

    static func dismantleUIViewController(_ vc: AVPlayerViewController, coordinator: Coordinator) {
        coordinator.detach()
    }

    @MainActor
    final class Coordinator: NSObject, AVPlayerViewControllerDelegate {
        let play: PlayerModel
        let downloadSubtitles: () -> Void
        private weak var vc: AVPlayerViewController?
        private var overlay: UIHostingController<SubtitleLayer>?
        private let lines = SubtitleLayer.Lift()
        private var timer: Timer?
        private var itemWatch: AnyCancellable?
        /// What the menus and buttons were last built from: rebuilt only
        /// when it changes, so an open menu isn't closed under the remote.
        private var built = ""
        private var metadataFor: String?

        init(play: PlayerModel, downloadSubtitles: @escaping () -> Void) {
            self.play = play
            self.downloadSubtitles = downloadSubtitles
        }

        func attach(_ vc: AVPlayerViewController) {
            self.vc = vc
            let host = UIHostingController(rootView: SubtitleLayer(play: play, lift: lines))
            host.view.backgroundColor = .clear
            host.view.isUserInteractionEnabled = false
            if let content = vc.contentOverlayView {
                host.view.frame = content.bounds
                host.view.autoresizingMask = [.flexibleWidth, .flexibleHeight]
                vc.addChild(host)
                content.addSubview(host.view)
                host.didMove(toParent: vc)
            }
            overlay = host
            // Twice a second is enough for the buttons (a skip mark, the
            // credits) and costs nothing; the lines follow the clock in
            // SubtitleLayer by themselves.
            timer = Timer.scheduledTimer(withTimeInterval: 0.5, repeats: true) { [weak self] _ in
                MainActor.assumeIsolated { self?.refresh() }
            }
            // A fresh stream (another audio track, a burnt-in subtitle, a
            // retry) is a new item: its title, plot and chapters again.
            itemWatch = play.player.publisher(for: \.currentItem).receive(on: RunLoop.main).sink { [weak self] _ in
                self?.metadataFor = nil
                self?.refresh()
            }
            refresh()
        }

        func detach() {
            timer?.invalidate()
            timer = nil
            itemWatch = nil
        }

        // ------------------------------------------------------------ building

        private func refresh() {
            guard let vc, let w = play.watch else { return }
            setMetadata(w)
            let skip = play.segment.flatMap { s in PlayerChoices.skipLabel(s.kind).map { (s, $0) } }
            // Not the delay: it changes while its menu is open, and a
            // rebuild would close the menu under the remote.
            let signature = [w.ticket, play.online.map { String($0.id) }.joined(separator: ","), "\(String(describing: play.subtitle))",
                             "\(play.audio ?? -1)", "\(play.speed)", "\(play.canGoNext)", skip?.1 ?? "", play.upNext == nil ? "" : "next",
                             "\(play.subtitle != nil)"].joined(separator: "|")
            guard signature != built else { return }
            built = signature
            vc.transportBarCustomMenuItems = menus(w)
            var actions: [UIAction] = []
            if play.upNext != nil {
                actions.append(UIAction(title: "Play Next Episode", image: UIImage(systemName: "forward.end.fill")) { [weak self] _ in
                    self?.play.playNextNow()
                })
                actions.append(UIAction(title: "Cancel") { [weak self] _ in self?.play.cancelUpNext() })
            } else if let skip {
                let end = skip.0.endS
                actions.append(UIAction(title: skip.1, image: UIImage(systemName: "forward.fill")) { [weak self] _ in
                    self?.play.seek(to: end)
                })
            }
            vc.contextualActions = actions
        }

        private func menus(_ w: WatchOut) -> [UIMenuElement] {
            var out: [UIMenuElement] = []

            // Subtitles.
            let subs = PlayerChoices.subtitles(w, online: play.online, current: play.subtitle)
            var subItems: [UIMenuElement] = [UIMenu(options: .displayInline, children: subs.map { c in
                UIAction(title: c.label, subtitle: c.detail, state: c.selected ? .on : .off) { [weak self] _ in
                    self?.play.chooseSubtitle(c.value)
                }
            })]
            var tools: [UIMenuElement] = []
            if play.subtitle != nil {
                // The delay in the menu itself, kept open while Earlier and
                // Later are pressed (the lines behind it move at once). A
                // panel of the app's own over the player couldn't take the
                // remote's focus from it. The value shown is the one when
                // the menu was opened; the lines show the change.
                let step = PlayerModel.delayStep
                let delay = UIMenu(title: "Delay", image: UIImage(systemName: "timer"), children: [
                    UIAction(title: "Earlier", subtitle: "\u{2212}0.1 s", image: UIImage(systemName: "minus"), attributes: .keepsMenuPresented) { [weak self] _ in
                        self?.play.shiftDelay(-step)
                    },
                    UIAction(title: "Later", subtitle: "+0.1 s", image: UIImage(systemName: "plus"), attributes: .keepsMenuPresented) { [weak self] _ in
                        self?.play.shiftDelay(step)
                    },
                    UIAction(title: "Reset", attributes: .keepsMenuPresented) { [weak self] _ in
                        guard let self else { return }
                        self.play.shiftDelay(-self.play.delay)
                    },
                ])
                delay.subtitle = Words.signedSeconds(play.delay)
                tools.append(delay)
            }
            if w.subtitleSearch {
                tools.append(UIAction(title: "Download Subtitles", image: UIImage(systemName: "arrow.down.circle")) { [weak self] _ in
                    self?.downloadSubtitles()
                })
            }
            if !tools.isEmpty { subItems.append(UIMenu(options: .displayInline, children: tools)) }
            out.append(UIMenu(title: "Subtitles", image: UIImage(systemName: "captions.bubble"), identifier: UIMenu.Identifier("mn.subtitles"), children: subItems))

            // Audio, for a converted stream (the file's own tracks are in
            // the player's own Audio menu).
            if w.isHLS {
                let audio = PlayerChoices.audio(w, current: play.audio)
                if !audio.isEmpty {
                    out.append(UIMenu(title: "Audio", image: UIImage(systemName: "speaker.wave.2"), identifier: UIMenu.Identifier("mn.audio"), children: audio.map { c in
                        UIAction(title: c.label, subtitle: c.detail, state: c.selected ? .on : .off) { [weak self] _ in
                            self?.play.chooseAudio(c.value)
                        }
                    }))
                }
            }

            // Speed.
            out.append(UIMenu(title: "Speed", image: UIImage(systemName: "gauge.with.dots.needle.67percent"), identifier: UIMenu.Identifier("mn.speed"),
                              children: PlayerChoices.speeds(PlayerModel.speeds, current: play.speed).map { c in
                UIAction(title: c.label, state: c.selected ? .on : .off) { [weak self] _ in self?.play.chooseSpeed(c.value) }
            }))

            // The next episode.
            if play.canGoNext {
                out.append(UIAction(title: "Next Episode", image: UIImage(systemName: "forward.end.fill")) { [weak self] _ in
                    self?.play.playNextNow()
                })
            }
            return out
        }

        /// The info panel's words, picture and chapters, once per stream.
        private func setMetadata(_ w: WatchOut) {
            guard let item = play.player.currentItem, metadataFor != w.ticket + "|\(play.info != nil)|\(play.episodeInfo != nil)" else { return }
            metadataFor = w.ticket + "|\(play.info != nil)|\(play.episodeInfo != nil)"
            let lines = Words.titleLines(w.title)
            var meta: [AVMetadataItem] = []
            meta.append(Self.item(.commonIdentifierTitle, lines.episode.map { "\(lines.code ?? "") · \(play.episodeInfo?.name ?? $0)" } ?? lines.title))
            if lines.episode != nil { meta.append(Self.item(.iTunesMetadataTrackSubTitle, lines.title)) }
            if let plot = play.episodeInfo?.overview ?? play.info?.overview, !plot.isEmpty {
                meta.append(Self.item(.commonIdentifierDescription, plot))
            }
            if let genres = play.info?.genres, !genres.isEmpty {
                meta.append(Self.item(.quickTimeMetadataGenre, genres.prefix(3).joined(separator: ", ")))
            }
            item.externalMetadata = meta
            item.navigationMarkerGroups = chapters(w, item)
            if let vc, play.info != nil {
                vc.customInfoViewControllers = [UIHostingController(rootView: DetailsTab(play: play))].map { h in
                    h.title = "Details"
                    h.preferredContentSize = CGSize(width: 1500, height: 360)
                    return h
                }
            }
            loadArtwork(item)
        }

        /// The film's chapters for the info panel's Chapters tab.
        private func chapters(_ w: WatchOut, _ item: AVPlayerItem) -> [AVNavigationMarkersGroup] {
            let list = PlayerChoices.chapters(w, position: 0)
            guard list.count > 1 else { return [] }
            let ends = list.dropFirst().map(\.value) + [w.durationS > 0 ? w.durationS : (list.last?.value ?? 0) + 1]
            let markers = zip(list, ends).map { c, end in
                AVTimedMetadataGroup(items: [Self.item(.commonIdentifierTitle, c.label)],
                                     timeRange: CMTimeRange(start: CMTime(seconds: c.value, preferredTimescale: 600),
                                                            end: CMTime(seconds: max(end, c.value + 1), preferredTimescale: 600)))
            }
            return [AVNavigationMarkersGroup(title: nil, timedNavigationMarkers: markers)]
        }

        /// The poster in the info panel, fetched once.
        private func loadArtwork(_ item: AVPlayerItem) {
            guard let url = play.posterURL else { return }
            Task { [weak item] in
                guard let (data, _) = try? await URLSession.shared.data(from: url), let item else { return }
                let art = AVMutableMetadataItem()
                art.identifier = .commonIdentifierArtwork
                art.value = data as NSData
                art.dataType = kCMMetadataBaseDataType_JPEG as String
                art.extendedLanguageTag = "und"
                item.externalMetadata.append(art)
            }
        }

        private static func item(_ id: AVMetadataIdentifier, _ value: String) -> AVMetadataItem {
            let m = AVMutableMetadataItem()
            m.identifier = id
            m.value = value as NSString
            m.extendedLanguageTag = "und"
            return m
        }

        // ------------------------------------------------------------ delegate

        /// The lines rise above the transport bar while it shows.
        nonisolated func playerViewController(_ playerViewController: AVPlayerViewController,
                                              willTransitionToVisibilityOfTransportBar visible: Bool,
                                              with coordinator: AVPlayerViewControllerAnimationCoordinator) {
            MainActor.assumeIsolated {
                let lift = lines
                coordinator.addCoordinatedAnimations({ lift.raised = visible }, completion: nil)
            }
        }
    }
}

/// The subtitle lines over the picture, chosen by PlayerModel from the
/// player's own clock (with the delay), under the controls.
struct SubtitleLayer: View {
    let play: PlayerModel
    let lift: Lift

    /// Whether the transport bar shows (the lines sit above it then).
    @MainActor @Observable final class Lift { var raised = false }

    var body: some View {
        VStack {
            lines(play.cues.filter(\.top)).padding(.top, 60)
            Spacer()
            lines(play.cues.filter { !$0.top })
                .padding(.bottom, lift.raised ? 260 : 70)
                .animation(.easeInOut(duration: 0.3), value: lift.raised)
        }
        .frame(maxWidth: .infinity)
        .padding(.horizontal, 160)
    }

    @ViewBuilder private func lines(_ cs: [Cue]) -> some View {
        if !cs.isEmpty {
            VStack(spacing: 4) {
                ForEach(Array(cs.enumerated()), id: \.offset) { _, c in
                    c.runs.reduce(Text("")) { acc, r in
                        var t = Text(r.text)
                        if r.italic { t = t.italic() }
                        if r.bold { t = t.bold() }
                        return acc + t
                    }
                }
            }
            // Sized for a sofa's distance: about a twentieth of the
            // picture's height, as a TV's own subtitles are.
            .font(.system(size: 52, weight: .semibold))
            .foregroundStyle(.white)
            .multilineTextAlignment(.center)
            .shadow(color: .black.opacity(0.95), radius: 3, x: 0, y: 2)
            .shadow(color: .black.opacity(0.6), radius: 10)
        }
    }
}

/// The info panel's Details tab: the cast, and the stream as it plays.
struct DetailsTab: View {
    let play: PlayerModel

    var body: some View {
        HStack(alignment: .top, spacing: 80) {
            if let cast = play.info?.cast, !cast.isEmpty {
                VStack(alignment: .leading, spacing: 8) {
                    Text("Cast").font(.headline)
                    ForEach(Array(cast.prefix(6).enumerated()), id: \.offset) { _, c in
                        HStack {
                            Text(c.name ?? "")
                            if let ch = c.character, !ch.isEmpty { Text(ch).foregroundStyle(.secondary) }
                        }
                        .font(.callout)
                    }
                }
            }
            VStack(alignment: .leading, spacing: 8) {
                Text("Playing").font(.headline)
                Text(play.watch?.isHLS == true ? "Converted stream (HLS)" : "The file as it is").font(.callout)
                if !play.videoBadges.isEmpty { Text(play.videoBadges.joined(separator: " · ")).font(.callout) }
                if let a = play.audioBadge { Text(a).font(.callout) }
                if let s = play.subtitleName { Text("Subtitles: \(s)").font(.callout) }
            }
        }
        .padding(40)
        .frame(maxWidth: .infinity, alignment: .leading)
        // The info panel is dark glass: light words, whatever the hosting
        // controller would pick by itself (it drew them dark grey).
        .foregroundStyle(.white)
        .environment(\.colorScheme, .dark)
    }
}
