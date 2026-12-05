import AVKit
import SwiftUI
import MovieNightKit
import MovieNightPlayback

/// The player, full screen over the app: tvOS's own player on the iPhone
/// app's engine (SystemPlayer), and what sits above it: the Up next card at
/// an episode's credits, the subtitle delay panel, Download Subtitles, a
/// short notice ("English · OpenSubtitles") and the failure, if any.
///
/// Up next: at the credits (the server's mark) or 30 s before the end, the
/// card counts 10 s down while the episode plays, then the next one starts
/// here in the same player (Play Next Episode at once, Cancel lets this one
/// end). Menu leaves the player (the first press hides the controls).
struct PlayerScreen: View {
    @Environment(TVModel.self) private var model
    @Environment(\.dismiss) private var dismiss
    let request: PlayRequest
    @State private var play: PlayerModel?
    @State private var searching = false
    @State private var delayShown = false

    var body: some View {
        ZStack {
            Color.black.ignoresSafeArea()
            if let play {
                SystemPlayer(play: play, downloadSubtitles: { searching = true }, delay: { delayShown = true })
                    .ignoresSafeArea()
                    // A new episode gets a player of its own (fresh menus and metadata).
                    .id(ObjectIdentifier(play))
                if let n = play.upNext { UpNextCard(play: play, next: n) }
                if delayShown { DelayPanel(play: play) { delayShown = false } }
                if let n = play.notice { NoticeView(text: n) { play.notice = nil } }
                if case let .failed(message) = play.phase { failed(message) }
                #if E2E
                // Test builds: the exact position and the line on screen,
                // for the walkthrough's checks (it moves, ±10 s, the delay).
                VStack(alignment: .leading) {
                    Text(String(format: "%.2f", play.position)).accessibilityIdentifier("player-exact")
                    Text(play.cues.map(\.plainText).joined(separator: " ")).accessibilityIdentifier("player-cue-text")
                    Text(String(format: "%.1f", play.delay)).accessibilityIdentifier("player-delay")
                    Text(play.upNext.map { PlayerChoices.upNextLine($0, left: play.upNextLeft) } ?? "").accessibilityIdentifier("upnext-countdown")
                    Text(play.watch.map { "S\($0.season ?? 0)E\($0.episode ?? 0)" } ?? "").accessibilityIdentifier("player-episode")
                }
                .font(.system(size: 8)).foregroundStyle(.white.opacity(0.05))
                .allowsHitTesting(false)
                .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
                #endif
            } else {
                ProgressView()
            }
        }
        .task { open(request) }
        .onChange(of: play?.goNext) { _, n in
            guard let n else { return }
            // The next episode in the same player: from where it stopped,
            // as Play on its row would.
            play?.close()
            open(PlayRequest(media: request.media, tmdbId: request.tmdbId, season: n.season, episode: n.episode))
        }
        .onDisappear { play?.close() }
        .sheet(isPresented: $searching) {
            if let play { SubtitleSearchSheet(play: play) }
        }
    }

    private func open(_ r: PlayRequest) {
        let p = PlayerModel(api: model.api, request: r)
        play = p
        Task { await p.start() }
    }

    private func failed(_ message: String) -> some View {
        VStack(spacing: 40) {
            Image(systemName: "exclamationmark.triangle").font(.system(size: 80))
            Text(message).font(.title3).multilineTextAlignment(.center)
            Button("Close") { dismiss() }
                .accessibilityIdentifier("player-close")
        }
        .padding(80)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .background(.black.opacity(0.85))
    }
}

/// The Up next card, top right: the next episode's still, its number and
/// name, and the countdown. Its buttons are the player's own (Play Next
/// Episode, Cancel), where the remote's focus already is.
struct UpNextCard: View {
    let play: PlayerModel
    let next: WatchNext

    var body: some View {
        HStack(spacing: 30) {
            TVImage(path: play.upNextStill, size: "w300", width: 320)
                .frame(width: 320, height: 180)
                .clipShape(RoundedRectangle(cornerRadius: 16, style: .continuous))
            VStack(alignment: .leading, spacing: 8) {
                Text("Up Next").font(.caption.weight(.heavy)).foregroundStyle(Color.accentColor)
                Text(next.title).font(.headline).lineLimit(2)
                Text(PlayerChoices.upNextLine(next, left: play.upNextLeft)).font(.callout).foregroundStyle(.secondary).monospacedDigit()
            }
            .frame(width: 440, alignment: .leading)
        }
        .padding(28)
        .background(.regularMaterial, in: RoundedRectangle(cornerRadius: 28, style: .continuous))
        .padding(.top, 60).padding(.trailing, 80)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topTrailing)
        .allowsHitTesting(false)
        .transition(.move(edge: .trailing).combined(with: .opacity))
        .accessibilityElement(children: .combine)
        .accessibilityIdentifier("upnext-card")
    }
}

/// The subtitle delay: Earlier and Later move the lines by a tenth of a
/// second while the film plays on (the lines show the change at once); a
/// subtitle found online keeps its delay on the server for every device,
/// the file's own tracks on this TV per title. Menu or Done closes it.
struct DelayPanel: View {
    let play: PlayerModel
    let close: () -> Void
    @FocusState private var focus: Int?

    var body: some View {
        HStack(spacing: 40) {
            Text("Subtitle Delay").font(.headline)
            Button { play.shiftDelay(-PlayerModel.delayStep) } label: { Label("Earlier", systemImage: "minus") }
                .focused($focus, equals: 0)
                .accessibilityIdentifier("delay-earlier")
            Text(Words.signedSeconds(play.delay)).font(.title3.weight(.semibold)).monospacedDigit().frame(width: 200)
                .accessibilityIdentifier("delay-value")
            Button { play.shiftDelay(PlayerModel.delayStep) } label: { Label("Later", systemImage: "plus") }
                .focused($focus, equals: 1)
                .accessibilityIdentifier("delay-later")
            if play.delay != 0 {
                Button("Reset") { play.shiftDelay(-play.delay) }
            }
            Button("Done", action: close).accessibilityIdentifier("delay-done")
        }
        .padding(36)
        .background(.regularMaterial, in: RoundedRectangle(cornerRadius: 30, style: .continuous))
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
        .padding(.top, 60)
        .focusSection()
        .onAppear { focus = 1 }
        .onExitCommand(perform: close)
    }
}

/// A short word over the picture for three seconds.
struct NoticeView: View {
    let text: String
    let done: () -> Void

    var body: some View {
        Text(text).font(.headline)
            .padding(.horizontal, 30).padding(.vertical, 16)
            .background(.regularMaterial, in: Capsule())
            .padding(.top, 60).padding(.leading, 80)
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
            .allowsHitTesting(false)
            .accessibilityIdentifier("player-notice")
            .task(id: text) {
                try? await Task.sleep(nanoseconds: 3_000_000_000)
                done()
            }
    }
}

/// Download Subtitles, as on the website, the phone and the Android TV:
/// the profile's language (or another), the results best first (Match, HI
/// and MT marked), machine-translated ones only on request. A pick shows at
/// once while the film plays on, and is kept for the household; one found
/// earlier can be removed for everyone by whoever added it.
struct SubtitleSearchSheet: View {
    @Environment(\.dismiss) private var dismiss
    let play: PlayerModel

    var body: some View {
        NavigationStack {
            List {
                if let langs = play.languages?.languages, !langs.isEmpty {
                    Section {
                        // A page of its own to pick from: tvOS's inline
                        // picker drew the hundred languages as an
                        // unreadable strip of letters.
                        Picker("Language", selection: Binding(get: { play.language }, set: { play.chooseLanguage($0) })) {
                            ForEach(langs) { Text($0.name).tag($0.code) }
                        }
                        .pickerStyle(.navigationLink)
                        .accessibilityIdentifier("sub-language")
                    } header: {
                        // Not the navigation title: the sheet is narrow
                        // and a large title was cut to "Download Subti...".
                        Text("Download Subtitles").font(.title3.weight(.bold)).foregroundStyle(.primary).textCase(nil)
                    }
                }
                Section {
                    if play.searching {
                        HStack(spacing: 20) { ProgressView(); Text("Searching").foregroundStyle(.secondary) }
                    } else if let f = play.found {
                        ForEach(f.notes, id: \.self) { Text($0).foregroundStyle(.secondary) }
                        ForEach(f.results) { r in
                            Button {
                                Task { if await play.pick(r) { dismiss() } }
                            } label: {
                                VStack(alignment: .leading, spacing: 6) {
                                    Text(r.release.isEmpty ? r.sourceLabel : r.release).lineLimit(2)
                                    Text(([r.hashMatch ? "Match" : nil, r.hearingImpaired ? "HI" : nil, r.machineTranslated ? "MT" : nil,
                                           r.sourceLabel, r.downloads > 0 ? "\(r.downloads.formatted()) downloads" : nil] as [String?])
                                        .compactMap { $0 }.joined(separator: " · "))
                                        .font(.caption).foregroundStyle(.secondary)
                                }
                            }
                            .disabled(!r.available || play.picking)
                            .accessibilityIdentifier("sub-result")
                        }
                        if f.results.isEmpty && f.notes.isEmpty { Text("Nothing found").foregroundStyle(.secondary) }
                        if f.hidden > 0 && !play.machine {
                            Button("Show \(f.hidden) Machine-Translated") { play.showMachine() }
                        }
                    }
                }
                let removable = play.online.filter(\.canRemove)
                if !removable.isEmpty {
                    Section("Found Earlier") {
                        ForEach(removable) { o in
                            Button(role: .destructive) { Task { await play.remove(o) } } label: {
                                Label("Remove \(o.label)", systemImage: "trash")
                            }
                        }
                    }
                }
            }
            .overlay { if play.picking { ProgressView() } }
        }
        .onAppear { play.openSearch() }
    }
}
