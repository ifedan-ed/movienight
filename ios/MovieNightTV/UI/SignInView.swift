import CoreImage.CIFilterBuiltins
import SwiftUI
import UIKit
import MovieNightKit

/// Signing a TV in, as the TV apps of streaming services do: the server's
/// address once, then a code to enter on a phone (Profile → Sign in a TV)
/// or on the website's /link page, which the QR code opens; the TV is in by
/// itself as soon as it is entered. A username and password are the way
/// for someone with no phone at hand (only where the server allows it).
struct SignInView: View {
    @Environment(TVModel.self) private var model
    @State private var step: Step = .code

    enum Step { case address, code, password }

    var body: some View {
        ZStack {
            LinearGradient(colors: [Color(white: 0.11), .black], startPoint: .top, endPoint: .bottom).ignoresSafeArea()
            switch model.server.isEmpty ? .address : step {
            case .address: AddressStep { step = .code }
            case .code: CodeStep(password: { step = .password }, address: { step = .address })
            case .password: PasswordStep { step = .code }
            }
        }
    }
}

/// The app's name over each step, with its ticket.
private struct Brand: View {
    var body: some View {
        HStack(spacing: 24) {
            Image("SignInIcon").resizable().frame(width: 96, height: 96)
                .clipShape(RoundedRectangle(cornerRadius: 22, style: .continuous))
            Text("Reelwise").font(.system(size: 64, weight: .heavy))
        }
        .accessibilityElement(children: .combine)
    }
}

// ------------------------------------------------------------ address

private struct AddressStep: View {
    @Environment(TVModel.self) private var model
    let done: () -> Void
    @State private var address = ""
    @State private var problem: String?
    @FocusState private var field: Field?

    enum Field { case address, next }

    var body: some View {
        VStack(alignment: .leading, spacing: 40) {
            Brand()
            Text("Movie Night address").font(.title3).foregroundStyle(.secondary)
            TextField("movienight.example.com", text: $address)
                .textContentType(.URL)
                .keyboardType(.URL)
                .autocorrectionDisabled()
                .textInputAutocapitalization(.never)
                .focused($field, equals: .address)
                .onSubmit(go)
                .frame(width: 900)
                .accessibilityIdentifier("tv-address")
            if let problem {
                Text(problem).foregroundStyle(.red).accessibilityIdentifier("address-problem")
            }
            Button("Next", action: go)
                .focused($field, equals: .next)
                .accessibilityIdentifier("address-next")
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .leading)
        .padding(.horizontal, 160)
        .onAppear {
            address = ServerAddress.display(model.server)
            // An address already there (typed before, or a test's) is one
            // press from Next; a new TV starts on the field.
            field = address.isEmpty ? .address : .next
        }
        .onChange(of: address) { problem = nil }
    }

    private func go() {
        problem = ServerAddress.problem(address)
        guard problem == nil else { return }
        model.useServer(address)
        done()
    }
}

// ------------------------------------------------------------ code

private struct CodeStep: View {
    @Environment(TVModel.self) private var model
    let password: () -> Void
    let address: () -> Void
    @State private var code: PairStart?
    @State private var error: String?
    @State private var methods: SignInMethods?
    /// A new code when the last one ran out (the server says 410).
    @State private var round = 0

    var body: some View {
        HStack(alignment: .center, spacing: 120) {
            VStack(alignment: .leading, spacing: 36) {
                Brand()
                Text("Sign in with a code").font(.title2.weight(.bold))
                Text("On your phone: Profile → Sign in a TV, or go to \(ServerAddress.display(model.server))/link")
                    .font(.headline).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
                if let c = code {
                    Text(c.code)
                        .font(.system(size: 110, weight: .heavy, design: .monospaced))
                        .tracking(8)
                        .foregroundStyle(Color.accentColor)
                        .accessibilityIdentifier("tv-code")
                } else if let error {
                    Text(error).foregroundStyle(.red).accessibilityIdentifier("code-error")
                } else {
                    ProgressView().frame(height: 130)
                }
                if let note = model.signOutNote {
                    Text(note).font(.callout).foregroundStyle(.secondary)
                }
                HStack(spacing: 30) {
                    if methods?.password ?? true {
                        Button("Use a Password", action: password).accessibilityIdentifier("use-password")
                    }
                    Button("Change Address", action: address).accessibilityIdentifier("change-address")
                    if error != nil { Button("Try Again") { round += 1 } }
                }
            }
            .frame(width: 1000, alignment: .leading)
            if let c = code, let qr = QRCode.image(PairCode.linkURL(server: model.server, code: c.code)) {
                Image(uiImage: qr).interpolation(.none).resizable()
                    .frame(width: 440, height: 440)
                    .padding(28)
                    .background(.white, in: RoundedRectangle(cornerRadius: 28, style: .continuous))
                    .accessibilityLabel("QR code for the sign-in page")
                    .accessibilityIdentifier("tv-qr")
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .task(id: "\(model.server)|\(round)") { await run() }
    }

    /// Asks for a code, then polls until someone has entered it (the TV is
    /// in) or it ran out (a fresh one). Leaving the screen ends the polling.
    private func run() async {
        error = nil
        code = nil
        methods = await Auth.methods(model.api, server: model.server)
        struct In: Encodable { var device: String; var user: String? }
        let start: PairStart
        do {
            // The account this TV was on before: its grown-ups' phones are
            // told this TV wants in, with the code. Without it the code works the same.
            start = try await model.api.open("POST", server: model.server, "/api/v1/app/pair",
                                             In(device: Auth.deviceName, user: model.lastUser.isEmpty ? nil : model.lastUser))
        } catch let e as APIError {
            error = e.isOffline ? "Movie Night at \(ServerAddress.display(model.server)) doesn't answer." : e.message
            return
        } catch {
            return
        }
        code = start
        while !Task.isCancelled {
            try? await Task.sleep(nanoseconds: UInt64(max(2, start.interval)) * 1_000_000_000)
            if Task.isCancelled { return }
            do {
                if let token = try await Auth.pollCode(model.api, server: model.server, poll: start.poll) {
                    model.signedIn(token)
                    return
                }
            } catch let e as APIError where e.status == 410 {
                round += 1
                return
            } catch {
                // A dropped connection: ask again next time round.
            }
        }
    }
}

/// A QR code for an address, drawn sharp at any size (one pixel per module;
/// the view scales it up with no smoothing).
enum QRCode {
    static func image(_ text: String) -> UIImage? {
        let filter = CIFilter.qrCodeGenerator()
        filter.message = Data(text.utf8)
        filter.correctionLevel = "M"
        guard let out = filter.outputImage,
              let cg = CIContext().createCGImage(out, from: out.extent) else { return nil }
        return UIImage(cgImage: cg)
    }
}

// ------------------------------------------------------------ password

private struct PasswordStep: View {
    @Environment(TVModel.self) private var model
    let back: () -> Void
    @State private var username = ""
    @State private var password = ""
    @State private var error: String?
    @State private var busy = false
    @FocusState private var field: Field?

    enum Field { case user, password }

    var body: some View {
        VStack(alignment: .leading, spacing: 36) {
            Brand()
            Text("Sign in with a password").font(.title2.weight(.bold))
            TextField("Username", text: $username)
                .textContentType(.username)
                .autocorrectionDisabled()
                .textInputAutocapitalization(.never)
                .focused($field, equals: .user)
                .onSubmit { field = .password }
                .frame(width: 900)
                .accessibilityIdentifier("tv-username")
            SecureField("Password", text: $password)
                .textContentType(.password)
                .focused($field, equals: .password)
                .onSubmit { Task { await submit() } }
                .frame(width: 900)
                .accessibilityIdentifier("tv-password")
            if let error { Text(error).foregroundStyle(.red) }
            HStack(spacing: 30) {
                Button(busy ? "Signing In…" : "Sign In") { Task { await submit() } }
                    .disabled(busy || username.isEmpty || password.isEmpty)
                    .accessibilityIdentifier("password-submit")
                Button("Back", action: back)
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .leading)
        .padding(.horizontal, 160)
        .onAppear { field = .user }
        .onExitCommand(perform: back)
    }

    private func submit() async {
        guard !busy, !username.isEmpty, !password.isEmpty else { return }
        busy = true
        defer { busy = false }
        do {
            let token = try await Auth.password(model.api, server: model.server, username: username.trimmingCharacters(in: .whitespaces), password: password)
            model.signedIn(token)
        } catch {
            self.error = (error as? APIError)?.message ?? "Sign-in failed"
        }
    }
}
