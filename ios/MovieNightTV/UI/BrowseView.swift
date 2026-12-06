import SwiftUI
import MovieNightKit

/// Browse Movies or Browse Shows (opened from the Movies or Shows tab, the
/// website's Discover): the sort and the genre as a row of choices, then a
/// grid of posters that loads more as the focus nears its end (TMDB's
/// titles through the server, those in a library ticked).
struct BrowseView: View {
    @Environment(TVModel.self) private var model
    let media: String
    @State private var sort = BrowseView.sorts[0].0
    @State private var genre: Int?
    @State private var genres: [Genre] = []
    @State private var pager = Pager()

    static let sorts = [("popularity.desc", "Popular"), ("vote_average.desc", "Top Rated"), ("primary_release_date.desc", "Newest")]

    /// `genre`: the genre chosen on the tab (nil: All Genres); it can be
    /// changed here like the sort.
    init(media: String, genre: Int? = nil) {
        self.media = media
        _genre = State(initialValue: genre)
    }

    /// The page's name, and the Browse choice's on the tab.
    static func title(_ media: String) -> String { media == "tv" ? "Browse Shows" : "Browse Movies" }

    private var path: String {
        "/api/v1/discover?media=\(media)&sort=\(sort)" + (genre.map { "&genre=\($0)" } ?? "")
    }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 0) {
                Text(Self.title(media)).font(.title2.weight(.bold)).padding(.horizontal, 80).padding(.top, 20)
                    .accessibilityIdentifier("browse-title")
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: 24) {
                        ForEach(Self.sorts, id: \.0) { value, label in
                            Choice(label: label, on: sort == value) { sort = value }
                                .accessibilityIdentifier("sort-\(value)")
                        }
                        Divider().frame(height: 50).padding(.horizontal, 12)
                        Choice(label: "All Genres", on: genre == nil) { genre = nil }
                        ForEach(genres) { g in
                            Choice(label: g.name, on: genre == g.id) { genre = g.id }
                        }
                    }
                    .padding(.horizontal, 80)
                    .padding(.vertical, 30)
                }
                .scrollClipDisabled()
                .focusSection()
                PosterGrid(pager: pager)
                    .focusSection()
            }
        }
        .task(id: path) { await pager.reset(model, path) }
        .task {
            if genres.isEmpty, let g: GenresOut = try? await model.api.get("/api/v1/genres?media=\(media)") { genres = g.genres }
        }
    }
}

/// A choice in a row of choices (a sort, a genre, a season): filled when
/// it is the one in use.
struct Choice: View {
    let label: String
    let on: Bool
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            HStack(spacing: 10) {
                if on { Image(systemName: "checkmark") }
                Text(label)
            }
            .font(.callout.weight(.semibold))
        }
        // The one in use is filled; a tint on the bordered style coloured
        // its words the same gold as its fill, leaving them unreadable.
        .buttonStyle(ChoiceStyle(on: on))
        .accessibilityAddTraits(on ? .isSelected : [])
    }
}

/// A choice's look (also Movies' and Shows' Browse row): a capsule, gold with dark words when in use, grey with
/// light words otherwise; white and lifted under the focus, as tvOS's own
/// buttons.
struct ChoiceStyle: ButtonStyle {
    let on: Bool

    func makeBody(configuration: Configuration) -> some View {
        ChoiceLabel(configuration: configuration, on: on)
    }

    private struct ChoiceLabel: View {
        let configuration: Configuration
        let on: Bool
        @Environment(\.isFocused) private var focused

        var body: some View {
            configuration.label
                .padding(.horizontal, 30).padding(.vertical, 16)
                .foregroundStyle(focused || on ? Color.black : Color.primary)
                .background(focused ? Color.white : on ? Color.accentColor : Color.white.opacity(0.12), in: Capsule())
                .scaleEffect(focused ? 1.08 : configuration.isPressed ? 0.97 : 1)
                .shadow(color: .black.opacity(focused ? 0.4 : 0), radius: 12, y: 8)
                .animation(.easeOut(duration: 0.15), value: focused)
        }
    }
}
