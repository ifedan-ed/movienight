import SwiftUI
import MovieNightKit

/// Search as the TV's own apps have it: tvOS's search keyboard at the top
/// (letters in a line, the remote's dictation and a paired phone's keyboard
/// work too), and the results below, updating as the words change: what a
/// library has first, then what it doesn't, then people. Moving down from
/// the keyboard goes into the results; Menu goes back up to it.
struct SearchView: View {
    @Environment(TVModel.self) private var model
    @State private var query = ""
    @State private var found: SearchOut?
    @State private var error: String?
    @State private var searching = false
    #if E2E
    /// Test builds: each search's words and the milliseconds from asking
    /// to the results being shown, read by the walkthrough
    /// (test6SearchTiming) to check that search is not slower.
    @State private var timings: [String] = []
    #endif

    var body: some View {
        ScrollView {
            LazyVStack(alignment: .leading, spacing: 20) {
                if let f = found {
                    if let c = f.corrected, !c.isEmpty {
                        Text("Showing results for \u{201C}\(c)\u{201D}").font(.callout).foregroundStyle(.secondary).padding(.horizontal, 80)
                    }
                    if !f.library.isEmpty {
                        CardRow(title: "In Your Library", id: "search-library") { ForEach(f.library) { PosterButton(card: $0) } }
                    }
                    if !f.tmdb.isEmpty {
                        CardRow(title: "Not in Your Library", id: "search-tmdb") { ForEach(f.tmdb) { PosterButton(card: $0) } }
                    }
                    if !f.people.isEmpty {
                        CardRow(title: "People", id: "search-people") {
                            ForEach(Array(f.people.enumerated()), id: \.offset) { _, p in PersonButton(person: p) }
                        }
                    }
                    if f.library.isEmpty && f.tmdb.isEmpty && f.people.isEmpty {
                        Text(f.note ?? "Nothing found").foregroundStyle(.secondary).frame(maxWidth: .infinity).padding(60)
                    }
                } else if let error {
                    Text(error).foregroundStyle(.secondary).frame(maxWidth: .infinity).padding(60)
                } else if searching {
                    ProgressView().frame(maxWidth: .infinity).padding(60)
                }
            }
        }
        .searchable(text: $query, prompt: "Films, shows, people")
        .task(id: query) { await search() }
        #if E2E
        .overlay(alignment: .topLeading) {
            Text(timings.joined(separator: ";")).accessibilityIdentifier("search-timing")
                .font(.system(size: 8)).foregroundStyle(.white.opacity(0.05)).allowsHitTesting(false)
        }
        #endif
    }

    /// Waits a moment after the last letter, so typing a word asks once.
    private func search() async {
        let q = query.trimmingCharacters(in: .whitespaces)
        guard !q.isEmpty else { found = nil; error = nil; return }
        try? await Task.sleep(nanoseconds: 350_000_000)
        if Task.isCancelled { return }
        searching = true
        defer { searching = false }
        #if E2E
        let asked = ContinuousClock.now
        #endif
        do {
            let out: SearchOut = try await model.api.get("/api/v1/search?q=\(API.enc(q))")
            if Task.isCancelled { return }
            found = out
            error = nil
            #if E2E
            let ms = (ContinuousClock.now - asked).components
            timings.append("\(q)=\(ms.seconds * 1000 + ms.attoseconds / 1_000_000_000_000_000)")
            #endif
        } catch is CancellationError {
        } catch {
            self.error = (error as? APIError)?.message ?? "Search didn't work"
        }
    }
}

/// A person as a round photo with their name: their page.
struct PersonButton: View {
    let id: Int?
    let name: String?
    let photo: String?
    /// What they are known for (search) or whom they play (a cast).
    var line: String? = nil

    init(person p: PersonHit) { id = p.id; name = p.name; photo = p.photo; line = p.knownFor }
    init(cast c: CastMember) { id = c.id; name = c.name; photo = c.photo; line = c.character }

    var body: some View {
        if let id {
            VStack(spacing: 14) {
                NavigationLink(value: Route.person(id)) {
                    TVImage(path: photo, size: "w185", width: 200)
                        .frame(width: 200, height: 200)
                        .clipShape(Circle())
                        .overlay {
                            if photo == nil { Image(systemName: "person.fill").font(.system(size: 70)).foregroundStyle(.secondary) }
                        }
                }
                .buttonStyle(.borderless)
                .accessibilityLabel(name ?? "")
                .accessibilityIdentifier("person-\(id)")
                VStack(spacing: 2) {
                    Text(name ?? "").font(.caption.weight(.semibold)).lineLimit(1)
                    if let line, !line.isEmpty { Text(line).font(.caption2).foregroundStyle(.secondary).lineLimit(1) }
                }
                .frame(width: 220)
            }
        }
    }
}
