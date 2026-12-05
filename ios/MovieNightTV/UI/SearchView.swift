import SwiftUI
import MovieNightKit

/// Search as the TV's own apps have it: tvOS's search keyboard at the top
/// (letters in a line, the remote's dictation and a paired phone's keyboard
/// work too), and the results below, updating as the words change: what a
/// library has first, then what it doesn't, then people. Moving down from
/// the keyboard goes into the results; Menu goes back up to it.
///
/// A described plot (best said with the Siri Remote's dictation) also gets
/// the AI's best guess, as on the iPhone: a "Best Guess" row, asked only
/// after the normal results are on screen and shown when it arrives
/// (MovieNightKit's BestGuess has its rules). Search itself never waits
/// for it.
struct SearchView: View {
    @Environment(TVModel.self) private var model
    @State private var query = ""
    @State private var found: SearchOut?
    @State private var error: String?
    @State private var searching = false
    /// The AI's best guess for the words on screen, once it has answered.
    @State private var guess: Guess?
    /// Whether the last change of the words came in one go (dictation, a
    /// paired phone's keyboard): the guess is then asked at once.
    @State private var said = false
    /// Whether a result has had the focus since the words last changed (a
    /// guess arriving then goes below the title rows). Typing means the
    /// focus is on the keyboard again, so a change of the words clears it.
    @State private var inResults = false
    /// The title of the result with the focus, for the guess's reason.
    @State private var focusedTitle: String?
    #if E2E
    /// Test builds: each search's words and the milliseconds from asking
    /// to the results being shown, read by the walkthrough
    /// (test6SearchTiming) to check that search is not slower.
    @State private var timings: [String] = []
    /// Test builds started with MN_E2E_NO_GUESS=1 never ask for the guess:
    /// the walkthrough times search with and without it in one run, on
    /// the same simulator and network (test6SearchTiming).
    private static let e2eNoGuess = ProcessInfo.processInfo.environment["MN_E2E_NO_GUESS"] == "1"
    #endif

    /// The AI's answer for `words` (nil when the call failed), and where its
    /// row went when it arrived.
    struct Guess {
        let words: String
        let out: AiGuessOut?
        let onTop: Bool
    }

    var body: some View {
        ScrollView {
            LazyVStack(alignment: .leading, spacing: 20) {
                if let f = found {
                    if let c = f.corrected, !c.isEmpty {
                        Text("Showing results for \u{201C}\(c)\u{201D}").font(.callout).foregroundStyle(.secondary).padding(.horizontal, 80)
                    }
                    let g = guess
                    ForEach(BestGuess.rows(guess: g != nil, onTop: g?.onTop ?? true, library: !f.library.isEmpty,
                                           tmdb: !f.tmdb.isEmpty, people: !f.people.isEmpty), id: \.self) { row in
                        switch row {
                        case "guess": if let g { guessRow(g) }
                        case "library":
                            CardRow(title: "In Your Library", id: "search-library") { ForEach(f.library) { PosterButton(card: $0) } }
                        case "tmdb":
                            CardRow(title: "Not in Your Library", id: "search-tmdb") { ForEach(f.tmdb) { PosterButton(card: $0) } }
                        default:
                            CardRow(title: "People", id: "search-people") {
                                ForEach(Array(f.people.enumerated()), id: \.offset) { _, p in PersonButton(person: p) }
                            }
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
            // A poster taking the focus says so (as it tells Home's
            // spotlight): the person is in the results.
            .environment(\.spotlight, { spot in
                inResults = true
                focusedTitle = spot.title
            })
        }
        .searchable(text: $query, prompt: "Films, shows, people")
        .onChange(of: query) { old, new in
            said = BestGuess.inOneGo(before: old, after: new)
            inResults = false
        }
        .task(id: query) { await search() }
        #if E2E
        .overlay(alignment: .topLeading) {
            Text(timings.joined(separator: ";")).accessibilityIdentifier("search-timing")
                .font(.system(size: 8)).foregroundStyle(.white.opacity(0.05)).allowsHitTesting(false)
        }
        #endif
    }

    /// The "Best Guess" row: the guesses as posters, with the focused one's
    /// reason under them (the first one's until one has the focus), as the
    /// iPhone shows each one's. No guess: the server's words for why, or
    /// that the AI didn't answer, as the iPhone says.
    @ViewBuilder
    private func guessRow(_ g: Guess) -> some View {
        let matches = g.out?.matches ?? []
        if matches.isEmpty {
            VStack(alignment: .leading, spacing: 12) {
                Text("Best Guess").font(.title3.weight(.semibold))
                Text(g.out == nil ? "The AI didn't answer this time." : g.out?.note ?? "No guess for this description.")
                    .foregroundStyle(.secondary)
                    .accessibilityIdentifier("best-guess-note")
            }
            .padding(.horizontal, 80)
        } else {
            VStack(alignment: .leading, spacing: 0) {
                CardRow(title: "Best Guess", id: "search-guess") { ForEach(matches, id: \.card.key) { PosterButton(card: $0.card) } }
                let why = (matches.first { $0.card.title == focusedTitle } ?? matches[0]).why ?? ""
                if !why.isEmpty {
                    Text(why).font(.callout).italic().foregroundStyle(.secondary).lineLimit(2)
                        .padding(.horizontal, 80)
                        .accessibilityIdentifier("best-guess-why")
                }
            }
        }
    }

    /// Waits a moment after the last letter, so typing a word asks once.
    /// The normal results are shown as soon as they come; only then, for a
    /// described plot, is the AI asked (after a longer pause for typed
    /// words), in the same task, so new words cancel it.
    private func search() async {
        let q = query.trimmingCharacters(in: .whitespaces)
        if guess?.words != q { guess = nil }
        guard !q.isEmpty else { found = nil; error = nil; return }
        try? await Task.sleep(nanoseconds: 350_000_000)
        if Task.isCancelled { return }
        guard let out = await results(q), out.ai else { return }
        #if E2E
        if Self.e2eNoGuess { return }
        #endif
        try? await Task.sleep(nanoseconds: UInt64(BestGuess.pauseMs(said: said)) * 1_000_000)
        if Task.isCancelled { return }
        // The model may think as long as the server waits (the iPhone app
        // waits as long). A failure shows as such; a cancel (new words) not.
        do {
            let got: AiGuessOut = try await model.api.get("/api/v1/search/ai?q=\(API.enc(q))", timeout: 190)
            if Task.isCancelled { return }
            guess = Guess(words: q, out: got, onTop: BestGuess.onTop(inResults: inResults))
        } catch {
            if Task.isCancelled || error is CancellationError { return }
            guess = Guess(words: q, out: nil, onTop: BestGuess.onTop(inResults: inResults))
        }
    }

    /// The normal results for `q`, shown at once; nil when they failed or
    /// newer words came first.
    private func results(_ q: String) async -> SearchOut? {
        searching = true
        defer { searching = false }
        #if E2E
        let asked = ContinuousClock.now
        #endif
        do {
            let out: SearchOut = try await model.api.get("/api/v1/search?q=\(API.enc(q))")
            if Task.isCancelled { return nil }
            found = out
            error = nil
            #if E2E
            let ms = (ContinuousClock.now - asked).components
            timings.append("\(q)=\(ms.seconds * 1000 + ms.attoseconds / 1_000_000_000_000_000)")
            #endif
            return out
        } catch is CancellationError {
        } catch {
            self.error = (error as? APIError)?.message ?? "Search didn't work"
        }
        return nil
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
