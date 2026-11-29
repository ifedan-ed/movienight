import SwiftUI
import MovieNightKit

/// "Who's watching?": the account's profiles as tiles, and a PIN pad for a
/// profile that has a PIN, as on the website and the TV. Shown once per
/// start and after each sign-in on an account with more than one profile
/// (AppModel.checkProfiles); Profile → Switch profile opens it too, and
/// only then can it be closed without picking.
struct WhoView: View {
    @Environment(AppModel.self) private var model
    let closable: Bool
    @State private var profiles: [Profile]?
    @State private var loadError: String?
    @State private var chosen: Profile?
    @State private var busy: Int?
    @State private var error: String?

    var body: some View {
        NavigationStack {
            Group {
                if let chosen {
                    PinPad(profile: chosen, busy: busy == chosen.id, error: error) { pin in
                        Task { await pick(chosen, pin: pin) }
                    }
                } else if let profiles {
                    ScrollView {
                        VStack(spacing: 28) {
                            Text("Who's watching?").font(.largeTitle.weight(.bold))
                            LazyVGrid(columns: [GridItem(.adaptive(minimum: 120), spacing: 18)], spacing: 22) {
                                ForEach(profiles) { p in tile(p) }
                            }
                            .frame(maxWidth: 440)
                            if let error { Text(error).foregroundStyle(.red).multilineTextAlignment(.center) }
                        }
                        .padding(.horizontal)
                        .padding(.vertical, 40)
                        .frame(maxWidth: .infinity)
                    }
                    .scrollBounceBehavior(.basedOnSize)
                } else if let loadError {
                    ErrorBox(message: loadError) { Task { await load() } }
                } else {
                    ProgressView()
                }
            }
            .toolbar {
                if chosen != nil {
                    ToolbarItem(placement: .cancellationAction) { Button("Back") { chosen = nil; error = nil } }
                } else if closable {
                    ToolbarItem(placement: .cancellationAction) { Button("Cancel") { model.closePicker() } }
                }
            }
        }
        .task { await load() }
    }

    private func tile(_ p: Profile) -> some View {
        Button {
            Task { await pick(p, pin: "") }
        } label: {
            VStack(spacing: 8) {
                ZStack {
                    AvatarView(name: p.name, avatar: p.avatar, colour: p.colour, size: 104)
                    if busy == p.id {
                        RoundedRectangle(cornerRadius: 23).fill(.black.opacity(0.45)).frame(width: 104, height: 104)
                        ProgressView().tint(.white)
                    }
                }
                .overlay {
                    if p.active {
                        RoundedRectangle(cornerRadius: 26, style: .continuous).stroke(Color.accentColor, lineWidth: 3).padding(-5)
                    }
                }
                HStack(spacing: 4) {
                    Text(p.name).font(.headline).lineLimit(1)
                    if p.pin { Image(systemName: "lock.fill").font(.caption).foregroundStyle(.secondary) }
                }
            }
        }
        .buttonStyle(.plain)
        .accessibilityLabel(p.pin ? "\(p.name), PIN" : p.name)
        .accessibilityIdentifier("profile-\(p.id)")
    }

    private func load() async {
        loadError = nil
        do {
            // Always asked afresh: a profile added or given a PIN elsewhere must show.
            let p: ProfilesOut = try await model.api.get("/api/v1/profiles")
            profiles = p.items
        } catch {
            loadError = (error as? APIError)?.message ?? "Something went wrong"
        }
    }

    private func pick(_ p: Profile, pin: String) async {
        guard busy == nil else { return }
        if p.pin && pin.isEmpty { error = nil; chosen = p; return }
        busy = p.id
        error = nil
        do {
            try await model.select(p, pin: pin)
        } catch {
            self.error = (error as? APIError)?.message ?? error.localizedDescription
            UINotificationFeedbackGenerator().notificationOccurred(.error)
        }
        busy = nil
    }
}

/// Four dots and the digits, as on the website. The fourth digit sends it;
/// a wrong PIN empties the pad again.
struct PinPad: View {
    let profile: Profile
    let busy: Bool
    let error: String?
    let enter: (String) -> Void
    @State private var pin = ""

    var body: some View {
        VStack(spacing: 18) {
            AvatarView(name: profile.name, avatar: profile.avatar, colour: profile.colour, size: 76)
            Text(profile.name).font(.title2.weight(.bold))
            HStack(spacing: 16) {
                ForEach(0..<4, id: \.self) { i in
                    Circle().strokeBorder(i < pin.count ? Color.accentColor : .secondary, lineWidth: 2)
                        .background(Circle().fill(i < pin.count ? Color.accentColor : .clear))
                        .frame(width: 16, height: 16)
                }
            }
            .accessibilityElement()
            .accessibilityLabel("\(pin.count) of 4 digits")
            if let error { Text(error).foregroundStyle(.red).multilineTextAlignment(.center) }
            if busy { ProgressView() }
            LazyVGrid(columns: Array(repeating: GridItem(.fixed(84), spacing: 14), count: 3), spacing: 14) {
                ForEach(["1", "2", "3", "4", "5", "6", "7", "8", "9"], id: \.self) { key($0) }
                Color.clear.frame(width: 84, height: 64)
                key("0")
                Button { if !pin.isEmpty { pin.removeLast() } } label: {
                    Image(systemName: "delete.left").font(.title2).frame(width: 84, height: 64)
                }
                .accessibilityLabel("Delete")
                .accessibilityIdentifier("pin-Delete")
            }
        }
        .padding()
        .onChange(of: error) { _, e in if e != nil { pin = "" } }
        .sensoryFeedback(.selection, trigger: pin)
    }

    private func key(_ d: String) -> some View {
        Button {
            guard !busy, pin.count < 4 else { return }
            pin += d
            if pin.count == 4 { enter(pin) }
        } label: {
            Text(d).font(.title.weight(.semibold)).frame(width: 84, height: 64)
                .background(Color(.secondarySystemBackground), in: RoundedRectangle(cornerRadius: 16, style: .continuous))
        }
        .buttonStyle(.plain)
        .accessibilityIdentifier("pin-\(d)")
    }
}
