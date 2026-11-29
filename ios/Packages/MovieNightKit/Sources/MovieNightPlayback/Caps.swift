import AVFoundation
import VideoToolbox
import MovieNightKit

/// What this iPhone plays without the server converting anything, in the
/// server's vocabulary (POST /watch `caps`). The server then sends the file
/// as it is when everything in it is listed, copies the streams into HLS
/// when only the container is the problem (MKV, which AVPlayer can't open),
/// and converts only what isn't listed: a phone that decodes HEVC gets
/// HEVC, Dolby Digital and Dolby Digital Plus reach it untouched (iOS
/// decodes them, mixes them down for the speaker, and passes them on to an
/// AirPlay receiver), and DTS or TrueHD, which no iPhone decodes, become AAC.
///
/// Only what AVPlayer is known to play is listed, so the server never sends
/// something that stays silent or black: no VP9 or WebM (AVPlayer has no
/// WebM), no Opus or FLAC (not in AVPlayer's HLS), and AV1 only on a phone
/// with an AV1 decoder (iPhone 15 Pro and later).
public enum Caps {
    public static func current() -> WatchCaps {
        var video = ["h264"]
        if VTIsHardwareDecodeSupported(kCMVideoCodecType_HEVC) { video.append("hevc") }
        if VTIsHardwareDecodeSupported(kCMVideoCodecType_AV1) { video.append("av1") }
        let audio = ["aac", "mp3", "ac3", "eac3"]
        return WatchCaps(
            // The server's vocabulary has MP4 and WebM as containers; an MKV
            // is copied into HLS (cheap, nothing converted).
            directContainers: ["mp4"],
            directVideo: video,
            directAudio: audio,
            hlsVideo: video,
            hlsAudio: audio,
            // 5.1 converted sound plays everywhere: iOS mixes it down for the
            // phone's speaker and headphones and keeps it whole for AirPlay.
            audioChannels: 6
        )
    }
}
