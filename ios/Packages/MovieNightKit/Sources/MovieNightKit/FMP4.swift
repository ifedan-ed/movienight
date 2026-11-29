import Foundation

/// Just enough of fragmented MP4 (ISO BMFF) to read where an HLS segment of
/// the media service really starts.
///
/// Why: the media service's playlist lists every segment as exactly six
/// seconds, but a remux (the picture copied, not encoded again) can only
/// cut at the file's own keyframes, so a segment can start seconds away
/// from where the playlist puts it; and segments made by different ffmpeg
/// runs (a seek far ahead starts a new run) can even overlap. Each segment
/// carries the file's own times in its `tfdt` box (ffmpeg's -copyts and
/// frag_discont, server/internal/media/engine/ffargs.go), so reading the
/// first few kilobytes of a segment says exactly where it begins on the
/// file's clock. HLSClock.swift uses that to place the player's position on
/// the file's clock, which is what subtitles, chapters, skip marks and the
/// resume point are timed on.
public enum FMP4 {
    public struct Track: Hashable, Sendable {
        public var id: UInt32
        public var timescale: UInt32
        /// "vide" or "soun".
        public var handler: String
    }

    /// The tracks of an init segment (moov → trak → tkhd, mdhd, hdlr).
    public static func tracks(initSegment data: Data) -> [Track] {
        let b = [UInt8](data)
        var out: [Track] = []
        for moov in boxes(b, 0, b.count) where moov.type == "moov" {
            for trak in boxes(b, moov.body, moov.end) where trak.type == "trak" {
                var id: UInt32?
                var scale: UInt32?
                var handler = ""
                for child in boxes(b, trak.body, trak.end) {
                    if child.type == "tkhd" {
                        let v = b[child.body]
                        id = u32(b, child.body + 4 + (v == 1 ? 16 : 8))
                    } else if child.type == "mdia" {
                        for m in boxes(b, child.body, child.end) {
                            if m.type == "mdhd" {
                                let v = b[m.body]
                                scale = u32(b, m.body + 4 + (v == 1 ? 16 : 8))
                            } else if m.type == "hdlr", m.body + 12 <= m.end {
                                handler = String(decoding: b[(m.body + 8)..<(m.body + 12)], as: UTF8.self)
                            }
                        }
                    }
                }
                if let id, let scale, scale > 0 { out.append(Track(id: id, timescale: scale, handler: handler)) }
            }
        }
        return out
    }

    /// Where a media segment's first sample of each track begins, in
    /// seconds on the file's clock: the fragment's base decode time (tfdt)
    /// plus the first sample's composition offset (trun), which is when that
    /// sample is shown. Only the first `moof` is read, so the head of the
    /// segment (a few kilobytes) is enough.
    public static func starts(segment data: Data, tracks: [Track]) -> [UInt32: Double] {
        let b = [UInt8](data)
        var out: [UInt32: Double] = [:]
        guard let moof = boxes(b, 0, b.count).first(where: { $0.type == "moof" }) else { return out }
        for traf in boxes(b, moof.body, moof.end) where traf.type == "traf" {
            var trackID: UInt32?
            var decode: UInt64?
            var offset: Int64 = 0
            for c in boxes(b, traf.body, traf.end) {
                switch c.type {
                case "tfhd":
                    trackID = u32(b, c.body + 4)
                case "tfdt":
                    decode = b[c.body] == 1 ? u64(b, c.body + 4) : u32(b, c.body + 4).map(UInt64.init)
                case "trun":
                    offset = firstCompositionOffset(b, c) ?? 0
                default:
                    break
                }
            }
            guard let trackID, let decode, let track = tracks.first(where: { $0.id == trackID }) else { continue }
            out[trackID] = (Double(decode) + Double(offset)) / Double(track.timescale)
        }
        return out
    }

    /// The video track's start, or the first track's when there is no video.
    public static func videoStart(segment: Data, tracks: [Track]) -> Double? {
        let s = starts(segment: segment, tracks: tracks)
        if let v = tracks.first(where: { $0.handler == "vide" }), let t = s[v.id] { return t }
        return tracks.lazy.compactMap { s[$0.id] }.first
    }

    // ------------------------------------------------------------ boxes

    struct Box { var type: String; var body: Int; var end: Int }

    /// The boxes between `start` and `end`; a box that runs past the data
    /// (a segment's head, cut short) ends the list.
    static func boxes(_ b: [UInt8], _ start: Int, _ end: Int) -> [Box] {
        var out: [Box] = []
        var o = start
        while o + 8 <= end {
            guard let size32 = u32(b, o) else { break }
            let type = String(decoding: b[(o + 4)..<(o + 8)], as: UTF8.self)
            var size = Int(size32)
            var header = 8
            if size32 == 1 {
                guard let big = u64(b, o + 8) else { break }
                size = Int(big)
                header = 16
            } else if size32 == 0 {
                size = end - o
            }
            if size < header { break }
            // A box cut off by the end of what was fetched is still read as
            // far as it goes: the moof's first boxes are what matter.
            out.append(Box(type: type, body: o + header, end: min(o + size, end)))
            o += size
        }
        return out
    }

    /// The first sample's composition time offset in a trun, if it has them
    /// (flag 0x800). Version 1 offsets are signed.
    private static func firstCompositionOffset(_ b: [UInt8], _ box: Box) -> Int64? {
        guard box.body + 8 <= box.end, let flagsWord = u32(b, box.body) else { return nil }
        let version = flagsWord >> 24
        let flags = flagsWord & 0x00FF_FFFF
        guard flags & 0x800 != 0 else { return nil }
        var o = box.body + 8 // fullbox header + sample_count
        if flags & 0x1 != 0 { o += 4 } // data_offset
        if flags & 0x4 != 0 { o += 4 } // first_sample_flags
        if flags & 0x100 != 0 { o += 4 } // sample_duration
        if flags & 0x200 != 0 { o += 4 } // sample_size
        if flags & 0x400 != 0 { o += 4 } // sample_flags
        guard let raw = u32(b, o) else { return nil }
        return version == 0 ? Int64(raw) : Int64(Int32(bitPattern: raw))
    }

    static func u32(_ b: [UInt8], _ o: Int) -> UInt32? {
        guard o >= 0, o + 4 <= b.count else { return nil }
        return UInt32(b[o]) << 24 | UInt32(b[o + 1]) << 16 | UInt32(b[o + 2]) << 8 | UInt32(b[o + 3])
    }

    static func u64(_ b: [UInt8], _ o: Int) -> UInt64? {
        guard let hi = u32(b, o), let lo = u32(b, o + 4) else { return nil }
        return UInt64(hi) << 32 | UInt64(lo)
    }
}
