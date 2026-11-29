import SwiftUI
import MovieNightKit
import MovieNightPlayback

/// The menus the controls open, as sheets over the picture.
enum PlayerMenu: String, Identifiable {
    case subtitles, audio, chapters, speed, info
    var id: String { rawValue }
}

/// The controls over the picture: the top bar (close, AirPlay, picture in
/// picture) and the bottom panel, in the TV app's look adapted to touch.
struct PlayerControls: View {
    @Environment(AppModel.self) private var model
    let play: PlayerModel
    @Binding var scrub: Double?
    @Binding var menu: PlayerMenu?
    let close: () -> Void
    let pip: PiPState
    let touched: () -> Void
    @Binding var panelHeight: CGFloat

    var body: some View {
        VStack(spacing: 0) {
            topBar
            Spacer()
            panel
        }
        .foregroundStyle(.white)
    }

    private var topBar: some View {
        HStack(spacing: 6) {
            Button(action: close) { Image(systemName: "chevron.down").font(.title3.weight(.semibold)).frame(width: 44, height: 44) }
                .accessibilityLabel("Close")
                .accessibilityIdentifier("player-close")
            Spacer()
            AirPlayButton().frame(width: 44, height: 44)
                .accessibilityLabel("AirPlay")
            if pip.possible {
                Button { pip.toggle() } label: { Image(systemName: pip.active ? "pip.exit" : "pip.enter").font(.title3).frame(width: 44, height: 44) }
                    .accessibilityLabel("Picture in picture")
                    .accessibilityIdentifier("player-pip")
            }
        }
        .padding(.horizontal, 12)
        .padding(.top, 6)
        .background(LinearGradient(colors: [.black.opacity(0.55), .clear], startPoint: .top, endPoint: .bottom).ignoresSafeArea())
    }

    private var panel: some View {
        VStack(alignment: .leading, spacing: 12) {
            heading
            SeekBar(play: play, scrub: $scrub, touched: touched)
            buttons
        }
        .padding(.horizontal, 24)
        .padding(.top, 44)
        .padding(.bottom, 14)
        .onGeometryChange(for: CGFloat.self) { $0.size.height - 30 } action: { panelHeight = $0 }
        .background(
            LinearGradient(stops: [.init(color: .clear, location: 0), .init(color: .black.opacity(0.65), location: 0.3), .init(color: .black.opacity(0.92), location: 1)],
                           startPoint: .top, endPoint: .bottom)
                .ignoresSafeArea()
        )
    }

    private var heading: some View {
        let w = play.watch
        let lines = Words.titleLines(w?.title ?? "")
        let sub: String = {
            if let code = lines.code {
                return [code.replacingOccurrences(of: "E", with: " E"), play.episodeInfo?.name ?? lines.episode].compactMap { $0 }.joined(separator: " · ")
            }
            return [w?.year.map(String.init), Words.runtime(play.info?.runtime), play.info?.certification].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " · ")
        }()
        let text = VStack(alignment: .leading, spacing: 4) {
            Text(lines.title).font(.title3.weight(.heavy)).lineLimit(1)
                .accessibilityIdentifier("player-title")
            if !sub.isEmpty { Text(sub).font(.subheadline.weight(.semibold)).foregroundStyle(.white.opacity(0.8)).lineLimit(1) }
            if play.paused, let plot = play.episodeInfo?.overview ?? play.info?.overview, !plot.isEmpty {
                Text(plot).font(.footnote).foregroundStyle(.white.opacity(0.8)).lineLimit(2).frame(maxWidth: 560, alignment: .leading)
            }
            badges.fixedSize()
        }
        // Wide (a phone on its side): art, text and the clock in a row.
        // Narrow (upright, split view): the clock goes under the text, so the
        // badges keep their whole words.
        return ViewThatFits(in: .horizontal) {
            HStack(alignment: .bottom, spacing: 14) {
                art
                text
                Spacer(minLength: 10)
                ClockView(play: play)
            }
            HStack(alignment: .top, spacing: 12) {
                art
                VStack(alignment: .leading, spacing: 8) {
                    text
                    ClockView(play: play, inline: true)
                }
            }
        }
    }

    @ViewBuilder private var art: some View {
        if let still = play.episodeInfo?.still {
            RemoteImage(path: still, size: "w300", width: 120).frame(width: 112, height: 63).clipShape(RoundedRectangle(cornerRadius: 7))
        } else if let poster = play.info?.poster {
            RemoteImage(path: poster, size: "w185", width: 50).frame(width: 46, height: 69).clipShape(RoundedRectangle(cornerRadius: 6))
        }
    }

    private var badges: some View {
        HStack(spacing: 6) {
            ForEach(play.videoBadges, id: \.self) { Badge(text: $0) }
            if let a = play.audioBadge, !a.isEmpty { Badge(text: a) }
            if let s = play.subtitleName { Badge(text: s, symbol: "captions.bubble") }
            if play.speed != 1 { Badge(text: "\(play.speed.formatted())×") }
        }
    }

    /// The controls: one row in landscape; on a narrow screen (a phone held
    /// upright, an iPad in split view) the menus move to a second row.
    private var buttons: some View {
        ViewThatFits(in: .horizontal) {
            HStack(spacing: 10) { transport; Spacer(); menus }
            VStack(alignment: .leading, spacing: 10) {
                HStack(spacing: 10) { transport; Spacer() }
                HStack(spacing: 10) { menus; Spacer() }
            }
        }
    }

    private var transport: some View {
        HStack(spacing: 10) {
            round("gobackward.10", "Back 10 seconds", "player-back10") { play.jump(-10) }
            Button { play.toggle(); touched() } label: {
                Image(systemName: play.ended ? "arrow.counterclockwise" : (play.paused ? "play.fill" : "pause.fill"))
                    .font(.title.weight(.semibold)).frame(width: 60, height: 52)
                    .background(.white.opacity(0.18), in: Capsule())
            }
            .accessibilityLabel(play.paused ? "Play" : "Pause")
            .accessibilityIdentifier("player-toggle")
            round("goforward.10", "Forward 10 seconds", "player-fwd10") { play.jump(10) }
        }
    }

    private var menus: some View {
        HStack(spacing: 10) {
            round("captions.bubble", "Subtitles", "player-subs") { menu = .subtitles }
            if (play.watch?.audio.count ?? 0) > 1 { round("waveform", "Audio", "player-audio") { menu = .audio } }
            if !(play.watch?.chapters.isEmpty ?? true) { round("list.bullet", "Chapters", "player-chapters") { menu = .chapters } }
            round("gauge.with.dots.needle.33percent", "Speed", "player-speed") { menu = .speed }
            round("info.circle", "Info", "player-info") { menu = .info }
            if let n = play.next {
                round("forward.end", "Next: S\(n.season) E\(n.episode)", "player-next") { menu = nil; play.playNextNow() }
            }
        }
    }

    private func round(_ symbol: String, _ label: String, _ id: String, _ action: @escaping () -> Void) -> some View {
        Button { action(); touched() } label: {
            Image(systemName: symbol).font(.title3.weight(.medium)).frame(width: 46, height: 46)
                .background(.white.opacity(0.12), in: Circle())
        }
        .accessibilityLabel(label)
        .accessibilityIdentifier(id)
    }
}

/// A small outlined label: 4K, HDR10, Dolby Digital+ 5.1, English.
struct Badge: View {
    let text: String
    var symbol: String? = nil

    var body: some View {
        HStack(spacing: 4) {
            if let symbol { Image(systemName: symbol).font(.caption2.weight(.bold)) }
            Text(text).font(.caption.weight(.bold)).lineLimit(1)
        }
        .padding(.horizontal, 7).padding(.vertical, 3)
        .overlay(RoundedRectangle(cornerRadius: 5).stroke(.white.opacity(0.45), lineWidth: 1.2))
    }
}

/// The wall clock and when the film ends at this speed.
struct ClockView: View {
    let play: PlayerModel
    /// One line ("21:05 · Ends at 22:48") under the title on a narrow screen.
    var inline = false

    var body: some View {
        TimelineView(.periodic(from: .now, by: 1)) { ctx in
            if inline {
                let left = max(0, play.duration - play.position) / Double(max(0.1, play.speed))
                Text(ctx.date.formatted(date: .omitted, time: .shortened)
                     + (play.duration > 0 ? " · Ends at " + ctx.date.addingTimeInterval(left).formatted(date: .omitted, time: .shortened) : ""))
                    .font(.subheadline.weight(.semibold)).foregroundStyle(.white.opacity(0.8)).monospacedDigit()
            } else {
            VStack(alignment: .trailing, spacing: 2) {
                Text(ctx.date.formatted(date: .omitted, time: .shortened)).font(.title3.weight(.bold)).monospacedDigit()
                if play.duration > 0 {
                    let left = max(0, play.duration - play.position) / Double(max(0.1, play.speed))
                    Text("Ends at " + ctx.date.addingTimeInterval(left).formatted(date: .omitted, time: .shortened))
                        .font(.subheadline.weight(.semibold)).foregroundStyle(.white.opacity(0.8))
                        .accessibilityIdentifier("player-ends")
                }
            }
            }
        }
    }
}

/// Elapsed, the bar and what is left. Dragging anywhere on the bar moves a
/// preview of where the seek lands (its time and chapter in a bubble); the
/// exact seek happens on release. A tap seeks there at once.
struct SeekBar: View {
    let play: PlayerModel
    @Binding var scrub: Double?
    let touched: () -> Void

    var body: some View {
        let d = play.duration
        let at = scrub ?? play.position
        HStack(spacing: 12) {
            Text(Words.clock(at)).font(.subheadline.weight(.bold)).monospacedDigit().frame(minWidth: 56, alignment: .leading)
                .accessibilityIdentifier("player-time")
            GeometryReader { g in
                let w = g.size.width
                let share: (Double) -> CGFloat = { d > 0 ? CGFloat(min(1, max(0, $0 / d))) * w : 0 }
                ZStack(alignment: .leading) {
                    Capsule().fill(.white.opacity(0.25)).frame(height: scrub == nil ? 5 : 8)
                    Capsule().fill(.white.opacity(0.25)).frame(width: share(play.loaded), height: scrub == nil ? 5 : 8)
                    Capsule().fill(Color.accentColor).frame(width: share(at), height: scrub == nil ? 5 : 8)
                    ForEach(Array((play.watch?.chapters ?? []).filter { $0.startS > 1 && $0.startS < d - 1 }.enumerated()), id: \.offset) { _, c in
                        Rectangle().fill(.white.opacity(0.85)).frame(width: 2, height: scrub == nil ? 5 : 8).offset(x: share(c.startS) - 1)
                    }
                    Circle().fill(scrub == nil ? Color.accentColor : .white).frame(width: scrub == nil ? 14 : 22, height: scrub == nil ? 14 : 22)
                        .offset(x: share(at) - (scrub == nil ? 7 : 11))
                        .shadow(radius: 3)
                    if let s = scrub { bubble(s, x: share(s), width: w) }
                }
                .frame(height: 44)
                .contentShape(Rectangle())
                .gesture(
                    DragGesture(minimumDistance: 0)
                        .onChanged { v in
                            guard d > 0 else { return }
                            if scrub == nil { UIImpactFeedbackGenerator(style: .light).impactOccurred() }
                            scrub = min(d, max(0, Double(v.location.x / w) * d))
                            touched()
                        }
                        .onEnded { _ in
                            if let s = scrub { play.seek(to: s) }
                            scrub = nil
                            touched()
                        }
                )
            }
            .frame(height: 44)
            .accessibilityElement()
            .accessibilityLabel("Position")
            .accessibilityValue("\(Words.clock(at)) of \(Words.clock(d))")
            .accessibilityAdjustableAction { dir in
                play.jump(dir == .increment ? 10 : -10)
            }
            .accessibilityIdentifier("player-seek")
            Text(d > 0 ? "\u{2212}" + Words.clock(max(0, d - at)) : "--:--").font(.subheadline.weight(.bold)).monospacedDigit()
                .frame(minWidth: 64, alignment: .trailing)
        }
    }

    private func bubble(_ s: Double, x: CGFloat, width: CGFloat) -> some View {
        let chapter = play.watch?.chapters.last { $0.startS <= s }?.name
        return VStack(spacing: 2) {
            Text(Words.clock(s)).font(.headline.weight(.heavy)).monospacedDigit()
            if let chapter, !chapter.isEmpty { Text(chapter).font(.caption).lineLimit(1).foregroundStyle(.white.opacity(0.8)) }
        }
        .padding(.horizontal, 12).padding(.vertical, 7)
        .frame(width: 140)
        .background(.black.opacity(0.85), in: RoundedRectangle(cornerRadius: 10))
        .overlay(RoundedRectangle(cornerRadius: 10).stroke(.white, lineWidth: 1.2))
        .offset(x: min(max(0, x - 70), max(0, width - 140)), y: -56)
        .accessibilityIdentifier("player-preview")
    }
}
