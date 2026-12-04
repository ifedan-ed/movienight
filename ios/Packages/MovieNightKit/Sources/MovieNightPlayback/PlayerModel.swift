import AVFoundation
import Combine
import MediaPlayer
import Observation
import UIKit
import MovieNightKit

/// One play of a title or episode: the watch API on one side, AVPlayer on
/// the other, and the state the screen draws.
///
/// The stream is what POST /watch gives, the same path the website's
/// player and the TV app use: the file as it is when this phone plays
/// everything in it (Caps), or HLS. The stream addresses carry their own
/// signed ticket, so AVPlayer fetches them with no token (and an AirPlay
/// receiver, which fetches them itself, can play them too).
///
/// Time: AVPlayer's position is the file's own time, for the file and for
/// the media service's HLS alike. AVPlayer places each HLS segment by the
/// timestamps inside it, not by the playlist's six-second grid (measured
/// with a clip whose frames carry their own number: MovieNightTests,
/// HLSClockTests), so subtitles, chapters, skip marks and the resume point
/// need no correction, after a pause, a seek or a fresh stream.
///
/// Seeking is exact (no tolerance either way): the picture lands on the
/// frame asked for, not the keyframe before it. While a seek is under way
/// the bar shows where it goes, so a second tap of +10 s adds to the first
/// rather than to the old position.
///
/// Text subtitles are drawn by the app (Subtitles.swift in MovieNightKit):
/// the file is fetched and parsed once, and the lines on screen are chosen
/// from the player's position 25 times a second, with the delay. A picture
/// subtitle in an HLS stream is burnt in by the server (a fresh stream from
/// the same second), as is another audio track of an HLS stream.
///
/// Reports (POST /watch/report): start once the picture moves, progress
/// every 10 s, pause, and stop when the player closes or the film ends; the
/// server records the watch at its end rule and keeps the resume point.
@MainActor
@Observable
public final class PlayerModel {
    public enum Phase: Equatable { case starting, playing, failed(String) }

    public let player = AVPlayer()
    public let api: API
    public let request: PlayRequest
    private let base: String
    private let caps = Caps.current()

    public private(set) var phase: Phase = .starting
    public private(set) var watch: WatchOut?
    public private(set) var paused = false
    public private(set) var buffering = true
    public private(set) var ended = false
    /// The position on the file's clock, in seconds (the seek's target while one is under way).
    public private(set) var position: Double = 0
    public private(set) var duration: Double = 0
    public private(set) var loaded: Double = 0
    public private(set) var subtitle: SubChoice?
    public private(set) var audio: Int?
    public private(set) var speed: Float = 1
    /// The subtitle delay in seconds (positive shows the lines later).
    public private(set) var delay: Double = 0
    public private(set) var online: [OnlineSubtitle] = []
    /// The lines on screen now.
    public private(set) var cues: [Cue] = []
    /// The title page's plot, cast and poster; the episode's own still and plot.
    public private(set) var info: TitleDetail?
    public private(set) var episodeInfo: Episode?
    /// The picture and the sound as AVPlayer plays them (the badges).
    public private(set) var videoBadges: [String] = []
    public private(set) var audioBadge: String?
    /// A short word over the picture ("English · OpenSubtitles").
    public var notice: String?

    // Download subtitles.
    public private(set) var languages: SubtitleLanguages?
    public var language = "en"
    public private(set) var machine = false
    public private(set) var found: SubtitleSearchOut?
    public private(set) var searching = false
    public private(set) var picking = false

    private var lines: CueIndex?
    private var linesTask: Task<Void, Never>?
    private var seekTarget: Double?
    private var seekCount = 0
    private var started = false
    private var stopped = false
    private var retried = false
    private var lastReport = Date.distantPast
    private var timeObserver: Any?
    private var cancellables = Set<AnyCancellable>()
    private var itemObservers = Set<AnyCancellable>()
    private var delaySave: Task<Void, Never>?
    private var pendingDelay: (Int, Double)?
    private var remote = RemoteControls()

    public static let speeds: [Float] = [0.75, 1, 1.25, 1.5, 2]
    public static let delayStep = 0.1
    public static let delayLimit = 60.0

    public init(api: API, request: PlayRequest) {
        self.api = api
        self.request = request
        base = API.titlePath(request.media, request.tmdbId)
    }

    // ------------------------------------------------------------ start

    public func start() async {
        configureAudioSession()
        player.allowsExternalPlayback = true
        player.automaticallyWaitsToMinimizeStalling = true
        // The app draws subtitles itself; AVPlayer shows none of its own.
        player.appliesMediaSelectionCriteriaAutomatically = false
        timeObserver = player.addPeriodicTimeObserver(forInterval: CMTime(value: 1, timescale: 25), queue: .main) { [weak self] t in
            MainActor.assumeIsolated { self?.tick(t.seconds) }
        }
        player.publisher(for: \.timeControlStatus).receive(on: RunLoop.main).sink { [weak self] s in
            self?.statusChanged(s)
        }.store(in: &cancellables)
        remote.attach(self)

        do {
            let w: WatchOut = try await api.post(base + "/watch", WatchIn(caps: caps, season: request.season, episode: request.episode))
            watch = w
            online = w.onlineSubtitles
            audio = w.audioIndex
            duration = w.durationS
            // Resume where the last play stopped, unless Start over was chosen.
            let worth = w.resumeS >= 30 && (w.durationS <= 0 || w.resumeS < w.durationS * 0.95)
            let at = request.fromStart ? 0 : (request.startAt ?? (worth ? w.resumeS : 0))
            load(w, at: at, play: true)
            phase = .playing
            useSubtitle(w.subtitleOnlineId.map(SubChoice.online) ?? w.subtitleIndex.map(SubChoice.track))
        } catch {
            fail((error as? APIError)?.message ?? "This can't play")
        }
        // The title's plot, cast and poster for the pause and info screens,
        // and an episode's own name, still and plot. Neither holds up the film.
        Task {
            info = try? await api.get(base)
            remote.update(self)
            if request.media == "tv", let s = request.season, let e = request.episode {
                let season: SeasonOut? = try? await api.get(base + "/season/\(s)")
                episodeInfo = season?.episodes.first { $0.number == e }
                remote.update(self)
            }
        }
    }

    private func configureAudioSession() {
        let s = AVAudioSession.sharedInstance()
        #if os(tvOS)
        // A TV plays to its own screen and speakers (or a receiver): no
        // long-form route sharing as on a phone handing a film to AirPlay.
        try? s.setCategory(.playback, mode: .moviePlayback)
        #else
        try? s.setCategory(.playback, mode: .moviePlayback, policy: .longFormVideo)
        #endif
        try? s.setActive(true)
    }

    /// Plays `w` from `at` seconds.
    private func load(_ w: WatchOut, at: Double, play: Bool) {
        guard let url = api.absolute(w.url) else { fail("This stream's address is broken"); return }
        started = false
        ended = false
        buffering = true
        let asset = AVURLAsset(url: url)
        let item = AVPlayerItem(asset: asset)
        // Enough read ahead for a train or a café's wifi, not a whole film.
        item.preferredForwardBufferDuration = 60
        observe(item)
        player.replaceCurrentItem(with: item)
        position = at
        if at > 0 {
            seekTarget = at
            player.seek(to: CMTime(seconds: at, preferredTimescale: 600), toleranceBefore: .zero, toleranceAfter: .zero) { [weak self] _ in
                MainActor.assumeIsolated { self?.seekTarget = nil }
            }
        }
        if play { player.playImmediately(atRate: speed) }
        if w.isHLS == false { Task { await applyAudio(item) } }
    }

    private func observe(_ item: AVPlayerItem) {
        itemObservers.removeAll()
        item.publisher(for: \.status).receive(on: RunLoop.main).sink { [weak self] s in
            guard let self, s == .failed else { return }
            self.streamFailed()
        }.store(in: &itemObservers)
        item.publisher(for: \.presentationSize).receive(on: RunLoop.main).sink { [weak self] _ in
            self?.readFormats()
        }.store(in: &itemObservers)
        item.publisher(for: \.loadedTimeRanges).receive(on: RunLoop.main).sink { [weak self] ranges in
            self?.loaded = ranges.map { $0.timeRangeValue.end.seconds }.max() ?? 0
        }.store(in: &itemObservers)
        NotificationCenter.default.publisher(for: AVPlayerItem.didPlayToEndTimeNotification, object: item).receive(on: RunLoop.main).sink { [weak self] _ in
            guard let self else { return }
            self.ended = true
            // An episode that ends with its next one waiting goes on to it,
            // unless the person said no (Cancel on the Up next card).
            if let n = self.watch?.next, !self.upNextCancelled { self.goNext = n }
            self.stop()
            self.remote.update(self)
        }.store(in: &itemObservers)
        NotificationCenter.default.publisher(for: AVPlayerItem.failedToPlayToEndTimeNotification, object: item).receive(on: RunLoop.main).sink { [weak self] _ in
            self?.streamFailed()
        }.store(in: &itemObservers)
    }

    /// An expired ticket or a dropped connection gets one fresh stream from
    /// the same second; a second failure is shown.
    private func streamFailed() {
        guard watch != nil else { return }
        if !retried {
            retried = true
            restart(audio: nil, burn: watch?.burntSubtitle)
        } else {
            fail("The stream stopped")
        }
    }

    // ------------------------------------------------------------ time

    private func tick(_ t: Double) {
        guard t.isFinite else { return }
        // While a seek runs, the player still reports the old time: the bar
        // and the lines keep the target.
        let now = seekTarget ?? t
        position = now
        if let d = player.currentItem?.duration.seconds, d.isFinite, d > 0, watch?.durationS ?? 0 <= 0 { duration = d }
        showCues(at: now)
        followUpNext()
        if started, player.timeControlStatus == .playing, Date().timeIntervalSince(lastReport) >= 10 {
            lastReport = Date()
            report("progress")
        }
    }

    private func showCues(at t: Double) {
        let now = lines?.active(at: t, delay: delay) ?? []
        if now != cues { cues = now }
    }

    private func statusChanged(_ s: AVPlayer.TimeControlStatus) {
        buffering = s == .waitingToPlayAtSpecifiedRate
        let isPaused = s == .paused
        if isPaused != paused {
            paused = isPaused
            if isPaused && started && !ended { report("pause") }
        }
        if s == .playing {
            UIApplication.shared.isIdleTimerDisabled = true
            if !started { started = true; stopped = false; report("start") }
        } else if s == .paused {
            UIApplication.shared.isIdleTimerDisabled = false
        }
        remote.update(self)
    }

    // ------------------------------------------------------------ controls

    public func toggle() {
        if ended {
            ended = false
            seek(to: 0)
            player.playImmediately(atRate: speed)
            return
        }
        if player.timeControlStatus == .paused { player.playImmediately(atRate: speed) } else { player.pause() }
    }

    public func play() { if player.timeControlStatus == .paused { player.playImmediately(atRate: speed) } }
    public func pause() { player.pause() }

    /// Moves by `seconds` from where the bar is (a seek's target counts, so
    /// taps add up).
    public func jump(_ seconds: Double) { seek(to: (seekTarget ?? position) + seconds) }

    /// An exact seek on the file's clock.
    public func seek(to s: Double) {
        let limit = duration > 0 ? max(0, duration - 0.5) : .greatestFiniteMagnitude
        let to = min(max(0, s), limit)
        if to < position { ended = false }
        seekTarget = to
        position = to
        showCues(at: to)
        seekCount += 1
        let mine = seekCount
        player.seek(to: CMTime(seconds: to, preferredTimescale: 600), toleranceBefore: .zero, toleranceAfter: .zero) { [weak self] _ in
            MainActor.assumeIsolated {
                // Only the latest seek clears the target: an earlier one
                // that ends (cancelled by the next) must not put the old
                // time back on the bar.
                guard let self, self.seekCount == mine else { return }
                self.seekTarget = nil
                self.remote.update(self)
            }
        }
    }

    public func chooseSpeed(_ x: Float) {
        speed = x
        if player.timeControlStatus != .paused { player.rate = x }
        remote.update(self)
    }

    public var canGoNext: Bool { watch?.next != nil }

    // ------------------------------------------------------------ up next

    /// How long the Up next card counts down before the next episode starts.
    public static let upNextSeconds = 10.0

    /// The next episode, while its card shows: from the credits (the
    /// server's skip mark), or the last 30 seconds when there is none.
    public private(set) var upNext: WatchNext?
    /// The seconds left on the card's countdown (counting only while playing).
    public private(set) var upNextLeft: Double = upNextSeconds
    /// The next episode's still, for the card.
    public private(set) var upNextStill: String?
    /// Set when the next episode should start now (the countdown ran out,
    /// the episode ended, or Play now): the screen opens it.
    public private(set) var goNext: WatchNext?
    private var upNextCancelled = false
    private var lastTickAt: Date?

    /// Where the card comes in: the credits' start, or 30 s before the end.
    private var upNextFrom: Double? {
        if let c = watch?.segments.first(where: { $0.kind == "credits" }) { return c.startS }
        return duration > 60 ? duration - 30 : nil
    }

    private func followUpNext() {
        let now = Date()
        defer { lastTickAt = now }
        guard let n = watch?.next, !upNextCancelled, !ended, let from = upNextFrom else { upNext = nil; return }
        guard position >= from else {
            // Seeking back before the credits takes the card away and
            // starts its count again.
            if upNext != nil { upNext = nil; upNextLeft = Self.upNextSeconds }
            return
        }
        if upNext == nil {
            upNext = n
            upNextLeft = Self.upNextSeconds
            loadUpNextStill(n)
        }
        if player.timeControlStatus == .playing, let last = lastTickAt {
            upNextLeft = max(0, upNextLeft - now.timeIntervalSince(last))
            if upNextLeft == 0 && goNext == nil { goNext = n }
        }
    }

    private func loadUpNextStill(_ n: WatchNext) {
        guard request.media == "tv", upNextStill == nil else { return }
        Task {
            // The next episode may be the first of the next season.
            let season: SeasonOut? = try? await api.get(API.titlePath("tv", request.tmdbId) + "/season/\(n.season)")
            upNextStill = season?.episodes.first { $0.number == n.episode }?.still
        }
    }

    /// Cancel on the card: this episode plays on to its end, and stops there.
    public func cancelUpNext() {
        upNextCancelled = true
        upNext = nil
    }

    /// Play now on the card, or the Next button.
    public func playNextNow() {
        if let n = watch?.next { goNext = n }
    }
    /// The next episode, for the screen to open.
    public var next: WatchNext? { watch?.next }

    /// The skip mark the position is in (intro, credits, recap).
    public var segment: WatchSegment? {
        watch?.segments.first { position >= $0.startS && position < $0.endS - 1 }
    }

    // ------------------------------------------------------------ audio

    public func chooseAudio(_ index: Int) {
        guard let w = watch, index != audio else { return }
        audio = index
        if w.isHLS {
            restart(audio: index, burn: w.burntSubtitle)
        } else if let item = player.currentItem {
            Task { await applyAudio(item) }
        }
    }

    /// The file itself (not HLS): its audio tracks in the file's order, as
    /// the server lists them, chosen through AVPlayer's media selection.
    private func applyAudio(_ item: AVPlayerItem) async {
        guard let w = watch, w.audio.count > 1,
              let group = try? await item.asset.loadMediaSelectionGroup(for: .audible) else { return }
        let i = w.audio.firstIndex { $0.index == audio } ?? 0
        if i < group.options.count { item.select(group.options[i], in: group) }
        // And no subtitles of AVPlayer's own.
        if let legible = try? await item.asset.loadMediaSelectionGroup(for: .legible) { item.select(nil, in: legible) }
    }

    // ------------------------------------------------------------ subtitles

    /// The subtitle picked in the menu: shown, and remembered by the server
    /// for the title's next play (sent alongside, not waited for).
    public func chooseSubtitle(_ choice: SubChoice?) {
        useSubtitle(choice)
        remember(choice)
    }

    /// Shows a subtitle: a text one is fetched and drawn here; a picture one
    /// the stream can't carry is burnt in by the server.
    private func useSubtitle(_ choice: SubChoice?) {
        guard let w = watch else { return }
        subtitle = choice
        switch choice {
        case let .online(id): delay = online.first { $0.id == id }?.delayS ?? 0
        default: delay = UserDefaults.standard.double(forKey: delayKey)
        }
        let track: WatchTrack? = { if case let .track(i) = choice { return w.subtitles.first { $0.index == i } }; return nil }()
        if let track, track.url == nil {
            clearLines()
            if w.burntSubtitle != track.index { restart(audio: nil, burn: track.index) }
        } else if w.burntSubtitle != nil {
            // Leaving a burnt-in one: a clean stream first (a file track is
            // read from the new stream, whose address it carries).
            restart(audio: nil, burn: nil)
            if case .track = choice { clearLines() } else { fetchLines(choice) }
        } else {
            fetchLines(choice)
        }
        remote.update(self)
    }

    private func fetchLines(_ choice: SubChoice?) {
        guard let w = watch else { return }
        let url: String?
        switch choice {
        case nil: url = nil
        case let .track(i): url = w.subtitles.first { $0.index == i }?.url
        case let .online(id): url = online.first { $0.id == id }?.url
        }
        clearLines()
        guard let url, let full = api.absolute(url) else { return }
        linesTask = Task {
            do {
                let data = try await api.fetch(full)
                let parsed = await Task.detached(priority: .userInitiated) { CueIndex(SubtitleParser.parse(data)) }.value
                if Task.isCancelled || subtitle != choice { return }
                lines = parsed
                showCues(at: position)
            } catch is CancellationError {
            } catch {
                say((error as? APIError)?.message ?? "Subtitles didn't load")
            }
        }
    }

    private func clearLines() {
        linesTask?.cancel()
        lines = nil
        cues = []
    }

    private func remember(_ choice: SubChoice?) {
        guard let w = watch else { return }
        let body: SubtitleChoiceIn
        switch choice {
        case nil:
            body = SubtitleChoiceIn(ticket: w.ticket, track: "")
        case let .track(i):
            let t = w.subtitles.first { $0.index == i }
            body = SubtitleChoiceIn(ticket: w.ticket, track: String(i), language: t?.language ?? "", forced: t?.forced ?? false, hearingImpaired: t?.hearingImpaired ?? false)
        case let .online(id):
            let t = online.first { $0.id == id }
            body = SubtitleChoiceIn(ticket: w.ticket, track: "o\(id)", language: t?.language ?? "", hearingImpaired: t?.hearingImpaired ?? false)
        }
        Task {
            do { let _: Blank = try await api.put(base + "/subtitle-choice", body) } catch { say((error as? APIError)?.message ?? "Not saved") }
        }
    }

    /// Moves the subtitles by `by` seconds (positive: later). A stored online
    /// subtitle's delay is saved on the server for every device once the
    /// taps stop; the file's own tracks keep one per title on this phone.
    public func shiftDelay(_ by: Double) {
        delay = min(Self.delayLimit, max(-Self.delayLimit, ((delay + by) * 10).rounded() / 10))
        if case let .online(id) = subtitle {
            online = online.map { var o = $0; if o.id == id { o.delayS = delay }; return o }
            pendingDelay = (id, delay)
            delaySave?.cancel()
            delaySave = Task {
                try? await Task.sleep(nanoseconds: 600_000_000)
                if Task.isCancelled { return }
                await saveDelay()
            }
        } else if delay == 0 {
            UserDefaults.standard.removeObject(forKey: delayKey)
        } else {
            UserDefaults.standard.set(delay, forKey: delayKey)
        }
        showCues(at: position)
    }

    private func saveDelay() async {
        guard let waiting = pendingDelay else { return }
        let (id, value) = waiting
        pendingDelay = nil
        do { let _: Blank = try await api.put("/api/v1/subtitles/\(id)/delay", SubtitleDelayIn(delayS: value)) } catch { say((error as? APIError)?.message ?? "Not saved") }
    }

    private var delayKey: String { "player.subdelay.\(request.media).\(request.tmdbId)" }

    /// Opens Download subtitles: the languages once, then a search at once.
    public func openSearch() {
        guard found == nil, !searching else { return }
        Task {
            if languages == nil {
                do {
                    let l: SubtitleLanguages = try await api.get("/api/v1/subtitles/languages")
                    languages = l
                    language = l.default.isEmpty ? "en" : l.default
                } catch {
                    found = SubtitleSearchOut(notes: [(error as? APIError)?.message ?? "Search isn't available"])
                    return
                }
            }
            await search()
        }
    }

    public func chooseLanguage(_ code: String) {
        language = code
        machine = false
        Task { await search() }
    }

    /// Machine-translated results, only when asked for (as on the website).
    public func showMachine() {
        machine = true
        Task { await search() }
    }

    private func search() async {
        guard let w = watch else { return }
        searching = true
        found = nil
        defer { searching = false }
        do {
            found = try await api.get(base + "/subtitles/search?ticket=\(API.enc(w.ticket))&language=\(API.enc(language))" + (machine ? "&machine=true" : ""))
        } catch {
            found = SubtitleSearchOut(notes: [(error as? APIError)?.message ?? "The search failed"])
        }
    }

    /// Downloads a result, keeps it as a track of this file for the
    /// household and shows it at once; the film plays on.
    public func pick(_ r: SubtitleResult) async -> Bool {
        guard let w = watch, !picking else { return false }
        picking = true
        defer { picking = false }
        do {
            let t: OnlineSubtitle = try await api.post(base + "/subtitles", SubtitleAddIn(ticket: w.ticket, source: r.source, id: r.id))
            online = online.filter { $0.id != t.id } + [t]
            chooseSubtitle(.online(t.id))
            say(t.label)
            return true
        } catch {
            say((error as? APIError)?.message ?? "It didn't download")
            return false
        }
    }

    /// Removes a stored online subtitle for everyone (its adder or an admin).
    public func remove(_ t: OnlineSubtitle) async {
        do {
            try await api.delete("/api/v1/subtitles/\(t.id)")
        } catch {
            say((error as? APIError)?.message ?? "Not removed")
            return
        }
        online = online.filter { $0.id != t.id }
        if subtitle == .online(t.id) { chooseSubtitle(nil) }
        say("Removed")
    }

    public func say(_ text: String) { notice = text }

    /// The subtitle's language for the badges.
    public var subtitleName: String? {
        switch subtitle {
        case nil: return nil
        case let .track(i): return watch?.subtitles.first { $0.index == i }.map { Words.language($0.language) ?? Words.trackLabel($0.label) }
        case let .online(id): return online.first { $0.id == id }.map { Words.language($0.language) ?? $0.label }
        }
    }

    // ------------------------------------------------------------ streams

    /// A fresh stream of the same play from the same second (another audio
    /// track or burnt-in subtitle for HLS, or after a failure).
    private func restart(audio: Int?, burn: Int?) {
        guard let w = watch else { return }
        let at = position
        let wasPlaying = player.timeControlStatus != .paused
        stop()
        Task {
            do {
                let fresh: WatchOut = try await api.post(base + "/watch", WatchIn(caps: caps, season: request.season, episode: request.episode,
                                                                                  audio: w.isHLS ? (audio ?? self.audio) : nil, burnSubtitle: burn, replace: w.ticket))
                watch = fresh
                online = fresh.onlineSubtitles
                stopped = false
                load(fresh, at: at, play: wasPlaying)
                // A file track's address carries the ticket: read it from the new stream.
                if case .track = subtitle, fresh.burntSubtitle == nil { fetchLines(subtitle) }
            } catch let e as APIError where e.status == 403 {
                fail(e.message)
            } catch {
                fail((error as? APIError)?.message ?? "The stream stopped")
            }
        }
    }

    private func readFormats() {
        guard let item = player.currentItem else { return }
        let size = item.presentationSize
        Task {
            var badges: [String] = []
            if let r = Words.resolutionBadge(width: Int(size.width), height: Int(size.height)) { badges.append(r) }
            for t in item.tracks {
                guard let a = t.assetTrack, let descs = try? await a.load(.formatDescriptions) else { continue }
                for d in descs {
                    let type = CMFormatDescriptionGetMediaType(d)
                    if type == kCMMediaType_Video {
                        let sub = CMFormatDescriptionGetMediaSubType(d)
                        // 'dvh1' and 'dvhe': HEVC with Dolby Vision.
                        if sub == 0x6476_6831 || sub == 0x6476_6865 {
                            badges.append("Dolby Vision")
                        } else if let tf = CMFormatDescriptionGetExtension(d, extensionKey: kCMFormatDescriptionExtension_TransferFunction) as? String {
                            if tf == (kCMFormatDescriptionTransferFunction_SMPTE_ST_2084_PQ as String) { badges.append("HDR10") }
                            if tf == (kCMFormatDescriptionTransferFunction_ITU_R_2100_HLG as String) { badges.append("HLG") }
                        }
                    } else if type == kCMMediaType_Audio, let asbd = CMAudioFormatDescriptionGetStreamBasicDescription(d)?.pointee {
                        let name: String? = {
                            switch asbd.mFormatID {
                            case kAudioFormatAC3: return "Dolby Digital"
                            case kAudioFormatEnhancedAC3: return "Dolby Digital+"
                            case kAudioFormatMPEG4AAC, kAudioFormatMPEG4AAC_HE, kAudioFormatMPEG4AAC_HE_V2: return "AAC"
                            case kAudioFormatMPEGLayer3: return "MP3"
                            case kAudioFormatFLAC: return "FLAC"
                            case kAudioFormatAppleLossless: return "ALAC"
                            default: return nil
                            }
                        }()
                        audioBadge = [name, Words.channels(Int(asbd.mChannelsPerFrame))].compactMap { $0 }.joined(separator: " ")
                    }
                }
            }
            videoBadges = Array(NSOrderedSet(array: badges)) as? [String] ?? badges
        }
    }

    // ------------------------------------------------------------ reports

    private func report(_ event: String) {
        guard let w = watch, !(stopped && event != "start") else { return }
        let body = WatchReportIn(ticket: w.ticket, event: event, positionS: max(0, player.currentTime().seconds.isFinite ? player.currentTime().seconds : position),
                                 durationS: duration > 0 ? duration : w.durationS, paused: player.timeControlStatus == .paused,
                                 transcoded: w.isHLS, audio: audio, subtitle: { if case let .track(i) = subtitle { return i }; return nil }())
        let api = self.api
        // Not tied to the screen: the last report must go out after it closed.
        Task.detached {
            let _: WatchReportOut? = try? await api.post("/api/v1/watch/report", body)
        }
    }

    private func stop() {
        guard started, !stopped else { return }
        report("stop")
        stopped = true
    }

    private func fail(_ message: String) {
        stop()
        phase = .failed(message)
    }

    /// The player closes: the last report, the delay still waiting, and
    /// everything let go.
    public func close() {
        stop()
        if pendingDelay != nil { Task { await saveDelay() } }
        if let timeObserver { player.removeTimeObserver(timeObserver) }
        timeObserver = nil
        linesTask?.cancel()
        cancellables.removeAll()
        itemObservers.removeAll()
        player.pause()
        player.replaceCurrentItem(with: nil)
        remote.detach()
        UIApplication.shared.isIdleTimerDisabled = false
        try? AVAudioSession.sharedInstance().setActive(false, options: .notifyOthersOnDeactivation)
    }

    /// The poster for the lock screen.
    public var posterURL: URL? { api.image(info?.poster, size: "w342") }
}

#if os(tvOS)
/// On an Apple TV the system's player keeps the remote's commands, Control
/// Center and Now Playing itself (from the item's metadata), so the
/// lock-screen controls below have nothing to do there, and are not made:
/// on tvOS's simulator making them crashed the player as it opened
/// (EXC_BAD_ACCESS in their init, 2026-12-04).
@MainActor
final class RemoteControls {
    func attach(_ p: PlayerModel) {}
    func update(_ p: PlayerModel) {}
    func detach() {}
}
#else
/// The lock screen, Control Center and headphones: what is playing, its
/// picture and position, and play, pause, ±10 s and dragging the position.
@MainActor
final class RemoteControls {
    private var targets: [(MPRemoteCommand, Any)] = []
    private var artwork: MPMediaItemArtwork?
    private var artworkURL: URL?

    func attach(_ p: PlayerModel) {
        let c = MPRemoteCommandCenter.shared()
        func on(_ cmd: MPRemoteCommand, _ f: @escaping (MPRemoteCommandEvent) -> MPRemoteCommandHandlerStatus) {
            cmd.isEnabled = true
            targets.append((cmd, cmd.addTarget(handler: f)))
        }
        on(c.playCommand) { [weak p] _ in p?.play(); return .success }
        on(c.pauseCommand) { [weak p] _ in p?.pause(); return .success }
        on(c.togglePlayPauseCommand) { [weak p] _ in p?.toggle(); return .success }
        c.skipForwardCommand.preferredIntervals = [10]
        c.skipBackwardCommand.preferredIntervals = [10]
        on(c.skipForwardCommand) { [weak p] _ in p?.jump(10); return .success }
        on(c.skipBackwardCommand) { [weak p] _ in p?.jump(-10); return .success }
        on(c.changePlaybackPositionCommand) { [weak p] e in
            guard let e = e as? MPChangePlaybackPositionCommandEvent else { return .commandFailed }
            p?.seek(to: e.positionTime)
            return .success
        }
    }

    func update(_ p: PlayerModel) {
        guard let w = p.watch else { return }
        let lines = Words.titleLines(w.title)
        var info: [String: Any] = [
            MPMediaItemPropertyTitle: lines.episode.map { "\(lines.code ?? "") · \(p.episodeInfo?.name ?? $0)" } ?? lines.title,
            MPMediaItemPropertyPlaybackDuration: p.duration,
            MPNowPlayingInfoPropertyElapsedPlaybackTime: p.position,
            MPNowPlayingInfoPropertyPlaybackRate: p.paused ? 0 : Double(p.speed),
            MPNowPlayingInfoPropertyDefaultPlaybackRate: 1.0,
            MPNowPlayingInfoPropertyMediaType: MPNowPlayingInfoMediaType.video.rawValue,
        ]
        if lines.episode != nil { info[MPMediaItemPropertyAlbumTitle] = lines.title }
        if let artwork { info[MPMediaItemPropertyArtwork] = artwork }
        MPNowPlayingInfoCenter.default().nowPlayingInfo = info
        if let url = p.posterURL, url != artworkURL {
            artworkURL = url
            Task {
                guard let (data, _) = try? await URLSession.shared.data(from: url), let image = UIImage(data: data) else { return }
                artwork = MPMediaItemArtwork(boundsSize: image.size) { _ in image }
                update(p)
            }
        }
    }

    func detach() {
        for (cmd, t) in targets { cmd.removeTarget(t) }
        targets = []
        MPNowPlayingInfoCenter.default().nowPlayingInfo = nil
    }
}
#endif
