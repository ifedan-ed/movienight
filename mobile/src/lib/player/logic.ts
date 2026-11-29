// The player's rules, without React or native code, so tests can load them
// (tests/player-logic.test.cjs). They follow the website's player
// (web/static/js/player/player.js): the same thresholds, steps and labels.
import type { MpvTrack } from "../../../modules/mpv-player/src/types";
import type { OnlineSubtitle, WatchCaps, WatchChapter, WatchOut, WatchReportIn, WatchSegment, WatchTrack } from "../types";

/** What mpv plays, in the server's vocabulary: everything in it. mpv
 * decodes every listed codec, so the server (and Jellyfin) sends the file
 * as it is whenever the vocabulary allows, MKV with DTS or TrueHD
 * included. The file itself is what seeks well: mpv reads its own index and
 * lands on the very second asked for. HLS made from an MKV by copying the
 * picture can only cut at the file's keyframes, while the playlist lists
 * every segment as 6 s; with keyframes further apart than that, a seek lands
 * minutes from where it was aimed (2026-11-28). HLS stays for what can't
 * be sent as the file: a transcode (a Quality choice, a burnt-in subtitle,
 * a codec outside the vocabulary).
 * Needs a server whose vocabulary has mkv, dts and truehd (an older one
 * refuses them): deploy the server before this reaches phones. */
export const CAPS: WatchCaps = {
  direct_containers: ["mp4", "webm", "mkv"],
  direct_video: ["h264", "hevc", "av1", "vp9", "vp8"],
  direct_audio: ["aac", "mp3", "opus", "flac", "ac3", "eac3", "vorbis", "alac", "dts", "truehd"],
  hls_video: ["h264", "hevc", "av1", "vp9", "vp8"],
  hls_audio: ["aac", "mp3", "opus", "flac", "ac3", "eac3", "vorbis", "alac"],
};

export const REPORT_EVERY_MS = 10_000; // between progress reports while playing
export const RESUME_MIN = 30;          // s: a resume point this early is not worth asking about
export const RESUME_MAX_SHARE = 0.95;  // nor one this close to the end
export const NEXT_BEFORE_END = 30;     // s before the end of an episode the Next button shows
export const SPEEDS = [0.5, 0.75, 1, 1.25, 1.5, 1.75, 2];
export const SIZES = [0.75, 0.9, 1, 1.15, 1.3, 1.5, 1.75, 2];
export const DELAY_STEP = 0.5;

export type Picture = "fit" | "fill" | "stretch" | "zoom-110" | "zoom-125" | "zoom-150";
export const PICTURES: [Picture, string][] = [
  ["fit", "Fit"], ["fill", "Fill"], ["stretch", "Stretch"],
  ["zoom-110", "Zoom 110%"], ["zoom-125", "Zoom 125%"], ["zoom-150", "Zoom 150%"],
];
/** mpv's settings for a picture mode: panscan crops to fill, keepaspect off
 * stretches, video-zoom enlarges. */
export function pictureSettings(p: Picture): { panscan: number; keepAspect: boolean; zoom: number } {
  const zoom = p.startsWith("zoom-") ? Number(p.slice(5)) / 100 : 1;
  return { panscan: p === "fill" ? 1 : 0, keepAspect: p !== "stretch", zoom };
}

/** The shape of the picture; null is the file's own. */
export const ASPECTS: [string | null, string][] = [[null, "Auto"], ["16:9", "16:9"], ["4:3", "4:3"], ["2.39:1", "2.39:1"]];

export const SKIP_LABEL: Record<WatchSegment["kind"], string> = {
  intro: "Skip intro", credits: "Skip credits", recap: "Skip recap", preview: "Skip preview", commercial: "Skip",
};

export function clock(s: number): string {
  s = Math.max(0, Math.floor(s || 0));
  const hr = Math.floor(s / 3600), m = Math.floor((s % 3600) / 60), sec = s % 60;
  const two = (n: number) => String(n).padStart(2, "0");
  return hr ? `${hr}:${two(m)}:${two(sec)}` : `${m}:${two(sec)}`;
}

export const signed = (d: number) => (d > 0 ? "+" : d < 0 ? "−" : "") + Math.abs(d).toFixed(1) + " s";

/** A track's name without the codec Jellyfin appends ("English - SUBRIP"). */
export const cleanLabel = (label: string) => label.replace(/ - (Default|SUBRIP|SRT|ASS|SSA|WEBVTT|PGSSUB)\b/gi, "");

/** The next value in a fixed list of steps, from the one nearest now. */
export function step(list: number[], current: number, dir: 1 | -1): number {
  let i = list.indexOf(current);
  if (i < 0) i = list.reduce((best, v, j) => (Math.abs(v - current) < Math.abs(list[best] - current) ? j : best), 0);
  return list[Math.max(0, Math.min(list.length - 1, i + dir))];
}

/** Ask "Resume from ...?" only for a point worth going back to. */
export function shouldAskResume(resume: number, duration: number): boolean {
  return resume >= RESUME_MIN && (!duration || resume < duration * RESUME_MAX_SHARE);
}

/** The marked stretch (intro, credits...) the play is in, if any. Its last
 * second doesn't count, so the button goes before the stretch ends. */
export function segmentAt(segments: WatchSegment[], t: number): WatchSegment | null {
  return segments.find((s) => t >= s.start_s && t < s.end_s - 1) ?? null;
}

/** Next episode shows at the end, in the credits, or in the last 30 s. */
export function showNext(info: Pick<WatchOut, "next">, t: number, duration: number, ended: boolean, seg: WatchSegment | null): boolean {
  if (!info.next) return false;
  return ended || seg?.kind === "credits" || (duration > 0 && t >= duration - NEXT_BEFORE_END);
}

/** What Skip does: the end of the stretch, or the next episode when the
 * credits run to the end of the file. */
export function skipTarget(seg: WatchSegment, info: Pick<WatchOut, "next">, duration: number): "next" | number {
  if (seg.kind === "credits" && info.next && seg.end_s >= duration - 2) return "next";
  return seg.end_s;
}

// ---------------------------------------------------------------------------
// Seeking. mpv takes a moment to get somewhere (longer when a new HLS
// segment has to be made), and until it is there it still reports where it
// was. The seek bar would snap back to the old second after a drag, and a
// second press of +10 s would count from the old second. A pending seek
// holds the target on screen until mpv reports a position near it, or
// finished seeking somewhere else, or SEEK_HOLD_MS passed.
// ---------------------------------------------------------------------------

/** A seek mpv has not finished: where to, when it was asked for, and
 * whether mpv has started seeking (buffering) since. */
export type PendingSeek = { target: number; at: number; started: boolean };

/** Seconds from the target that count as having arrived. */
export const SEEK_NEAR = 2;
/** The longest the target is held on screen. */
export const SEEK_HOLD_MS = 10_000;

/** Where a jump of `by` seconds goes: from the pending target when there is
 * one (presses add up), else from the position, within the film. */
export function jumpTarget(position: number, duration: number, pending: PendingSeek | null, by: number): number {
  const from = pending ? pending.target : position;
  const to = Math.max(0, from + by);
  return duration > 0 ? Math.min(to, Math.max(0, duration - 1)) : to;
}

/** Whether a position mpv reports ends the pending seek: it is near the
 * target, the hold ran out, or mpv started and finished seeking (it landed
 * where it landed; showing the target longer would be a lie). */
export function seekSettled(pending: PendingSeek, position: number, seekingNow: boolean, now: number): boolean {
  if (Math.abs(position - pending.target) <= SEEK_NEAR) return true;
  if (now - pending.at >= SEEK_HOLD_MS) return true;
  return pending.started && !seekingNow;
}

export function chapterAt(chapters: WatchChapter[], t: number): number {
  return chapters.reduce((cur, c, i) => (c.start_s <= t ? i : cur), -1);
}

// ---------------------------------------------------------------------------
// Tracks: the server names them by Jellyfin's stream index; mpv by its own
// ids. An embedded stream's Jellyfin index is its index in the file, which
// mpv reports as ff-index. Text and ASS subtitles also have a proxy address.
// ---------------------------------------------------------------------------

export type SubtitlePlan =
  | { do: "off" }
  | { do: "select"; id: number }
  | { do: "add"; url: string; title: string; lang?: string }
  | { do: "burn"; index: number };

/** How to show a subtitle: mpv's own copy of an embedded track when the
 * file itself plays (styles, fonts and picture subtitles included), the
 * proxy's file otherwise, and a picture subtitle mpv can't reach burnt in
 * by Jellyfin, as on the website. */
export function planSubtitle(t: WatchTrack | null, mode: WatchOut["mode"], tracks: MpvTrack[], abs: (path: string) => string): SubtitlePlan {
  if (!t) return { do: "off" };
  if (mode === "direct" && !t.external) {
    const own = tracks.find((m) => m.type === "sub" && !m.external && m.ffIndex === t.index);
    if (own) return { do: "select", id: own.id };
  }
  if (t.url) {
    const url = abs(t.url);
    const added = tracks.find((m) => m.type === "sub" && m.external && m.externalFilename === url);
    if (added) return { do: "select", id: added.id };
    return { do: "add", url, title: cleanLabel(t.label), lang: t.language ?? undefined };
  }
  if (t.kind === "image") return { do: "burn", index: t.index };
  return { do: "off" };
}

export type AudioPlan = { do: "select"; id: number } | { do: "restart" };

/** Another audio track: mpv switches by itself when it has the file; HLS
 * carries one audio track, so the server makes a new stream with it. */
export function planAudio(index: number, mode: WatchOut["mode"], tracks: MpvTrack[]): AudioPlan {
  if (mode === "direct") {
    const own = tracks.find((m) => m.type === "audio" && !m.external && m.ffIndex === index);
    if (own) return { do: "select", id: own.id };
  }
  return { do: "restart" };
}

/** One report (POST /api/v1/watch/report), as the website sends it. A
 * subtitle found online is Movie Night's, not one of the file's, so only
 * the file's own tracks are reported. */
export function reportBody(info: Pick<WatchOut, "ticket" | "mode">, event: WatchReportIn["event"], s: {
  position: number; duration: number; paused: boolean; audio: number | null; subtitle: SubKey | null;
}): WatchReportIn {
  return {
    ticket: info.ticket, event, position_s: Math.max(0, s.position || 0), duration_s: s.duration || 0,
    paused: s.paused, transcoded: info.mode === "hls",
    ...(s.audio != null ? { audio: s.audio } : {}), ...(typeof s.subtitle === "number" ? { subtitle: s.subtitle } : {}),
  };
}

// ---------------------------------------------------------------------------
// Subtitles found online (Download subtitles). They are tracks of the
// playing file for the household, named "o<id>" beside the file's own
// stream indexes, as on the website (and in PUT .../subtitle-choice).
// ---------------------------------------------------------------------------

/** A subtitle in the menu: the file's stream index, or "o<id>" for one found online. */
export type SubKey = number | `o${number}`;

export const onlineKey = (id: number): SubKey => `o${id}`;

/** The stored subtitle a key names, if it is one. */
export function onlineOf(key: SubKey | null, online: OnlineSubtitle[]): OnlineSubtitle | null {
  if (typeof key !== "string") return null;
  const id = Number(key.slice(1));
  return online.find((o) => o.id === id) ?? null;
}

/** A stored subtitle as a track mpv adds by its address. */
export function onlineTrack(o: OnlineSubtitle): WatchTrack {
  return { index: -1, label: o.label, codec: o.kind, default: false, kind: o.kind, url: o.url, external: true, language: o.language || null };
}

/** The track a key names: the file's own, or a stored one found online. */
export function trackOf(key: SubKey | null, info: Pick<WatchOut, "subtitles">, online: OnlineSubtitle[]): WatchTrack | null {
  if (key == null) return null;
  if (typeof key === "number") return info.subtitles.find((s) => s.index === key) ?? null;
  const o = onlineOf(key, online);
  return o ? onlineTrack(o) : null;
}

/** The subtitle a play starts with: a stored online one when the server
 * says so, else the file's track it names. */
export function startingSub(info: Pick<WatchOut, "subtitle_index" | "subtitle_online_id" | "online_subtitles">): SubKey | null {
  if (info.subtitle_online_id != null && info.online_subtitles.some((o) => o.id === info.subtitle_online_id)) return onlineKey(info.subtitle_online_id);
  return info.subtitle_index ?? null;
}

/** PUT .../subtitle-choice's body for a pick (null: Off). */
export function choiceBody(ticket: string, key: SubKey | null, t: WatchTrack | null) {
  return {
    ticket, track: key == null ? "" : String(key), language: t?.language || "",
    forced: !!t?.forced, hearing_impaired: !!t?.hearing_impaired,
  };
}

/** A result's lines in the search list: its release name and where it is from. */
export function resultLines(r: { release: string; source_label: string; downloads: number }): { name: string; meta: string } {
  const name = r.release.split("\n")[0] || r.source_label;
  const meta = [r.source_label, r.downloads ? `${r.downloads.toLocaleString("en")} downloads` : null].filter(Boolean).join(" · ");
  return { name, meta };
}
