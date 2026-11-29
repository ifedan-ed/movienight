import AVFoundation
import UserNotifications
import SwiftUI
import MovieNightKit

/// The time zone this person's days follow: the phone's (reported by
/// itself), or one picked here.
struct TimeZoneSheet: View {
    @Environment(AppModel.self) private var model
    @Environment(\.dismiss) private var dismiss
    @State private var zones = Loader<TimeZonesOut>()
    @State private var filter = ""

    var body: some View {
        NavigationStack {
            List {
                Button { Task { await choose(mode: "auto", zone: TimeZone.current.identifier) } } label: {
                    LabeledContent("This phone's", value: TimeZone.current.identifier)
                }
                .foregroundStyle(.primary)
                Section {
                    ForEach((zones.value?.zones ?? []).filter { filter.isEmpty || $0.name.localizedCaseInsensitiveContains(filter) }) { z in
                        Button { Task { await choose(mode: "manual", zone: z.name) } } label: {
                            HStack {
                                Text(z.name.replacingOccurrences(of: "_", with: " "))
                                Spacer()
                                Text(z.offset).foregroundStyle(.secondary)
                                if model.me?.timeZoneMode == "manual" && model.me?.timeZone == z.name {
                                    Image(systemName: "checkmark").foregroundStyle(Color.accentColor)
                                }
                            }
                        }
                        .foregroundStyle(.primary)
                    }
                }
            }
            .searchable(text: $filter)
            .navigationTitle("Time zone")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar { ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() } } }
            .task { await zones.load(model, "/api/v1/time-zones") }
        }
    }

    private func choose(mode: String, zone: String) async {
        struct In: Encodable { var mode: String; var timeZone: String }
        do {
            let _: Blank = try await model.api.put("/api/v1/me/time-zone/choice", In(mode: mode, timeZone: zone))
            await model.loadMe()
            dismiss()
        } catch { model.fail(error) }
    }
}

/// Phones, tablets, TVs and Kodis signed in to this account, with the day
/// each one's sign-in runs out; any of them can be signed out here.
struct DevicesView: View {
    @Environment(AppModel.self) private var model
    @State private var devices = Loader<[DeviceOut]>()

    var body: some View {
        List {
            ForEach(devices.value ?? []) { d in
                VStack(alignment: .leading, spacing: 3) {
                    HStack {
                        Text(d.name).font(.headline)
                        if d.id == model.deviceId { Text("This phone").font(.caption.weight(.bold)).foregroundStyle(Color.accentColor) }
                    }
                    Text("Signed in \(TitleView.day(d.createdAt) ?? d.createdAt)" + (d.lastUsedAt.flatMap(TitleView.day).map { " · last used \($0)" } ?? ""))
                        .font(.caption).foregroundStyle(.secondary)
                    Text("Signs out \(TitleView.day(d.expiresAt) ?? d.expiresAt)").font(.caption).foregroundStyle(.secondary)
                }
                .swipeActions {
                    Button("Sign out", role: .destructive) { Task { await signOut(d) } }
                }
            }
            if devices.value?.isEmpty == true { ContentUnavailableView("No devices", systemImage: "iphone") }
        }
        .overlay { if devices.value == nil { ProgressView() } }
        .navigationTitle("Signed-in devices")
        .navigationBarTitleDisplayMode(.inline)
        .refreshable { await devices.load(model, "/api/v1/me/devices", force: true) }
        .task { await devices.load(model, "/api/v1/me/devices", force: true) }
    }

    private func signOut(_ d: DeviceOut) async {
        if d.id == model.deviceId { await model.signOut(); return }
        do {
            try await model.api.delete("/api/v1/me/devices/\(d.id)")
            model.say("Signed out \(d.name)")
            await devices.load(model, "/api/v1/me/devices", force: true)
        } catch { model.fail(error) }
    }
}

/// The weekly digest, the month and the year in review: on or off.
struct EmailsView: View {
    @Environment(AppModel.self) private var model
    @State private var s: EmailSettings?

    var body: some View {
        Form {
            if let s {
                Toggle("Weekly digest", isOn: bind(\.weekly))
                Toggle("Month in review", isOn: bind(\.monthly))
                Toggle("Year in review", isOn: bind(\.yearly))
                if let a = s.address { Text(a).font(.footnote).foregroundStyle(.secondary) }
            } else {
                ProgressView()
            }
        }
        .navigationTitle("Emails")
        .navigationBarTitleDisplayMode(.inline)
        .task { s = try? await model.api.get("/api/v1/me/emails") }
    }

    private func bind(_ key: WritableKeyPath<EmailSettings, Bool>) -> Binding<Bool> {
        Binding(get: { s?[keyPath: key] ?? false }, set: { v in
            guard var next = s else { return }
            next[keyPath: key] = v
            s = next
            struct In: Encodable { var weekly, monthly, yearly: Bool }
            Task {
                do {
                    let saved: EmailSettings = try await model.api.put("/api/v1/me/emails", In(weekly: next.weekly, monthly: next.monthly, yearly: next.yearly))
                    s = saved
                } catch { model.fail(error) }
            }
        })
    }
}

/// Subtitles chosen as Kodi chooses them: the language, and when they show
/// (Off, Forced and foreign audio, Always). The same setting as the website's
/// (GET/PUT /api/v1/me/subtitles).
struct SubtitleSettingsView: View {
    @Environment(AppModel.self) private var model
    @State private var prefs: SubtitlePrefs?
    @State private var languages: SubtitleLanguages?

    var body: some View {
        Form {
            if let p = prefs {
                Picker("Show subtitles", selection: Binding(get: { p.subtitleMode }, set: { save(SubtitlePrefs(subtitleLanguage: p.subtitleLanguage, subtitleMode: $0)) })) {
                    Text("Off").tag("off")
                    Text("Forced and foreign audio").tag("foreign")
                    Text("Always").tag("always")
                }
                .pickerStyle(.inline)
                Picker("Language", selection: Binding(get: { p.subtitleLanguage ?? "" }, set: { save(SubtitlePrefs(subtitleLanguage: $0, subtitleMode: p.subtitleMode)) })) {
                    Text("None").tag("")
                    ForEach(languages?.languages ?? []) { Text($0.name).tag($0.code) }
                }
                .pickerStyle(.navigationLink)
            } else {
                ProgressView()
            }
        }
        .navigationTitle("Subtitles")
        .navigationBarTitleDisplayMode(.inline)
        .task {
            prefs = try? await model.api.get("/api/v1/me/subtitles")
            languages = try? await model.api.get("/api/v1/subtitles/languages")
        }
    }

    private func save(_ next: SubtitlePrefs) {
        prefs = next
        Task {
            do { prefs = try await model.api.put("/api/v1/me/subtitles", next) } catch { model.fail(error) }
        }
    }
}

/// Jellyfin: connected or not, connecting with a Jellyfin username and
/// password (plays come into the history), and disconnecting.
struct JellyfinView: View {
    @Environment(AppModel.self) private var model
    @State private var link: JellyfinLink?
    @State private var username = ""
    @State private var password = ""
    @State private var busy = false

    var body: some View {
        Form {
            if let l = link {
                if l.linked {
                    LabeledContent("Connected", value: l.userName ?? "")
                    if let n = l.playsNotice { Text(n).font(.footnote).foregroundStyle(.orange) }
                    Button("Disconnect", role: .destructive) { Task { await unlink() } }
                } else {
                    Section {
                        TextField("Jellyfin username", text: $username).textContentType(.username).textInputAutocapitalization(.never).autocorrectionDisabled()
                        SecureField("Jellyfin password", text: $password).textContentType(.password)
                    }
                    Button { Task { await connect() } } label: { if busy { ProgressView() } else { Text("Connect") } }
                        .disabled(busy || username.isEmpty)
                }
            } else {
                ProgressView()
            }
        }
        .navigationTitle("Jellyfin")
        .navigationBarTitleDisplayMode(.inline)
        .task { link = try? await model.api.get("/api/v1/me/jellyfin") }
    }

    private func connect() async {
        struct In: Encodable { var username, password: String }
        busy = true
        defer { busy = false }
        do {
            let _: Blank = try await model.api.post("/api/v1/me/jellyfin/password", In(username: username, password: password))
            link = try? await model.api.get("/api/v1/me/jellyfin")
            password = ""
            model.say("Connected")
        } catch { model.fail(error) }
    }

    private func unlink() async {
        do {
            try await model.api.delete("/api/v1/me/jellyfin")
            link = try? await model.api.get("/api/v1/me/jellyfin")
        } catch { model.fail(error) }
    }
}

/// Requests made from this profile, with how far each one is.
struct RequestsView: View {
    @Environment(AppModel.self) private var model
    @State private var pager = Pager()

    var body: some View {
        List {
            // By position: a show asked for season by season is listed once
            // per request, with the same title key.
            ForEach(Array(pager.items.enumerated()), id: \.offset) { i, c in
                NavigationLink(value: Self.route(c)) { RequestRow(card: c) }
                    .onAppear { if i == pager.items.count - 1 { Task { await pager.next(model) } } }
            }
            if let e = pager.error, pager.items.isEmpty {
                ErrorBox(message: e) { Task { await pager.refresh(model) } }.listRowBackground(Color.clear)
            } else if pager.items.isEmpty && !pager.more {
                ContentUnavailableView("No requests yet", systemImage: "arrow.down.circle")
            } else if pager.loading {
                ProgressView().frame(maxWidth: .infinity)
            }
        }
        .navigationTitle("Requests")
        .navigationBarTitleDisplayMode(.inline)
        .refreshable { await pager.refresh(model) }
        .task { await pager.reset(model, "/api/v1/requests") }
    }

    /// An episode request opens its (first) season's page; the rest the title.
    static func route(_ c: Card) -> Route {
        if c.mediaType == "tv", c.requestSeasons.isEmpty, let first = c.requestEpisodes.min(by: { ($0.season, $0.episode) < ($1.season, $1.episode) }) {
            return .season(show: c.tmdbId, number: first.season, episode: first.episode)
        }
        return c.route
    }
}

/// One request: the poster, the title, what of a show was asked for, who
/// asked, and how far it is.
private struct RequestRow: View {
    let card: Card

    var body: some View {
        HStack(spacing: 12) {
            RemoteImage(path: card.poster, size: "w154", width: 50).frame(width: 50, height: 75)
                .clipShape(RoundedRectangle(cornerRadius: 6))
            VStack(alignment: .leading, spacing: 3) {
                Text(card.title).font(.headline).lineLimit(2)
                if let what = Words.askedFor(seasons: card.requestSeasons, episodes: card.requestEpisodes) {
                    Text(what).font(.subheadline).foregroundStyle(.secondary)
                }
                if let by = card.requestedBy { Text(by).font(.footnote).foregroundStyle(.secondary) }
                Text(status).font(.footnote.weight(.semibold)).foregroundStyle(statusColour)
            }
            Spacer(minLength: 0)
        }
        .padding(.vertical, 2)
    }

    /// The request's own end (declined, failed, a test) first, then where
    /// the title is: as the title page's button says it.
    private var status: String {
        switch card.requestStatus {
        case "declined": return "Declined"
        case "failed": return "Failed"
        case "dry_run": return "Test only (nothing sent)"
        default: break
        }
        switch card.request {
        case "available": return "Available"
        case "partial": return "Partly here"
        case "processing":
            if let p = card.progress { return "Downloading \(p.percent)%" }
            return "Downloading"
        case "approval": return "Asked a grown-up"
        case "pending": return "Requested · waiting for a release"
        default: return card.inLibrary ? "In your library" : "Requested"
        }
    }

    private var statusColour: Color {
        switch card.requestStatus {
        case "declined", "failed": return .red
        default: return card.inLibrary || card.request == "available" ? .green : .secondary
        }
    }
}

/// A kid's requests waiting for a grown-up: Request it or Say no for each,
/// with what of a show was asked for.
struct ApprovalsView: View {
    @Environment(AppModel.self) private var model
    @State private var items = Loader<ApprovalsOut>()
    @State private var busy: Int?

    var body: some View {
        List {
            ForEach(items.value?.items ?? []) { a in
                VStack(alignment: .leading, spacing: 10) {
                    HStack(spacing: 12) {
                        RemoteImage(path: a.card?.poster, size: "w154", width: 50).frame(width: 50, height: 75)
                            .clipShape(RoundedRectangle(cornerRadius: 6))
                        VStack(alignment: .leading, spacing: 3) {
                            Text(a.card?.title ?? "").font(.headline)
                            Text([a.profileName, Words.askedFor(seasons: a.seasons, episodes: a.episodes)].compactMap { $0 }.joined(separator: " · "))
                                .font(.subheadline).foregroundStyle(.secondary)
                        }
                        Spacer(minLength: 0)
                    }
                    HStack(spacing: 10) {
                        Button { Task { await answer(a, true) } } label: {
                            Label("Request it", systemImage: "checkmark").frame(maxWidth: .infinity)
                        }
                        .buttonStyle(.borderedProminent)
                        .accessibilityIdentifier("approve-\(a.id)")
                        Button(role: .destructive) { Task { await answer(a, false) } } label: {
                            Label("Say no", systemImage: "xmark").frame(maxWidth: .infinity)
                        }
                        .buttonStyle(.bordered)
                        .accessibilityIdentifier("decline-\(a.id)")
                    }
                    .disabled(busy == a.id)
                }
                .padding(.vertical, 4)
            }
            if items.value?.items.isEmpty == true { ContentUnavailableView("Nothing waiting", systemImage: "hand.raised") }
        }
        .navigationTitle("Asked by a kid")
        .navigationBarTitleDisplayMode(.inline)
        .task { await items.load(model, "/api/v1/approvals", force: true) }
    }

    private func answer(_ a: Approval, _ yes: Bool) async {
        struct In: Encodable { var approve: Bool }
        busy = a.id
        defer { busy = nil }
        do {
            let _: Blank = try await model.api.post("/api/v1/approvals/\(a.id)", In(approve: yes))
            model.say(yes ? "Requested" : "Declined")
            await items.load(model, "/api/v1/approvals", force: true)
        } catch { model.fail(error) }
    }
}

/// Sign in a TV: the code a Movie Night TV app (or a Kodi) shows, typed or
/// scanned from its QR code, signs that TV in to this account on the
/// profile in use. Nothing is sent until Sign in is pressed, so a link alone
/// never signs a TV in.
struct LinkTVView: View {
    @Environment(AppModel.self) private var model
    @Environment(\.dismiss) private var dismiss
    @State var code: String
    @State private var busy = false
    @State private var error: String?
    @State private var done: String?
    @State private var scanning = false

    init(code: String?) { _code = State(initialValue: PairCode.format(code ?? "")) }

    var body: some View {
        Form {
            if let done {
                VStack(spacing: 10) {
                    Image(systemName: "checkmark.circle.fill").font(.system(size: 52)).foregroundStyle(.green)
                    Text(done).font(.title3.weight(.bold)).multilineTextAlignment(.center)
                    Text("Signed in").foregroundStyle(.secondary)
                }
                .frame(maxWidth: .infinity).padding(.vertical)
                Button("Done") { dismiss() }
            } else {
                Section {
                    TextField("ABCD-2345", text: Binding(get: { code }, set: { code = PairCode.format($0); error = nil }))
                        .font(.system(size: 30, weight: .bold, design: .monospaced)).multilineTextAlignment(.center)
                        .textInputAutocapitalization(.characters).autocorrectionDisabled()
                        .submitLabel(.go).onSubmit { Task { await go() } }
                        .accessibilityLabel("Code shown on the TV")
                        .accessibilityIdentifier("link-code")
                    Button { scanning = true } label: { Label("Scan the TV's QR code", systemImage: "qrcode.viewfinder") }
                }
                if let error { Text(error).foregroundStyle(.red) }
                Button { Task { await go() } } label: { if busy { ProgressView() } else { Text("Sign in") } }
                    .disabled(!PairCode.complete(code) || busy)
                    .accessibilityIdentifier("link-signin")
            }
        }
        .navigationTitle("Sign in a TV")
        .navigationBarTitleDisplayMode(.inline)
        .sheet(isPresented: $scanning) {
            QRScanner { text in
                scanning = false
                if let c = PairCode.fromScan(text) { code = c } else { error = "That isn't a Movie Night code" }
            }
            .ignoresSafeArea()
        }
    }

    private func go() async {
        guard PairCode.complete(code), !busy else { return }
        busy = true
        defer { busy = false }
        struct In: Encodable { var code: String }
        do {
            let r: PairConfirm = try await model.api.post("/api/v1/me/devices/pair", In(code: code))
            UINotificationFeedbackGenerator().notificationOccurred(.success)
            done = r.device
        } catch {
            self.error = (error as? APIError)?.message ?? "Something went wrong"
            UINotificationFeedbackGenerator().notificationOccurred(.error)
        }
    }
}

/// The camera reading a QR code (AVFoundation's metadata output).
struct QRScanner: UIViewControllerRepresentable {
    let found: (String) -> Void

    func makeUIViewController(context: Context) -> ScannerController {
        let c = ScannerController()
        c.found = found
        return c
    }

    func updateUIViewController(_ c: ScannerController, context: Context) {}

    final class ScannerController: UIViewController, AVCaptureMetadataOutputObjectsDelegate {
        var found: ((String) -> Void)?
        private let session = AVCaptureSession()
        private var reported = false

        override func viewDidLoad() {
            super.viewDidLoad()
            view.backgroundColor = .black
            guard let device = AVCaptureDevice.default(for: .video), let input = try? AVCaptureDeviceInput(device: device),
                  session.canAddInput(input) else { return }
            session.addInput(input)
            let output = AVCaptureMetadataOutput()
            guard session.canAddOutput(output) else { return }
            session.addOutput(output)
            output.setMetadataObjectsDelegate(self, queue: .main)
            output.metadataObjectTypes = [.qr]
            let layer = AVCaptureVideoPreviewLayer(session: session)
            layer.videoGravity = .resizeAspectFill
            layer.frame = view.bounds
            view.layer.addSublayer(layer)
            DispatchQueue.global(qos: .userInitiated).async { [session] in session.startRunning() }
        }

        override func viewDidLayoutSubviews() {
            super.viewDidLayoutSubviews()
            view.layer.sublayers?.first?.frame = view.bounds
        }

        override func viewWillDisappear(_ animated: Bool) {
            super.viewWillDisappear(animated)
            session.stopRunning()
        }

        func metadataOutput(_ output: AVCaptureMetadataOutput, didOutput objects: [AVMetadataObject], from connection: AVCaptureConnection) {
            guard !reported, let text = (objects.first as? AVMetadataMachineReadableCodeObject)?.stringValue else { return }
            reported = true
            found?(text)
        }
    }
}

/// Which notifications this profile gets: each kind on or off, kept by the
/// server per profile (GET/PUT /api/v1/me/push/settings). When the phone
/// itself has them off, that is the one thing said, with the way to iOS's
/// Settings. A kid's profile is never told a kid asked or a TV wants in
/// (the server sends those to grown-ups only), so it shows only its two.
struct NotificationsView: View {
    @Environment(AppModel.self) private var model
    @State private var prefs: PushPrefs?
    @State private var error: String?
    @State private var allowed = true

    var body: some View {
        Form {
            if !allowed {
                Section {
                    Button("Allow notifications in Settings") {
                        if let u = URL(string: UIApplication.openNotificationSettingsURLString) { UIApplication.shared.open(u) }
                    }
                }
            }
            if let p = prefs {
                Toggle("Requests ready to watch", isOn: bind(p, \.ready))
                Toggle("New episodes", isOn: bind(p, \.episodes))
                if model.me?.profile.kid != true {
                    Toggle("A kid asks for a title", isOn: bind(p, \.asked))
                    Toggle("A TV wants to sign in", isOn: bind(p, \.tv))
                }
            } else if let error {
                ErrorBox(message: error) { Task { await load() } }.listRowBackground(Color.clear)
            } else {
                ProgressView().frame(maxWidth: .infinity)
            }
        }
        .navigationTitle("Notifications")
        .navigationBarTitleDisplayMode(.inline)
        .task {
            let status = await UNUserNotificationCenter.current().notificationSettings().authorizationStatus
            allowed = status != .denied
            await load()
        }
    }

    /// The profile's settings; a failure says why, with Try again, instead
    /// of a spinner that never ends.
    private func load() async {
        error = nil
        do { prefs = try await model.api.get("/api/v1/me/push/settings") } catch let e as APIError where e.status == 404 {
            // A Movie Night server older than notifications.
            error = "This server doesn't send notifications yet"
        } catch {
            self.error = (error as? APIError)?.message ?? error.localizedDescription
        }
    }

    private func bind(_ p: PushPrefs, _ key: WritableKeyPath<PushPrefs, Bool>) -> Binding<Bool> {
        Binding(get: { prefs?[keyPath: key] ?? true }, set: { v in
            var next = p
            next[keyPath: key] = v
            prefs = next
            Task {
                do { prefs = try await model.api.put("/api/v1/me/push/settings", next) } catch { model.fail(error) }
            }
        })
    }
}
