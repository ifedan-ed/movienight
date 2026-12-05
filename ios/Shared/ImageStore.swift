import ImageIO
import UIKit

// Shared by the iPhone app and the Apple TV app (ios/Shared/, a source
// folder of both targets in project.yml).

/// Posters, backdrops and stills from the Movie Night server's own picture
/// store (/img/...). Kept in memory (decoded at the size shown, so a grid of
/// posters doesn't hold full-size bitmaps) and on disk (URLCache, used even
/// when stale, so pictures show offline). SwiftUI's AsyncImage keeps
/// nothing between screens, which made every poster load again on Back.
final class ImageStore: @unchecked Sendable {
    private let memory = NSCache<NSString, UIImage>()
    private let session: URLSession

    init(dir: URL) {
        memory.totalCostLimit = 120 * 1024 * 1024
        let config = URLSessionConfiguration.default
        config.urlCache = URLCache(memoryCapacity: 0, diskCapacity: 400 * 1024 * 1024, directory: dir)
        config.requestCachePolicy = .returnCacheDataElseLoad
        config.httpMaximumConnectionsPerHost = 6
        session = URLSession(configuration: config)
    }

    func cached(_ url: URL, width: CGFloat) -> UIImage? {
        memory.object(forKey: key(url, width))
    }

    func load(_ url: URL, width: CGFloat, headers: [String: String] = [:]) async -> UIImage? {
        if let hit = cached(url, width: width) { return hit }
        var req = URLRequest(url: url)
        headers.forEach { req.setValue($1, forHTTPHeaderField: $0) }
        guard let (data, response) = try? await session.data(for: req),
              (response as? HTTPURLResponse).map({ (200..<300).contains($0.statusCode) }) ?? false else { return nil }
        guard let image = Self.downsample(data, width: width) else { return nil }
        memory.setObject(image, forKey: key(url, width), cost: Int(image.size.width * image.size.height * image.scale * image.scale * 4))
        return image
    }

    func clearMemory() { memory.removeAllObjects() }

    private func key(_ url: URL, _ width: CGFloat) -> NSString { "\(Int(width))|\(url.absoluteString)" as NSString }

    /// Decodes at the size it is drawn (points × the screen's scale).
    static func downsample(_ data: Data, width: CGFloat) -> UIImage? {
        let scale = UIScreen.main.scale
        guard let src = CGImageSourceCreateWithData(data as CFData, [kCGImageSourceShouldCache: false] as CFDictionary) else { return nil }
        let opts: [CFString: Any] = [
            kCGImageSourceCreateThumbnailFromImageAlways: true,
            kCGImageSourceShouldCacheImmediately: true,
            kCGImageSourceCreateThumbnailWithTransform: true,
            kCGImageSourceThumbnailMaxPixelSize: max(64, width * scale * 1.6),
        ]
        guard let cg = CGImageSourceCreateThumbnailAtIndex(src, 0, opts as CFDictionary) else { return nil }
        return UIImage(cgImage: cg, scale: scale, orientation: .up)
    }
}
