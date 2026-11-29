import SwiftUI
import MovieNightKit
import MovieNightPlayback

/// The player's menus, as sheets: the film plays on behind them.
struct PlayerMenuSheet: View {
    @Environment(\.dismiss) private var dismiss
    let play: PlayerModel
    let menu: PlayerMenu

    var body: some View {
        NavigationStack {
            Group {
                switch menu {
                case .subtitles: SubtitleMenu(play: play, close: { dismiss() })
                case .audio: audioMenu
                case .chapters: chaptersMenu
                case .speed: speedMenu
                case .info: InfoMenu(play: play)
                }
            }
            .navigationBarTitleDisplayMode(.inline)
            .toolbar { ToolbarItem(placement: .confirmationAction) { Button("Done") { dismiss() } } }
        }
        .presentationDetents([.medium, .large])
        .presentationBackground(.regularMaterial)
        .preferredColorScheme(.dark)
    }

    private var audioMenu: some View {
        List(play.watch?.audio ?? []) { t in
            Button {
                play.chooseAudio(t.index)
                dismiss()
            } label: {
                menuRow(Words.trackLabel(t.label), detail: [Words.audioCodecName(t.codec), Words.channels(t.channels)].compactMap { $0 }.joined(separator: " "),
                    on: play.audio == t.index)
            }
        }
        .buttonStyle(.plain)
        .navigationTitle("Audio")
    }

    private var chaptersMenu: some View {
        List(Array((play.watch?.chapters ?? []).enumerated()), id: \.offset) { i, c in
            Button {
                play.seek(to: c.startS)
                dismiss()
            } label: {
                let current = (play.watch?.chapters.lastIndex { $0.startS <= play.position }) == i
                menuRow(c.name.isEmpty ? "Chapter \(i + 1)" : c.name, detail: Words.clock(c.startS), on: current)
            }
        }
        .buttonStyle(.plain)
        .navigationTitle("Chapters")
    }

    private var speedMenu: some View {
        List(PlayerModel.speeds, id: \.self) { x in
            Button {
                play.chooseSpeed(x)
                dismiss()
            } label: {
                menuRow(x == 1 ? "Normal" : "\(x.formatted())×", detail: nil, on: play.speed == x)
            }
        }
        .buttonStyle(.plain)
        .navigationTitle("Speed")
    }
}

/// A menu row with a tick for the one in use.
func menuRow(_ title: String, detail: String?, on: Bool) -> some View {
    HStack {
        VStack(alignment: .leading, spacing: 2) {
            Text(title).foregroundStyle(.primary)
            if let detail, !detail.isEmpty { Text(detail).font(.caption).foregroundStyle(.secondary) }
        }
        Spacer()
        if on { Image(systemName: "checkmark").fontWeight(.semibold).foregroundStyle(Color.accentColor) }
    }
    .contentShape(Rectangle())
    .accessibilityAddTraits(on ? .isSelected : [])
}

/// Subtitles: off, the file's tracks, those found online (each removable),
/// the delay by tenths of a second, and Download subtitles.
struct SubtitleMenu: View {
    @Environment(\.dismiss) private var dismiss
    let play: PlayerModel
    /// Closes the whole menu (a subtitle downloaded shows at once).
    let close: () -> Void

    var body: some View {
        List {
            Section {
                Button { play.chooseSubtitle(nil); dismiss() } label: { menuRow("Off", detail: nil, on: play.subtitle == nil) }
                    .accessibilityIdentifier("sub-off")
                ForEach(play.watch?.subtitles ?? []) { t in
                    Button { play.chooseSubtitle(.track(t.index)); dismiss() } label: {
                        menuRow(Words.trackLabel(t.label), detail: [t.forced ? "Forced" : nil, t.hearingImpaired ? "HI" : nil, t.url == nil ? "Burnt in" : nil, t.external ? "File" : nil]
                            .compactMap { $0 }.joined(separator: " · "), on: play.subtitle == .track(t.index))
                    }
                    .accessibilityIdentifier("sub-track-\(t.index)")
                }
                ForEach(play.online) { o in
                    Button { play.chooseSubtitle(.online(o.id)); dismiss() } label: {
                        menuRow(o.label, detail: [o.source, o.hearingImpaired ? "HI" : nil].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " · "), on: play.subtitle == .online(o.id))
                    }
                    .swipeActions {
                        if o.canRemove { Button("Remove", role: .destructive) { Task { await play.remove(o) } } }
                    }
                    .contextMenu {
                        if o.canRemove { Button(role: .destructive) { Task { await play.remove(o) } } label: { Label("Remove for everyone", systemImage: "trash") } }
                    }
                    .accessibilityIdentifier("sub-online-\(o.id)")
                }
            }
            if play.subtitle != nil {
                Section("Delay") {
                    HStack {
                        Button { play.shiftDelay(-PlayerModel.delayStep) } label: { Image(systemName: "minus").frame(width: 44, height: 36) }
                            .buttonStyle(.bordered).accessibilityLabel("Earlier").accessibilityIdentifier("sub-delay-minus")
                        Spacer()
                        Text(Words.signedSeconds(play.delay)).font(.headline).monospacedDigit().accessibilityIdentifier("sub-delay")
                        Spacer()
                        Button { play.shiftDelay(PlayerModel.delayStep) } label: { Image(systemName: "plus").frame(width: 44, height: 36) }
                            .buttonStyle(.bordered).accessibilityLabel("Later").accessibilityIdentifier("sub-delay-plus")
                    }
                    if play.delay != 0 { Button("Reset") { play.shiftDelay(-play.delay) } }
                }
            }
            if play.watch?.subtitleSearch == true {
                Section {
                    NavigationLink { SubtitleSearchView(play: play, close: close) } label: { Label("Download subtitles", systemImage: "arrow.down.circle") }
                        .accessibilityIdentifier("sub-download")
                }
            }
        }
        .buttonStyle(.plain)
        .navigationTitle("Subtitles")
    }
}

/// Download subtitles, as on the website and the TV: the profile's
/// language (or another), the results best first (Match, HI and MT marked),
/// machine-translated ones only on request. A pick shows at once while the
/// film plays on, and is kept as a track of the file for the household.
struct SubtitleSearchView: View {
    let play: PlayerModel
    let close: () -> Void

    var body: some View {
        List {
            if let langs = play.languages?.languages, !langs.isEmpty {
                Picker("Language", selection: Binding(get: { play.language }, set: { play.chooseLanguage($0) })) {
                    ForEach(langs) { Text($0.name).tag($0.code) }
                }
            }
            if play.searching {
                HStack { ProgressView(); Text("Searching").foregroundStyle(.secondary) }
            } else if let f = play.found {
                ForEach(f.notes, id: \.self) { Text($0).font(.footnote).foregroundStyle(.secondary) }
                ForEach(f.results) { r in
                    Button {
                        Task { if await play.pick(r) { close() } }
                    } label: {
                        VStack(alignment: .leading, spacing: 4) {
                            Text(r.release.isEmpty ? r.sourceLabel : r.release).font(.subheadline).foregroundStyle(.primary).lineLimit(2)
                            HStack(spacing: 6) {
                                if r.hashMatch { Badge(text: "Match") }
                                if r.hearingImpaired { Badge(text: "HI") }
                                if r.machineTranslated { Badge(text: "MT") }
                                Text([r.sourceLabel, r.downloads > 0 ? "\(r.downloads.formatted()) downloads" : nil].compactMap { $0 }.joined(separator: " · "))
                                    .font(.caption).foregroundStyle(.secondary)
                            }
                        }
                    }
                    .disabled(!r.available || play.picking)
                    .accessibilityIdentifier("sub-result")
                }
                if f.results.isEmpty && f.notes.isEmpty { Text("Nothing found").foregroundStyle(.secondary) }
                if f.hidden > 0 && !play.machine {
                    Button("Show \(f.hidden) machine-translated") { play.showMachine() }
                }
            }
        }
        .overlay { if play.picking { ProgressView().controlSize(.large) } }
        .buttonStyle(.plain)
        .navigationTitle("Download subtitles")
        .onAppear { play.openSearch() }
    }
}

/// The info screen: plot, cast, and the file as it plays.
struct InfoMenu: View {
    let play: PlayerModel

    var body: some View {
        List {
            if let d = play.info {
                Section {
                    Text(d.title).font(.title3.weight(.bold))
                    if let o = play.episodeInfo?.overview ?? d.overview, !o.isEmpty { Text(o).font(.callout) }
                }
                if !d.cast.isEmpty {
                    Section("Cast") {
                        ForEach(Array(d.cast.prefix(12).enumerated()), id: \.offset) { _, c in
                            LabeledContent(c.name ?? "", value: c.character ?? "")
                        }
                    }
                }
            }
            Section("Playing") {
                LabeledContent("Stream", value: play.watch?.isHLS == true ? "HLS" : "The file as it is")
                if !play.videoBadges.isEmpty { LabeledContent("Picture", value: play.videoBadges.joined(separator: " · ")) }
                if let a = play.audioBadge { LabeledContent("Sound", value: a) }
                if let s = play.subtitleName { LabeledContent("Subtitles", value: s) }
            }
        }
        .navigationTitle("Info")
    }
}
