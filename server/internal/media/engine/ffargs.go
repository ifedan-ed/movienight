package engine

import (
	"fmt"
	"strconv"
	"strings"

	"movienight/server/internal/media/plan"
	"movienight/server/internal/media/probe"
	"movienight/server/internal/media/quality"
)

// HW is the hardware encoder a transcode uses (MEDIA_HWACCEL).
type HW struct {
	Kind   string // none, vaapi, qsv, nvenc
	Device string // the render node for vaapi and qsv (/dev/dri/renderD128)
}

// HWKinds are the values MEDIA_HWACCEL takes.
var HWKinds = []string{"none", "vaapi", "qsv", "nvenc"}

// Transcode settings. veryfast is the CPU preset that keeps a 1080p
// encode well ahead of playback on a few cores; CRF 23 is x264's own
// default quality. maxRate caps a burst so a home upload keeps up; a
// Quality preset lowers it to its own bitrate.
const (
	x264Preset = "veryfast"
	x264CRF    = "23"
	maxRate    = 10_000_000
	// maxWidth x maxHeight: a 4K source is scaled to fit 1080p when
	// transcoded. Encoding 4K on a CPU is several times slower than
	// playback.
	maxWidth, maxHeight = 1920, 1080
	// Uncapped AAC: stereo and 5.1.
	stereoRate, surroundRate = 160_000, quality.SurroundBitrate
)

// target is what a transcode makes: the picture's box and its bitrate
// ceiling, and the AAC sound's bitrates. Original's is the defaults above;
// a Quality preset's is its own row (plan.Parse took only a known id).
type target struct {
	boxW, boxH       int
	videoRate        int
	stereo, surround int
}

func targetOf(p plan.Plan) target {
	t := target{boxW: maxWidth, boxH: maxHeight, videoRate: maxRate, stereo: stereoRate, surround: surroundRate}
	if q, ok := quality.Lookup(p.Quality); ok && q.Capped() {
		t.boxW, t.boxH, t.videoRate, t.stereo = q.Width, q.Height, q.VideoBitrate, q.AudioBitrate
	}
	return t
}

// rate is a bitrate as ffmpeg writes it ("4000k").
func rate(bps int) string { return strconv.Itoa(bps/1000) + "k" }

// hlsArgs are ffmpeg's arguments for one HLS run of p, starting at
// segment start, writing fragmented MP4 segments into dir.
//
// Timestamps: -ss seeks the input to the segment's start, and -copyts with
// -start_at_zero keeps the file's own timeline (starting at zero), so a run
// started at any segment lines up with the playlist and with segments of
// an earlier run. A transcode forces a keyframe every SegmentSeconds of
// output, so every segment starts with one and is exactly that long; a
// remux can only cut at the file's own keyframes.
func hlsArgs(file string, pr *probe.Probe, p plan.Plan, start int, dir string, hw HW) []string {
	at := start * plan.SegmentSeconds
	args := []string{"-nostdin", "-hide_banner", "-loglevel", "error"}
	transcode := p.Mode == plan.Transcode
	if transcode {
		args = append(args, hwInit(hw)...)
	} else {
		// Old containers (AVI) can lack timestamps a remux needs.
		args = append(args, "-fflags", "+genpts")
	}
	if at > 0 {
		args = append(args, "-ss", strconv.Itoa(at))
	}
	args = append(args, "-copyts", "-start_at_zero", "-i", file)

	v, _ := pr.Video()
	t := targetOf(p)
	if transcode {
		args = append(args, "-filter_complex", videoFilter(v, p, t, hw)+"[v]", "-map", "[v]")
		args = append(args, videoEncoder(hw, t, p.Quality != "")...)
		// A keyframe at every segment boundary (t counts from the run's
		// start, which is itself on a boundary).
		args = append(args, "-force_key_frames", fmt.Sprintf("expr:gte(t,n_forced*%d)", plan.SegmentSeconds))
	} else {
		args = append(args, "-map", "0:"+strconv.Itoa(v.Index), "-c:v", "copy")
		if v.Codec == "hevc" {
			// Browsers (and Apple's HLS) take HEVC in MP4 only as hvc1.
			args = append(args, "-tag:v", "hvc1")
		}
	}

	if p.Audio >= 0 {
		args = append(args, "-map", "0:"+strconv.Itoa(p.Audio))
		if p.AudioCopy {
			args = append(args, "-c:a", "copy")
		} else {
			bitrate := t.stereo
			if p.Channels >= 6 {
				bitrate = t.surround
			}
			args = append(args, "-c:a", "aac", "-ac", strconv.Itoa(p.Channels), "-b:a", rate(bitrate))
		}
	} else {
		args = append(args, "-an")
	}
	args = append(args, "-sn", "-dn", "-map_metadata", "-1", "-map_chapters", "-1",
		// Sparse streams (a subtitle being burnt in) must not stall the muxer.
		"-max_muxing_queue_size", "4096",
		"-f", "hls", "-hls_time", strconv.Itoa(plan.SegmentSeconds), "-hls_segment_type", "fmp4",
		// frag_discont: each fragment's decode time (tfdt) is the file's own
		// time. Without it a run started at a later segment writes its
		// fragments from zero and puts the start in the init segment's edit
		// list as an empty edit; Safari applies that edit on top of the
		// player's own placement, so a resume at 19:08 buffers from 38:10
		// and never starts. hls.js ignores the edit, which hid it in Chrome.
		"-hls_segment_options", "movflags=+frag_discont",
		"-hls_fmp4_init_filename", "init.mp4", "-start_number", strconv.Itoa(start),
		// A segment appears under its name only once it is complete.
		"-hls_flags", "temp_file+independent_segments", "-hls_list_size", "0",
		"-hls_segment_filename", dir+"/%d.m4s", dir+"/ffmpeg.m3u8")
	return args
}

// videoFilter is the transcode's filter graph up to the encoder: the
// burnt-in subtitle, tone mapping, the size (fitted into t's box), and the
// pixel format the encoder takes (uploaded to the GPU for VAAPI and QSV).
func videoFilter(v probe.Stream, p plan.Plan, t target, hw HW) string {
	var b strings.Builder
	if p.Burn >= 0 {
		// The subtitle drawn over the picture; eof_action=pass keeps the
		// picture going after the last subtitle.
		fmt.Fprintf(&b, "[0:%d][0:%d]overlay=eof_action=pass", v.Index, p.Burn)
	} else {
		fmt.Fprintf(&b, "[0:%d]null", v.Index)
	}
	if p.ToneMap {
		// HDR (PQ or HLG) to SDR BT.709 with the Hable curve.
		b.WriteString(",zscale=t=linear:npl=100,format=gbrpf32le,zscale=p=bt709,tonemap=tonemap=hable:desat=0," +
			"zscale=t=bt709:m=bt709:r=tv")
	}
	// The size is worked out here rather than by ffmpeg's expressions, so
	// it is one exact number a test can read. scale keeps the picture's
	// shape on screen: it adjusts the sample aspect ratio to match.
	if w, h := quality.Fit(v.Width, v.Height, t.boxW, t.boxH); w != v.Width || h != v.Height {
		fmt.Fprintf(&b, ",scale=%d:%d", w, h)
	} else if v.Width <= 0 && v.Height > t.boxH {
		// ffprobe gave a height but no width: scale by the height alone.
		fmt.Fprintf(&b, ",scale=-2:%d", t.boxH)
	}
	switch hw.Kind {
	case "vaapi":
		b.WriteString(",format=nv12,hwupload")
	case "qsv":
		b.WriteString(",format=nv12,hwupload=extra_hw_frames=64")
	default:
		b.WriteString(",format=yuv420p")
	}
	return b.String()
}

// hwInit opens the hardware device before the input. The picture is
// decoded on the CPU and uploaded: slower than decoding on the GPU too, but
// it works with every filter (burn-in, tone mapping) and every source.
func hwInit(hw HW) []string {
	switch hw.Kind {
	case "vaapi":
		return []string{"-init_hw_device", "vaapi=hw:" + hw.Device, "-filter_hw_device", "hw"}
	case "qsv":
		return []string{"-init_hw_device", "vaapi=va:" + hw.Device, "-init_hw_device", "qsv=hw@va", "-filter_hw_device", "hw"}
	}
	return nil
}

// videoEncoder is the encoder and its rate control. Each keeps a constant
// quality under t's ceiling (-maxrate, with a two-second buffer), so a
// quiet scene costs less than the cap. VAAPI and QSV run at a constant
// quality with no ceiling for Original, as before; a Quality preset
// (capped) needs one, so they switch to VBR at its bitrate there.
func videoEncoder(hw HW, t target, capped bool) []string {
	maxrate, bufsize := rate(t.videoRate), rate(2*t.videoRate)
	switch hw.Kind {
	case "vaapi":
		if capped {
			return []string{"-c:v", "h264_vaapi", "-rc_mode", "VBR", "-b:v", maxrate, "-maxrate", maxrate, "-bufsize", bufsize,
				"-profile:v", "high"}
		}
		return []string{"-c:v", "h264_vaapi", "-rc_mode", "CQP", "-qp", "23", "-profile:v", "high"}
	case "qsv":
		if capped {
			return []string{"-c:v", "h264_qsv", "-preset", "veryfast", "-b:v", maxrate, "-maxrate", maxrate, "-bufsize", bufsize,
				"-profile:v", "high"}
		}
		return []string{"-c:v", "h264_qsv", "-preset", "veryfast", "-global_quality", "23", "-profile:v", "high"}
	case "nvenc":
		return []string{"-c:v", "h264_nvenc", "-preset", "p4", "-rc", "vbr", "-cq", "23", "-b:v", "0",
			"-maxrate", maxrate, "-bufsize", bufsize, "-profile:v", "high", "-forced-idr", "1"}
	}
	return []string{"-c:v", "libx264", "-preset", x264Preset, "-crf", x264CRF, "-maxrate", maxrate, "-bufsize", bufsize,
		"-profile:v", "high", "-sc_threshold", "0"}
}

// Playlist is the HLS playlist of a file: every segment listed from the
// start (a VOD playlist), so the player knows the length at once and can
// seek anywhere; a segment not made yet is made when it is asked for.
func Playlist(duration float64) []byte {
	var b strings.Builder
	b.WriteString("#EXTM3U\n#EXT-X-VERSION:7\n#EXT-X-PLAYLIST-TYPE:VOD\n#EXT-X-INDEPENDENT-SEGMENTS\n")
	fmt.Fprintf(&b, "#EXT-X-TARGETDURATION:%d\n#EXT-X-MEDIA-SEQUENCE:0\n#EXT-X-MAP:URI=\"hls/init.mp4\"\n", plan.SegmentSeconds)
	n := Segments(duration)
	for i := range n {
		d := float64(plan.SegmentSeconds)
		if i == n-1 {
			d = duration - float64(i*plan.SegmentSeconds)
		}
		fmt.Fprintf(&b, "#EXTINF:%.3f,\nhls/%d.m4s\n", d, i)
	}
	b.WriteString("#EXT-X-ENDLIST\n")
	return []byte(b.String())
}

// Segments is how many segments a file of duration seconds has.
func Segments(duration float64) int {
	n := int(duration) / plan.SegmentSeconds
	if float64(n*plan.SegmentSeconds) < duration-0.05 {
		n++
	}
	return max(n, 1)
}
