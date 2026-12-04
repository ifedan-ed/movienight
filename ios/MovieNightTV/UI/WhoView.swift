import SwiftUI
import MovieNightKit

/// "Who's watching?": the account's profiles as large tiles (a lock on
/// those with a PIN), then the PIN pad for a locked one. Shown once per
/// start and after each sign-in on an account with more than one profile,
/// and from Profile → Switch Profile (then Menu closes it).
struct WhoView: View {
    @Environment(TVModel.self) private var model
    let closable: Bool
    @State private var profiles: [Profile] = []
    @State private var error: String?
    @State private var asking: Profile?
    @State private var busy = false

    var body: some View {
        ZStack {
            LinearGradient(colors: [Color(white: 0.12), .black], startPoint: .top, endPoint: .bottom).ignoresSafeArea()
            if let p = asking {
                PinPadView(profile: p, cancel: { asking = nil })
            } else {
                VStack(spacing: 70) {
                    Text("Who's watching?").font(.system(size: 64, weight: .bold))
                    if let error {
                        ErrorState(message: error) { Task { await load() } }
                    } else if profiles.isEmpty {
                        ProgressView()
                    } else {
                        HStack(spacing: 60) {
                            ForEach(profiles) { p in tile(p) }
                        }
                        .focusSection()
                    }
                }
            }
        }
        .task { await load() }
        .onExitCommand { if asking != nil { asking = nil } else if closable { model.closePicker() } }
    }

    private func tile(_ p: Profile) -> some View {
        Button {
            if p.pin && !p.active { asking = p } else { Task { await choose(p) } }
        } label: {
            AvatarView(name: p.name, avatar: p.avatar, colour: p.colour, size: 220)
                .overlay(alignment: .bottomTrailing) {
                    if p.pin && !p.active {
                        Image(systemName: "lock.fill").font(.title3).foregroundStyle(.white)
                            .padding(14).background(.black.opacity(0.6), in: Circle()).padding(10)
                    }
                }
        }
        .buttonStyle(.card)
        .disabled(busy)
        .overlay(alignment: .bottom) {
            // The name under the tile, outside the button so it doesn't
            // scale with the focus; its top at the same line for every tile.
            Text(p.name).font(.headline).fixedSize()
                .alignmentGuide(.bottom) { d in d[.top] - 30 }
        }
        .accessibilityLabel(p.name + (p.pin ? ", PIN" : "") + (p.kid ? ", kid" : ""))
        .accessibilityIdentifier("profile-\(p.name)")
    }

    private func load() async {
        error = nil
        do {
            let out: ProfilesOut = try await model.api.get("/api/v1/profiles")
            profiles = out.items
        } catch {
            self.error = (error as? APIError)?.message ?? "Profiles didn't load"
        }
    }

    private func choose(_ p: Profile) async {
        busy = true
        defer { busy = false }
        do { try await model.select(p, pin: "") } catch { model.fail(error) }
    }
}

/// A profile's PIN, typed with the remote on a pad of large keys (1 to 9,
/// then Delete, 0); the fourth digit sends it. A wrong PIN says so and
/// empties the pad for another try.
struct PinPadView: View {
    @Environment(TVModel.self) private var model
    let profile: Profile
    let cancel: () -> Void
    @State private var pad = PinPad()
    @State private var error: String?
    @State private var busy = false
    @FocusState private var focusedKey: Int?

    private let rows: [[Int]] = [[1, 2, 3], [4, 5, 6], [7, 8, 9], [-1, 0, -2]]

    var body: some View {
        HStack(spacing: 140) {
            VStack(spacing: 40) {
                AvatarView(name: profile.name, avatar: profile.avatar, colour: profile.colour, size: 200)
                Text(profile.name).font(.title2.weight(.bold))
                HStack(spacing: 28) {
                    ForEach(0..<PinPad.length, id: \.self) { i in
                        Circle()
                            .fill(i < pad.digits.count ? Color.white : Color.white.opacity(0.18))
                            .frame(width: 34, height: 34)
                    }
                }
                .accessibilityElement()
                .accessibilityLabel("\(pad.digits.count) of \(PinPad.length) digits")
                .accessibilityIdentifier("pin-dots")
                Text(error ?? "Enter PIN").foregroundStyle(error == nil ? Color.secondary : Color.red)
                    .accessibilityIdentifier("pin-message")
            }
            .frame(width: 520)
            VStack(spacing: 24) {
                ForEach(rows, id: \.self) { row in
                    HStack(spacing: 24) {
                        ForEach(row, id: \.self) { key in keyButton(key) }
                    }
                }
            }
            .focusSection()
            .disabled(busy)
        }
        .onAppear { focusedKey = 1 }
    }

    @ViewBuilder private func keyButton(_ key: Int) -> some View {
        Button {
            press(key)
        } label: {
            Group {
                switch key {
                case -1: Image(systemName: "xmark")
                case -2: Image(systemName: "delete.left")
                default: Text("\(key)")
                }
            }
            .font(.system(size: 44, weight: .semibold))
            .frame(width: 130, height: 110)
        }
        .buttonStyle(.bordered)
        .focused($focusedKey, equals: key)
        .accessibilityLabel(key == -1 ? "Cancel" : key == -2 ? "Delete" : "\(key)")
        .accessibilityIdentifier(key == -1 ? "pin-cancel" : key == -2 ? "pin-delete" : "pin-\(key)")
    }

    private func press(_ key: Int) {
        switch key {
        case -1: cancel()
        case -2: pad.delete(); error = nil
        default:
            error = nil
            if pad.press(key) { Task { await send() } }
        }
    }

    private func send() async {
        busy = true
        defer { busy = false }
        do {
            try await model.select(profile, pin: pad.digits)
        } catch {
            self.error = (error as? APIError)?.message ?? "Wrong PIN"
            pad.clear()
            focusedKey = 1
        }
    }
}
