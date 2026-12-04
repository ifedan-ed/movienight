import ImageIO
import SwiftUI
import UIKit

/// A picture from the server, filling its frame; a quiet placeholder until
/// it comes (or when there is none).
struct RemoteImage: View {
    @Environment(AppModel.self) private var model
    let path: String?
    var size: String = "w342"
    /// The width it is drawn at, for decoding (not layout).
    var width: CGFloat = 160
    /// A full address that needs the token (Jellyfin's pictures through the server).
    var url: URL? = nil

    @State private var image: UIImage?

    private var resolved: URL? { url ?? model.api.image(path, size: size) }

    var body: some View {
        // The picture is an overlay, so it fills whatever frame it is given
        // and never widens the layout around it (a scaled-to-fill picture
        // in a ZStack would push a whole page wider than the screen).
        Rectangle().fill(Color(.secondarySystemFill))
            .overlay {
                if let image {
                    Image(uiImage: image).resizable().scaledToFill()
                        .transition(.opacity)
                }
            }
            .clipped()
        .task(id: resolved) {
            guard let u = resolved else { image = nil; return }
            if let hit = model.images.cached(u, width: width) { image = hit; return }
            let got = await model.images.load(u, width: width, headers: url != nil ? model.api.authHeaders : [:])
            withAnimation(.easeOut(duration: 0.15)) { image = got }
        }
        .accessibilityHidden(true)
    }
}
