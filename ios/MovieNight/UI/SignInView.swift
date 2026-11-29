import CoreImage.CIFilterBuiltins
import SwiftUI
import MovieNightKit

/// The sign-in screen: the server's address, then whichever ways that
/// server offers (GET /api/v1/auth/methods, asked once typing pauses):
/// username and password when PASSWORD_SIGNIN is on, the browser sign-in
/// (OIDC, labelled as the server says) unless passwords are the only way,
/// and a code to enter on another device.
struct SignInView: View {
    @Environment(AppModel.self) private var model
    @State private var address = ""
    @State private var offered: (server: String, methods: SignInMethods?)?
    @State private var username = ""
    @State private var password = ""
    @State private var busy: Busy?
    @State private var error: String?
    @State private var showCode = false
    @FocusState private var field: Field?

    enum Busy { case password, browser }
    enum Field { case address, username, password }

    private var server: String { API.normalize(address) }
    private var methods: SignInMethods? { offered?.server == server ? offered?.methods : nil }
    private var withPassword: Bool { methods?.password == true }
    /// Left out only where it couldn't help: passwords on and no OIDC (its
    /// page would ask for the same password).
    private var withBrowser: Bool { methods == nil || methods?.oidc == true || methods?.password == false }

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    VStack(spacing: 10) {
                        Image("SignInIcon").resizable().frame(width: 84, height: 84)
                            .clipShape(RoundedRectangle(cornerRadius: 19, style: .continuous))
                        Text("Movie Night").font(.largeTitle.weight(.bold))
                    }
                    .frame(maxWidth: .infinity)
                    .listRowBackground(Color.clear)
                    if let note = model.signOutNote {
                        Text(note).font(.callout).foregroundStyle(.orange)
                            .listRowBackground(Color.clear)
                    }
                }
                Section("Address") {
                    TextField("movienight.example.com", text: $address)
                        .textContentType(.URL).keyboardType(.URL)
                        .textInputAutocapitalization(.never).autocorrectionDisabled()
                        .focused($field, equals: .address)
                        .submitLabel(withPassword ? .next : .go)
                        .onSubmit { withPassword ? (field = .username) : signInBrowser() }
                        .accessibilityIdentifier("signin-address")
                }
                if withPassword {
                    Section {
                        TextField("Username", text: $username)
                            .textContentType(.username).textInputAutocapitalization(.never).autocorrectionDisabled()
                            .focused($field, equals: .username).submitLabel(.next)
                            .onSubmit { field = .password }
                            .accessibilityIdentifier("signin-username")
                        SecureField("Password", text: $password)
                            .textContentType(.password)
                            .focused($field, equals: .password).submitLabel(.go)
                            .onSubmit { signInPassword() }
                            .accessibilityIdentifier("signin-password")
                    }
                }
                if let error {
                    Section { Label(error, systemImage: "exclamationmark.circle").foregroundStyle(.red) }
                }
                Section {
                    if withPassword {
                        Button { signInPassword() } label: { wide("Sign in", busy == .password) }
                            .buttonStyle(.borderedProminent)
                            .disabled(busy != nil || server.isEmpty)
                            .accessibilityIdentifier("signin-password-button")
                    }
                    if withBrowser {
                        Button { signInBrowser() } label: {
                            wide(methods?.oidc == true && !(methods?.oidcLabel.isEmpty ?? true) ? methods!.oidcLabel : (withPassword ? "Sign in with the website" : "Sign in"), busy == .browser)
                        }
                        .buttonStyle(withPassword ? AnyButtonStyle(BorderedButtonStyle()) : AnyButtonStyle(BorderedProminentButtonStyle()))
                        .disabled(busy != nil || server.isEmpty)
                        .accessibilityIdentifier("signin-browser")
                    }
                    Button { showCode = true } label: { wide("Sign in with a code", false) }
                        .buttonStyle(.bordered)
                        .disabled(busy != nil || server.isEmpty)
                        .accessibilityIdentifier("signin-code")
                }
                .listRowBackground(Color.clear)
                .listRowSeparator(.hidden)
                .listRowInsets(EdgeInsets(top: 4, leading: 0, bottom: 4, trailing: 0))
            }
            .scrollDismissesKeyboard(.interactively)
            .task(id: server) {
                guard !server.isEmpty else { return }
                // Asked once typing has paused, not per letter.
                try? await Task.sleep(nanoseconds: 400_000_000)
                if Task.isCancelled { return }
                let got = await Auth.methods(model.api, server: server)
                if Task.isCancelled { return }
                offered = (server, got)
                ErrorReporter.shared.set(server: server, on: got?.errorReports?.app == true)
            }
            .sheet(isPresented: $showCode) { CodeSignInView(server: server) }
            .onAppear { if address.isEmpty { address = model.server } }
        }
    }

    private func wide(_ label: String, _ spinning: Bool) -> some View {
        ZStack {
            Text(label).font(.headline).opacity(spinning ? 0 : 1)
            if spinning { ProgressView() }
        }
        .frame(maxWidth: .infinity, minHeight: 34)
    }

    private func signInPassword() {
        guard busy == nil, !server.isEmpty else { return }
        if username.trimmingCharacters(in: .whitespaces).isEmpty { error = "Type your username."; field = .username; return }
        if password.isEmpty { error = "Type your password."; field = .password; return }
        busy = .password
        error = nil
        Task {
            defer { busy = nil }
            do {
                let t = try await Auth.password(model.api, server: server, username: username.trimmingCharacters(in: .whitespaces), password: password)
                model.signOutNote = nil
                model.signedIn(server: server, token: t)
            } catch { fail(error) }
        }
    }

    private func signInBrowser() {
        guard busy == nil, !server.isEmpty, let window = UIApplication.shared.presentingWindow else { return }
        busy = .browser
        error = nil
        Task {
            defer { busy = nil }
            do {
                if let t = try await Auth.browser(model.api, server: server, anchor: window) {
                    model.signOutNote = nil
                    model.signedIn(server: server, token: t)
                }
            } catch { fail(error) }
        }
    }

    private func fail(_ e: Error) {
        error = (e as? APIError)?.message ?? e.localizedDescription
        UINotificationFeedbackGenerator().notificationOccurred(.error)
    }
}

/// Either button style, chosen at run time.
struct AnyButtonStyle: PrimitiveButtonStyle {
    private let make: (Configuration) -> AnyView
    init<S: PrimitiveButtonStyle>(_ style: S) { make = { AnyView(style.makeBody(configuration: $0)) } }
    func makeBody(configuration: Configuration) -> some View { make(configuration) }
}

/// Signing in with a code, as a TV does: the code and its QR code, for
/// someone signed in to enter on the website's /link page or in Sign in a TV
/// on another phone. The phone asks every few seconds whether it was
/// entered; a code that runs out is replaced by itself.
struct CodeSignInView: View {
    @Environment(AppModel.self) private var model
    @Environment(\.dismiss) private var dismiss
    let server: String
    @State private var pair: PairStart?
    @State private var error: String?

    var body: some View {
        NavigationStack {
            VStack(spacing: 22) {
                if let pair {
                    let link = PairCode.linkURL(server: server, code: pair.code)
                    if let qr = QRCode.image(link) {
                        Image(uiImage: qr).interpolation(.none).resizable().scaledToFit()
                            .frame(width: 200, height: 200).padding(12)
                            .background(.white, in: RoundedRectangle(cornerRadius: 16))
                            .accessibilityLabel("QR code")
                    }
                    Text(pair.code).font(.system(size: 40, weight: .bold, design: .monospaced))
                        .textSelection(.enabled).accessibilityIdentifier("pair-code")
                    Text(server.replacingOccurrences(of: #"^https?://"#, with: "", options: .regularExpression) + "/link")
                        .font(.callout).foregroundStyle(.secondary)
                } else if let error {
                    ErrorBox(message: error) { Task { await start() } }
                } else {
                    ProgressView()
                }
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .navigationTitle("Sign in with a code")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar { ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() } } }
            .task { await run() }
        }
        .presentationDetents([.large])
    }

    private func start() async {
        error = nil
        do { pair = try await Auth.startCode(model.api, server: server) } catch { self.error = (error as? APIError)?.message ?? "Something went wrong" }
    }

    private func run() async {
        await start()
        while !Task.isCancelled {
            let wait = UInt64(max(2, pair?.interval ?? 3))
            try? await Task.sleep(nanoseconds: wait * 1_000_000_000)
            guard let p = pair, !Task.isCancelled else { continue }
            do {
                if let t = try await Auth.pollCode(model.api, server: server, poll: p.poll) {
                    dismiss()
                    model.signedIn(server: server, token: t)
                    return
                }
            } catch let e as APIError where e.status == 410 {
                await start() // ran out or used: a fresh code
            } catch {
                // No connection for a moment: ask again next time.
            }
        }
    }
}

/// A QR code drawn by Core Image (error correction M, as screens use).
enum QRCode {
    static func image(_ text: String) -> UIImage? {
        let f = CIFilter.qrCodeGenerator()
        f.message = Data(text.utf8)
        f.correctionLevel = "M"
        guard let out = f.outputImage?.transformed(by: CGAffineTransform(scaleX: 10, y: 10)),
              let cg = CIContext().createCGImage(out, from: out.extent) else { return nil }
        return UIImage(cgImage: cg)
    }
}
