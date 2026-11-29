import SwiftUI
import MovieNightKit

/// Search (GET /api/v1/search): titles in the library and every rated
/// title on TMDB, by name or by a described plot (typo-tolerant), whichever
/// holds the best match first; then people. A described plot can also get
/// the AI's best guess (/search/ai), shown on top when it answers.
struct SearchView: View {
    @Environment(AppModel.self) private var model
    @State private var text = ""
    @State private var query = ""
    @State private var media = ""
    @State private var page = 1
    @State private var result: SearchOut?
    @State private var guess: AiGuessOut?
    @State private var guessFailed = false
    @State private var loading = false
    @State private var error: String?

    private var maxChars: Int { model.me?.limits?.searchMaxChars ?? 200 }

    var body: some View {
        List {
            if query.isEmpty {
                Section("Try describing it") {
                    ForEach(["a heist that goes wrong", "80s comedies", "Tom Hanks", "space survival", "courtroom drama"], id: \.self) { idea in
                        Button(idea) { text = idea }
                    }
                }
            } else if let error, result == nil {
                ErrorBox(message: error) { Task { await search() } }.listRowBackground(Color.clear)
            } else if let r = result {
                if r.ai {
                    Section("Best guess") {
                        if let g = guess {
                            if g.matches.isEmpty {
                                Text(g.note ?? "No guess for this description.").foregroundStyle(.secondary)
                            }
                            ForEach(g.matches, id: \.card.key) { m in row(m.card, why: m.why) }
                        } else if guessFailed {
                            Text("The AI didn't answer this time.").foregroundStyle(.secondary)
                        } else {
                            HStack { ProgressView(); Text("Thinking").foregroundStyle(.secondary) }
                        }
                    }
                }
                if let fixed = r.corrected {
                    Text("Showing results for **\(fixed)**").font(.subheadline).foregroundStyle(.secondary)
                }
                ForEach(r.first == "tmdb" ? ["tmdb", "library"] : ["library", "tmdb"], id: \.self) { part in
                    if part == "library", !r.library.isEmpty {
                        Section("In your library") {
                            ForEach(r.library) { c in row(c) }
                            if r.more?.library == true { moreButton }
                        }
                    } else if part == "tmdb", !r.tmdb.isEmpty {
                        Section(r.library.isEmpty ? "Results" : "Not in your library") {
                            ForEach(r.tmdb) { c in row(c) }
                            if r.more?.tmdb == true { moreButton }
                        }
                    }
                }
                if !r.people.isEmpty {
                    Section("People") {
                        ScrollView(.horizontal, showsIndicators: false) {
                            HStack(alignment: .top, spacing: 14) {
                                ForEach(r.people.filter { $0.id != nil }, id: \.id) { p in
                                    NavigationLink(value: Route.person(p.id!)) {
                                        VStack(spacing: 6) {
                                            RemoteImage(path: p.photo, size: "w185", width: 72).frame(width: 72, height: 72).clipShape(Circle())
                                            Text(p.name ?? "").font(.caption.weight(.semibold)).lineLimit(2).multilineTextAlignment(.center)
                                        }
                                        .frame(width: 84)
                                    }
                                    .buttonStyle(.plain)
                                }
                            }
                        }
                        .listRowInsets(EdgeInsets(top: 8, leading: 16, bottom: 8, trailing: 16))
                        if r.more?.people == true { moreButton }
                    }
                }
                if let note = r.note { Text(note).font(.footnote).foregroundStyle(.secondary) }
                if r.library.isEmpty && r.tmdb.isEmpty && r.people.isEmpty {
                    ContentUnavailableView.search(text: query).listRowBackground(Color.clear)
                }
            } else if loading {
                ProgressView().frame(maxWidth: .infinity).listRowBackground(Color.clear)
            }
        }
        .listStyle(.insetGrouped)
        .navigationTitle("Search")
        .searchable(text: $text, placement: .navigationBarDrawer(displayMode: .always), prompt: "Titles, people, or describe a movie")
        .searchScopes($media) {
            Text("All").tag("")
            Text("Movies").tag("movie")
            Text("Shows").tag("tv")
        }
        .autocorrectionDisabled()
        .textInputAutocapitalization(.never)
        .task(id: text) {
            // A search once typing pauses, not per letter.
            try? await Task.sleep(nanoseconds: 380_000_000)
            if Task.isCancelled { return }
            let q = text.trimmingCharacters(in: .whitespaces)
            if q != query { query = q; page = 1 }
        }
        .task(id: "\(media)|\(query)|\(page)") { await search() }
        .overlay(alignment: .top) {
            if text.count > Int(Double(maxChars) * 0.9) {
                Text(text.count > maxChars ? "\(text.count - maxChars) characters too long" : "\(maxChars - text.count) characters left")
                    .font(.footnote).foregroundStyle(text.count > maxChars ? .red : .secondary).padding(4)
            }
        }
    }

    private var moreButton: some View {
        Button("Show more") { page += 1 }.disabled(loading)
    }

    private func row(_ c: Card, why: String? = nil) -> some View {
        NavigationLink(value: c.route) {
            HStack(spacing: 12) {
                RemoteImage(path: c.poster, size: "w154", width: 50).frame(width: 50, height: 75)
                    .clipShape(RoundedRectangle(cornerRadius: 6))
                VStack(alignment: .leading, spacing: 3) {
                    Text(c.title).font(.headline).lineLimit(2)
                    Text([c.year.map(String.init), c.mediaType == "tv" ? "Show" : "Movie", c.vote.map { "★ \(String(format: "%.1f", $0))" }]
                        .compactMap { $0 }.joined(separator: " · "))
                        .font(.subheadline).foregroundStyle(.secondary)
                    if let why { Text(why).font(.footnote).italic().foregroundStyle(.secondary) }
                }
            }
        }
    }

    private func search() async {
        guard !query.isEmpty else { result = nil; guess = nil; return }
        loading = true
        defer { loading = false }
        let base = "q=\(API.enc(query))" + (media.isEmpty ? "" : "&media=\(media)")
        do {
            let r: SearchOut = try await model.api.get("/api/v1/search?\(base)" + (page > 1 ? "&page=\(page)" : ""))
            if Task.isCancelled { return }
            let firstPage = page == 1
            result = r
            error = nil
            if r.ai && firstPage {
                guess = nil
                guessFailed = false
                // The model may think for minutes, as long as the server waits.
                do { guess = try await model.api.get("/api/v1/search/ai?\(base)", timeout: 190) } catch { if !Task.isCancelled { guessFailed = true } }
            }
        } catch is CancellationError {
        } catch {
            self.error = (error as? APIError)?.message ?? "Search failed"
        }
    }
}
