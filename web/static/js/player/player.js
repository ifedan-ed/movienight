// Movie Night's own player ("Play here"). The server hands it a stream
// ticket and the file's tracks, chapters and segments
// (POST /api/v1/title/{media}/{id}/watch); every byte comes through Movie
// Night's stream proxy, so the browser never holds a Jellyfin key.
//
// Playback: the file itself in the <video> element when the browser can
// play it; Jellyfin's HLS otherwise, through hls.js, or Safari's own HLS.
// Another audio track, or a picture subtitle burnt into the video, asks the
// server for a fresh stream and carries on from the same second. Text
// subtitles are drawn here (subs.js); styled ASS/SSA by JASSUB, loaded only
// when such a track is chosen.
//
// The subtitle a play starts with is the server's choice (the person's
// language and subtitle mode, or what they picked for the title before:
// internal/playback/subpick.go), in the watch answer itself, so nothing is
// asked before playing and nothing more is waited for. A pick in the menu
// is sent back to be the title's from then on.
//
// Subtitles found online (online.js) join the file's own tracks in the
// subtitle menu, with their delay kept on the server for every device.
//
// Quality, in the settings menu: Original, or a lower preset the server
// shrinks the film to on the fly (1080p, 720p, 480p; only those below the
// file's own). A pick restarts the stream from the same second, as another
// audio track does, and is kept in this browser: what data costs is a
// matter of the device.
//
// The look is Kodi's Estuary: a clock and the end time at the top, the
// title, the seek bar and a row of flat buttons in a dark band at the
// bottom, menus as panels with a heading and a highlighted row.
//
// Reports: start, every 10 s, pause and stop (POST /api/v1/watch/report).
// The server keeps Jellyfin's resume point and Movie Night's own, and a
// stop near the end records the watch.
import { peek, post, put, report } from "../api.js";
import { back, go } from "../nav.js";
import { setState, states, toast } from "../ui.js";
import { h, icon, img, store, swap, unstore } from "../util.js";
import { caps, nativeHls } from "./caps.js";
import { isOnline, OnlineSubs } from "./online.js";
import { TextSubs } from "./subs.js";

const HLS_JS = "/static/vendor/hls-1.7.4/hls.light.min.mjs";
const HLS_WORKER = "/static/vendor/hls-1.7.4/hls.worker.js";
const JASSUB = "/static/vendor/jassub-1.8.8/";

const REPORT_EVERY = 10_000; // ms between progress reports while playing
const IDLE_AFTER = 3_000;    // ms without a touch or a move before the controls hide
const RESUME_MIN = 30;       // s: a resume point this early is not worth asking about
const RESUME_MAX_SHARE = 0.95;
const NEXT_BEFORE_END = 30;  // s before the end of an episode the Next button shows
const DOUBLE_TAP = 300;      // ms within which a second tap on a side of the picture jumps 10 s
const PAUSED_REPORT_EVERY = 6; // while paused, a report every this many REPORT_EVERY ticks (a minute)
const SPEEDS = [0.5, 0.75, 1, 1.25, 1.5, 1.75, 2];
const SIZES = [0.75, 0.9, 1, 1.15, 1.3, 1.5, 1.75, 2];
const DELAY_STEP = 0.5;
const PICTURES = [
  ["fit", "Fit"], ["fill", "Fill"], ["stretch", "Stretch"],
  ["zoom-110", "Zoom 110%"], ["zoom-125", "Zoom 125%"], ["zoom-150", "Zoom 150%"],
];
const SKIP_LABEL = { intro: "Skip intro", credits: "Skip credits", recap: "Skip recap", preview: "Skip preview", commercial: "Skip" };

// How far ahead hls.js reads, and how patiently. Its defaults (30 s
// ahead) left a film one network hiccup from a stall even on a fast line:
// here it reads minutes ahead while the connection allows, bounded in
// bytes as well as seconds so a phone's memory is not filled with video.
// The media service keeps its ffmpeg further ahead still (engine/jobs.go),
// so these reads find their segments made.
const BUFFER_AHEAD = 150;      // s hls.js aims to hold ahead of what plays
const BUFFER_AHEAD_MAX = 600;  // s it may hold when the bitrate is low
const BUFFER_BEHIND = 30;      // s kept behind, for a quick step back
const BUFFER_MB_PHONE = 90;    // MB ahead on a phone or a small device
const BUFFER_MB = 220;         // MB ahead elsewhere (Chrome's MSE quota is near this)
// A transcode's first segment is made when it is asked for: the media
// service waits up to 90 s for it (segmentWait), so hls.js waits as long
// before it calls the request lost and asks again.
const FIRST_BYTE_WAIT = 90_000;

// The Quality menu's pick, kept in this browser's localStorage (store()
// wraps every use in try/catch): a phone on mobile data and a TV on a
// fixed line want different ones. Original is no key at all.
const QUALITY_KEY = "quality";

// capBits is the chosen quality's whole bitrate (bits/s), 0 at Original.
function hlsBuffering(capBits) {
  // deviceMemory is in GB, and only Chromium says; a touch screen narrower
  // than a tablet stands in elsewhere.
  const small = (navigator.deviceMemory && navigator.deviceMemory <= 4) ||
    (matchMedia("(pointer: coarse)").matches && Math.min(screen.width, screen.height) < 600);
  // hls.js holds BUFFER_AHEAD seconds whatever they weigh, and reads on
  // towards BUFFER_AHEAD_MAX while the bytes stay under maxBufferSize. A
  // lower quality is picked to save data, so its bytes cap is
  // BUFFER_AHEAD seconds at its bitrate: the same minutes ahead (75 MB at
  // 720p, 30 MB at 480p), never the ten minutes a low bitrate would
  // otherwise fit.
  let bytes = (small ? BUFFER_MB_PHONE : BUFFER_MB) * 1000 * 1000;
  if (capBits > 0) bytes = Math.min(bytes, (capBits / 8) * BUFFER_AHEAD);
  const load = { maxTimeToFirstByteMs: FIRST_BYTE_WAIT, maxLoadTimeMs: 120_000,
    timeoutRetry: { maxNumRetry: 2, retryDelayMs: 0, maxRetryDelayMs: 0 },
    errorRetry: { maxNumRetry: 4, retryDelayMs: 1000, maxRetryDelayMs: 8000 } };
  return {
    autoStartLoad: true,
    // -1: the first variant is picked from a measured bandwidth (Jellyfin
    // can offer several); the media service's playlist has just one.
    startLevel: -1,
    maxBufferLength: BUFFER_AHEAD,
    maxMaxBufferLength: BUFFER_AHEAD_MAX,
    maxBufferSize: bytes,
    backBufferLength: BUFFER_BEHIND,
    fragLoadPolicy: { default: load },
  };
}

export function clock(s) {
  s = Math.max(0, Math.floor(s || 0));
  const hr = Math.floor(s / 3600), m = Math.floor((s % 3600) / 60), sec = s % 60;
  const two = (n) => String(n).padStart(2, "0");
  return hr ? `${hr}:${two(m)}:${two(sec)}` : `${m}:${two(sec)}`;
}

// heading splits the watch answer's title for the top of the player: an
// episode comes as "Show · S01E02 · Name", shown as the show with
// "S1·E2 · Name" under it; a film is its title alone.
function heading(info) {
  const parts = info.title.split(" · ");
  if (info.season == null || parts.length < 2) return { title: info.title, sub: null };
  const sub = parts.slice(1).join(" · ").replace(/^S0*(\d+)E0*(\d+)/, "S$1·E$2");
  return { title: parts[0], sub };
}

// length says a duration as Kodi's info does: "1 h 40 min", "42 min".
function length(s) {
  const min = Math.round((s || 0) / 60);
  if (!min) return "";
  const hr = Math.floor(min / 60), m = min % 60;
  return hr ? (m ? `${hr} h ${m} min` : `${hr} h`) : `${m} min`;
}

// hhmm is a time of day in the person's own way of writing it.
const hhmm = (d) => d.toLocaleTimeString([], { hour: "numeric", minute: "2-digit" });

const signed = (d) => (d > 0 ? "+" : d < 0 ? "−" : "") + Math.abs(d).toFixed(1) + " s";

// mbps says a preset's bitrate as its menu row does: "4 Mbps", "1.5 Mbps"
// (the stream's whole ceiling, rounded to a half: the sound's share is
// small).
const mbps = (bits) => `${Math.round((bits / 1e6) * 2) / 2} Mbps`;

// wantedQuality is this browser's kept pick: a preset's id, or null.
function wantedQuality() {
  const q = store(QUALITY_KEY);
  return typeof q === "string" && q ? q : null;
}

export class Player {
  constructor(root, { media, tmdbId, season, episode }) {
    this.root = root;
    this.media = media;
    this.tmdbId = tmdbId;
    this.season = season;
    this.episode = episode;
    this.destroyed = false;
    this.listeners = [];
    this.delayKey = `subdelay:${media}:${tmdbId}`;
  }

  // ---------------------------------------------------------------- start

  async start() {
    this.destroyed = false;
    swap(this.root, this.waiting());
    try {
      this.info = await this.ask({ quality: wantedQuality() });
    } catch (e) {
      if (this.destroyed) return;
      this.fail(e.message);
      return;
    }
    if (this.destroyed) return;
    this.online = new OnlineSubs(this);
    this.build();
    this.startSub();
    // The kept lower quality needs a transcode, and the server had no room
    // for one: the film plays at its own quality, and that is said.
    if (this.info.quality_busy) toast("Too many films are being converted, so this plays at Original quality.");
    const r = this.info.resume_s;
    if (r >= RESUME_MIN && (!this.info.duration_s || r < this.info.duration_s * RESUME_MAX_SHARE)) this.askResume(r);
    else this.load(0, true);
  }

  // ask is POST .../watch: a new play, or (replace) the same play on a
  // fresh stream with other tracks.
  ask({ replace = null, audio = null, burn = null, quality = null }) {
    return post(`/api/v1/title/${this.media}/${this.tmdbId}/watch`, {
      season: this.season, episode: this.episode, caps: caps(),
      ...(audio != null ? { audio } : {}), ...(burn != null ? { burn_subtitle: burn } : {}),
      ...(quality ? { quality } : {}), ...(replace ? { replace } : {}),
    });
  }

  // capBits is the bitrate this stream is shrunk to (0: Original).
  capBits() {
    const q = (this.info.qualities || []).find((p) => p.id === this.info.quality);
    return q ? q.bitrate : 0;
  }

  // waiting is the screen before the watch answer: the title's backdrop,
  // dimmed, with a quiet ring. The backdrop is the one the title page
  // already read (the page cache), never a request of its own.
  waiting() {
    const art = h("div.pl-wait-art");
    const name = h("div.pl-wait-title");
    const hit = peek(`/api/v1/title/${this.media}/${this.tmdbId}`);
    if (hit) {
      hit.then((d) => {
        if (d && d.backdrop) art.style.backgroundImage = `url("${img(d.backdrop, "w1280")}")`;
        if (d && d.title) name.textContent = d.title;
      }).catch(() => { /* a plain screen then */ });
    }
    return h("div.pl-wait", art, h("div.pl-wait-in", h("div.pl-ring", { role: "status", "aria-label": "Loading" }), name));
  }

  fail(message) {
    swap(this.root, h("div.pl-fail",
      h("p", message),
      h("button.btn.btn-quiet.btn-small", { onclick: () => this.exit() }, icon("left"), "Back")));
  }

  exit() {
    back(`/title/${this.media}/${this.tmdbId}`);
  }

  // ---------------------------------------------------------------- the page

  build() {
    const info = this.info;
    this.v = h("video.pl-video", { playsinline: true, preload: "auto", poster: info.backdrop, "aria-label": info.title });
    this.subLayer = h("div.pl-subs", { "aria-live": "off" });
    this.subs = new TextSubs(this.v, this.subLayer);
    this.subs.delay = store(this.delayKey) || 0;
    this.shift = 0; // the stream's clock against the file's (setShift)
    this.size = store("subsize") || 1;
    this.speed = 1;
    this.picture = "fit";
    this.audio = info.audio_index;
    // The server's choice: a file track, a stored online one, or none.
    this.sub = info.subtitle_index ?? (info.subtitle_online_id != null ? `o${info.subtitle_online_id}` : null);

    this.seek = h("input.pl-seek", { type: "range", min: 0, max: info.duration_s || 0, step: 0.1, value: 0, "aria-label": "Seek" });
    this.buf = h("div.pl-buf");
    this.ticks = h("div.pl-ticks");
    this.tip = h("div.pl-tip", { hidden: true, "aria-hidden": "true" });
    // The rail, what is read ahead, what has played and the knob are drawn
    // here; the range input lies over them, unseen, for the pointer and the
    // keyboard (its own thumb would not line up with the drawn track).
    this.seekWrap = h("div.pl-seekwrap",
      h("div.pl-rail", this.buf, h("div.pl-played")), this.ticks, h("div.pl-knob"), this.seek, this.tip);
    this.timeEl = h("span.pl-time", "0:00");
    this.totalEl = h("span.pl-time.total", info.duration_s ? clock(info.duration_s) : "");
    this.clockEl = h("span.pl-clock");
    this.endsEl = h("span.pl-ends");
    this.playBtn = this.button("play", "Play", () => this.toggle());
    this.bigPlay = this.button("play", "Play", () => this.toggle(), "pl-big");
    this.muteBtn = this.button("volume", "Mute", () => this.mute());
    this.vol = h("input.pl-vol", { type: "range", min: 0, max: 1, step: 0.05, value: store("volume") ?? 1, "aria-label": "Volume" });
    this.fsBtn = this.button("fullscreen", "Fullscreen", () => this.fullscreen());
    this.pipBtn = this.pipSupported() ? this.button("pip", "Picture in picture", () => this.pip()) : null;
    this.ccBtn = this.button("subtitles", "Subtitles", (e) => this.menu("subs", e.currentTarget));
    this.audioBtn = info.audio.length > 1 ? this.button("audio", "Audio", (e) => this.menu("audio", e.currentTarget)) : null;
    this.skipBtn = h("button.pl-skip", { type: "button", hidden: true, onclick: () => this.skip() });
    this.nextBox = info.next ? h("div.pl-next", { hidden: true },
      h("button.pl-next-btn", { type: "button", onclick: () => this.next() }, h("span.pl-next-ic", icon("skipNext")),
        h("span", h("b", "Next episode"), h("small", `S${info.next.season}·E${info.next.episode} · ${info.next.title}`)))) : null;
    this.menuEl = h("div.pl-menu", { hidden: true, role: "menu" });
    // Behind an open menu: a tap outside closes it (and only that); on a
    // phone it also dims the picture under the sheet.
    this.menuScrim = h("div.pl-menu-scrim", { hidden: true });
    this.spinner = h("div.pl-spin", { hidden: true, role: "status", "aria-label": "Loading" });
    this.osdEl = h("div.pl-osd", { hidden: true, role: "status" });

    // The band at the bottom, as Kodi's: what is playing, the seek bar
    // between the time played and the length, and the buttons.
    const head = heading(info);
    const meta = [info.year, length(info.duration_s)].filter(Boolean).join(" · ");
    const bar = h("div.pl-bar",
      h("div.pl-info",
        h("div.pl-title", head.title),
        head.sub ? h("div.pl-sub", head.sub) : null,
        meta ? h("div.pl-meta", meta) : null),
      h("div.pl-seekrow", this.timeEl, this.seekWrap, this.totalEl),
      h("div.pl-row",
        h("div.pl-group",
          this.playBtn,
          h("div.pl-desk", this.button("back10", "Back 10 seconds", () => this.jump(-10)),
            this.button("fwd10", "Forward 10 seconds", () => this.jump(10))),
          h("div.pl-volbox", this.muteBtn, h("div.pl-volwrap", this.vol))),
        h("div.pl-group",
          this.ccBtn, this.audioBtn,
          this.button("gear", "Settings", (e) => this.menu("settings", e.currentTarget)),
          this.pipBtn, this.fsBtn)));
    this.el = h("div.pl", { tabindex: "-1" },
      this.v, this.subLayer,
      h("div.pl-scrim.top"), h("div.pl-scrim.bottom"),
      h("div.pl-top",
        this.button("left", "Back", () => this.exit()),
        h("div.pl-when", this.clockEl, this.endsEl)),
      h("div.pl-center",
        this.button("back10", "Back 10 seconds", () => this.jump(-10), "pl-mid"),
        this.bigPlay,
        this.button("fwd10", "Forward 10 seconds", () => this.jump(10), "pl-mid")),
      this.spinner, this.skipBtn, this.nextBox, this.osdEl, bar, this.menuScrim, this.menuEl);
    swap(this.root, this.el);
    this.applySize();
    this.v.volume = Number(this.vol.value);
    this.paintTicks();
    this.paintClock();
    this.wire();
    this.el.focus({ preventScroll: true });
  }

  // startSub shows the subtitle the server chose, while the video starts:
  // its file is fetched alongside, never before. A picture subtitle is
  // already in the picture (burnt in).
  startSub() {
    const t = this.info.subtitles.find((s) => s.index === this.sub);
    this.useDelay(t);
    if (t && t.kind !== "image") this.showSub(t);
  }

  // paintClock is the top right: the time now, and when the film ends at
  // this speed (Kodi's "Ends at").
  paintClock() {
    const now = new Date();
    this.clockEl.textContent = hhmm(now);
    const d = this.duration();
    const at = this.starting ? this.loadedAt || 0 : this.v.currentTime || this.loadedAt || 0;
    const left = d ? Math.max(0, d - at) / (this.speed || 1) : 0;
    this.endsEl.textContent = d ? `Ends at ${hhmm(new Date(now.getTime() + left * 1000))}` : "";
  }

  // osd shows a short word over the picture (speed, delay, a subtitle
  // track): one at a time, replaced by the next press, gone after a moment.
  // hold keeps it until the picture plays (a stream being prepared); null
  // takes it away.
  osd(text, { hold = false } = {}) {
    clearTimeout(this.osdTimer);
    this.osdHeld = hold;
    if (text == null) { this.osdEl.hidden = true; return; }
    this.osdEl.textContent = text;
    this.osdEl.hidden = false;
    if (!hold) this.osdTimer = setTimeout(() => { this.osdEl.hidden = true; }, 1200);
  }

  button(name, label, onclick, cls = "") {
    return h("button.pl-btn" + (cls ? "." + cls : ""), { type: "button", "aria-label": label, title: label, onclick }, icon(name));
  }

  setIcon(btn, name, label) {
    btn.replaceChildren(icon(name));
    btn.setAttribute("aria-label", label);
    btn.title = label;
  }

  // fileTime is the playing second on the file's own clock (what the
  // subtitles, chapters, skip marks and resume points are timed on):
  // the page's clock plus the shift hls.js put the stream at.
  fileTime() {
    return (this.v.currentTime || 0) + this.shift;
  }

  // setShift takes the stream's shift (seconds, file time minus page time)
  // and moves what is drawn from the file's clock by it.
  setShift(s) {
    this.shift = Math.abs(s) < 0.001 ? 0 : s;
    this.subs.setOffset(this.shift);
    if (this.ass) this.ass.timeOffset = this.shift - this.subs.delay;
    if (this.ticks) this.paintTicks();
  }

  duration() {
    return this.info.duration_s || (Number.isFinite(this.v.duration) ? this.v.duration : 0);
  }

  paintTicks() {
    const d = this.duration();
    this.ticks.replaceChildren(...(d ? this.info.chapters.filter((c) => c.start_s > 1 && c.start_s < d - 1)
      .map((c) => h("i", { style: { left: `${((c.start_s - this.shift) / d) * 100}%` }, title: c.name })) : []));
  }

  // ---------------------------------------------------------------- loading

  // load plays the current stream from `at` seconds. A restart (another
  // audio track) passes play = whether it was playing.
  async load(at, play) {
    this.teardownEngine();
    const info = this.info;
    const v = this.v;
    this.loadedAt = at;
    // Until the new stream has its first frame, the bar shows the second it
    // starts from (the element reads 0 meanwhile).
    this.starting = true;
    this.seek.value = at;
    this.paintTime(at);
    // Shown until the picture can play (canplay or playing hides it).
    this.spinner.hidden = false;
    // A new stream starts on the file's clock until hls.js says otherwise.
    this.setShift(0);
    if (info.mode === "hls" && !nativeHls(v)) {
      let Hls;
      try { ({ default: Hls } = await import(HLS_JS)); } catch { this.fail("The player didn't load"); return; }
      if (this.destroyed) return;
      if (!Hls.isSupported()) { this.fail("This browser can't play this file"); return; }
      const hls = new Hls({ workerPath: HLS_WORKER, startPosition: at, ...hlsBuffering(this.capBits()) });
      this.hls = hls;
      let recovered = false;
      hls.on(Hls.Events.ERROR, (_, d) => {
        if (!d.fatal || this.hls !== hls || this.restarting) return;
        if (d.type === Hls.ErrorTypes.MEDIA_ERROR && !recovered) { recovered = true; hls.recoverMediaError(); return; }
        this.streamFailed(d.response && d.response.code);
      });
      // hls.js places the first segment it reads at the playlist's time,
      // but the media service's playlist lists every segment as 6 s while a
      // remux cuts at the file's own keyframes: a resume (or a fresh stream
      // from the same second) can start a segment ~2 s from where the
      // playlist says, and every frame then plays that far from its own
      // time. The segments carry the file's own times (-copyts), so the
      // offset hls.js chose is the shift between the page's clock and the
      // file's: subtitles, chapters, skip marks and reports are moved by it.
      // Only the media service's streams: Jellyfin's HLS keeps its own.
      if (info.source !== "jellyfin") {
        hls.on(Hls.Events.INIT_PTS_FOUND, (_, d) => {
          if (this.hls === hls && d.timescale) this.setShift(d.initPTS / d.timescale);
        });
      }
      hls.loadSource(info.url);
      hls.attachMedia(v);
    } else {
      v.src = info.url;
      if (at > 0) {
        const seekOnce = () => { v.currentTime = at; };
        v.addEventListener("loadedmetadata", seekOnce, { once: true });
      }
    }
    if (play) this.play();
  }

  teardownEngine() {
    if (this.hls) { this.hls.destroy(); this.hls = null; }
    if (this.v.getAttribute("src")) { this.v.removeAttribute("src"); this.v.load(); }
  }

  // streamFailed: an expired ticket (403) or a dropped connection gets one
  // fresh stream from the same second; a second failure is shown. 503: the
  // media service had no transcode slot for a seek's new run.
  async streamFailed(status) {
    if (this.destroyed) return;
    if (this.retried) {
      this.fail(status === 403 ? "This stream link has expired"
        : status === 503 ? "Too many films are being converted right now. Try again in a moment." : "The stream stopped");
      return;
    }
    this.retried = true;
    await this.restart({});
  }

  // restart asks for a fresh stream of the same play (other audio, a burnt-in
  // subtitle or none, another quality) and carries on from the same second,
  // keeping whatever is not changed. It says whether the new stream came.
  async restart({ audio = this.audio, burn = this.info.burnt_subtitle, quality = this.info.quality || null }) {
    // The file's own second: the new stream has its own clock.
    const at = this.starting ? this.loadedAt || 0 : this.fileTime() || this.loadedAt || 0;
    const playing = !this.v.paused;
    this.spinner.hidden = false;
    // The server ends the old stream as it answers: its segments still in
    // flight then fail (404), which would read as the stream breaking and
    // start a second restart. The old stream stops reading first, and its
    // errors are ignored until the new one loads.
    this.restarting = true;
    if (this.hls) this.hls.stopLoad();
    let info;
    try {
      info = await this.ask({ replace: this.info.ticket, audio, burn, quality });
    } catch (e) {
      this.restarting = false;
      this.spinner.hidden = true;
      if (this.hls) this.hls.startLoad(at);
      this.osd(null);
      toast(e.message, { error: true });
      return false;
    }
    if (this.destroyed) return false;
    this.info = info;
    this.online.sync(info);
    this.audio = info.audio_index;
    this.startedTicket = null; // the new stream is a new Jellyfin play session
    await this.load(at, playing);
    this.restarting = false;
    // Subtitle addresses carry the ticket: reload the text track from the
    // new stream.
    const chosen = this.info.subtitles.find((s) => s.index === this.sub);
    if (chosen && chosen.kind !== "image") await this.showSub(chosen);
    return true;
  }

  // ---------------------------------------------------------------- resume

  askResume(at) {
    // Kodi's resume dialog: the title, then two rows. Until one is picked
    // the controls behind it can't be reached (inert: no clicks, no focus),
    // and the keys only move between the rows (key()); Back stays.
    const head = heading(this.info);
    const behind = [this.el.querySelector(".pl-bar"), this.el.querySelector(".pl-center")];
    const pick = (from) => {
      box.remove();
      for (const el of behind) el.inert = false;
      this.load(from, true);
    };
    const box = h("div.pl-resume", { role: "dialog", "aria-label": "Resume" },
      h("div.pl-dlg-h", h("div.pl-dlg-t", head.title), head.sub ? h("div.pl-dlg-s", head.sub) : null),
      h("button.pl-dlg-row", { type: "button", onclick: () => pick(at) }, `Resume from ${clock(at)}`),
      h("button.pl-dlg-row", { type: "button", onclick: () => pick(0) }, "Start over"));
    for (const el of behind) el.inert = true;
    this.el.append(box);
    this.resumeBox = box;
    box.querySelector("button").focus();
  }

  resuming() { return !!(this.resumeBox && this.resumeBox.isConnected); }

  // ---------------------------------------------------------------- events

  on(target, type, fn, opts) {
    target.addEventListener(type, fn, opts);
    this.listeners.push(() => target.removeEventListener(type, fn, opts));
  }

  wire() {
    const v = this.v;
    this.on(v, "play", () => this.paintPlay());
    this.on(v, "pause", () => { this.paintPlay(); if (!v.ended && !v.seeking) this.send("pause"); this.wake(); });
    this.on(v, "playing", () => {
      this.spinner.hidden = true;
      this.starting = false;
      if (this.osdHeld) this.osd(null);
      this.send(this.startedTicket === this.info.ticket ? "progress" : "start");
      this.startedTicket = this.info.ticket;
      this.stopped = false;
      this.loop();
    });
    this.on(v, "waiting", () => { this.spinner.hidden = false; });
    // canplay too, for a stream prepared while paused (no "playing" comes).
    this.on(v, "canplay", () => { this.spinner.hidden = true; this.starting = false; if (this.osdHeld) this.osd(null); });
    // A seek (the player's own to the start second, or the person's) ends
    // the start: the element's time is the one to show from then on.
    this.on(v, "seeking", () => { this.starting = false; });
    this.on(v, "timeupdate", () => this.tick());
    this.on(v, "seeked", () => this.tick());
    this.on(v, "durationchange", () => { if (!this.info.duration_s) { this.seek.max = this.duration(); this.paintTicks(); } });
    this.on(v, "progress", () => this.paintBuffer());
    this.on(v, "volumechange", () => this.paintVolume());
    this.on(v, "ended", () => this.ended());
    this.on(v, "error", () => { if (!this.hls && v.error && !this.restarting) this.streamFailed(); });
    // A click on the picture plays or pauses. A tap (a finger) shows the
    // controls when they are hidden and hides them when they show, as
    // phone players do (the centre button is the one that plays); a second
    // tap soon after on the left or right third jumps 10 s back or on.
    this.on(v, "click", () => { if (this.pointer !== "touch") this.toggle(); });
    this.on(v, "pointerup", (e) => { if (e.pointerType === "touch") this.tap(e); });
    // An iPhone's fullscreen is the system player: subtitles go to a native track.
    this.on(v, "webkitbeginfullscreen", () => this.subs.nativeOn(true));
    this.on(v, "webkitendfullscreen", () => this.subs.nativeOn(false));

    this.on(this.seek, "input", () => {
      this.dragging = true;
      this.el.classList.add("seeking");
      this.paintTime(Number(this.seek.value));
      this.paintTip(Number(this.seek.value));
    });
    this.on(this.seek, "change", () => {
      this.dragging = false;
      this.el.classList.remove("seeking");
      this.tip.hidden = true;
      v.currentTime = Number(this.seek.value);
    });
    this.on(this.seekWrap, "pointermove", (e) => { if (!this.dragging && e.pointerType !== "touch") this.tipAt(e); });
    this.on(this.seekWrap, "pointerleave", () => { if (!this.dragging) this.tip.hidden = true; });
    this.on(this.vol, "input", () => { v.muted = false; v.volume = Number(this.vol.value); store("volume", v.volume); });

    // Noted before wake() shows the controls: the click that follows a
    // tap needs to know whether they were hidden.
    this.on(this.el, "pointerdown", (e) => { this.pointer = e.pointerType; this.wasIdle = this.el.classList.contains("idle"); }, { capture: true });
    for (const type of ["pointermove", "pointerdown", "keydown"]) this.on(this.el, type, () => this.wake());
    this.on(document, "keydown", (e) => this.key(e));
    this.on(document, "fullscreenchange", () => this.paintFullscreen());
    this.on(document, "webkitfullscreenchange", () => this.paintFullscreen());
    this.on(document, "pointerdown", (e) => { if (!this.menuEl.hidden && !this.menuEl.contains(e.target) && !e.target.closest(".pl-btn")) this.closeMenu(); });
    this.on(window, "resize", () => { if (!this.menuEl.hidden) this.placeMenu(); });
    // A closing tab still sends its last report (keepalive).
    this.on(window, "pagehide", () => this.stop());

    // While paused, a report a minute: a play that stops reporting is read
    // as stopped after a few minutes (scrobble.OpenPlayStale), so one
    // cut off without its stop doesn't say "Watching now" for ever.
    let ticks = 0;
    this.timer = setInterval(() => {
      ticks += 1;
      if (!v.ended && (!v.paused || ticks % PAUSED_REPORT_EVERY === 0)) this.send("progress");
    }, REPORT_EVERY);
    this.wake();
  }

  // loop redraws subtitles every frame while playing: timeupdate comes only
  // four times a second, too coarse for a line to appear on its word.
  loop() {
    if (this.frame) return;
    const step = () => {
      this.frame = null;
      if (this.destroyed || this.v.paused) return;
      this.subs.render();
      this.frame = requestAnimationFrame(step);
    };
    this.frame = requestAnimationFrame(step);
  }

  tick() {
    const t = this.starting ? this.loadedAt || 0 : this.v.currentTime;
    if (!this.dragging) { this.seek.value = t; this.paintTime(t); }
    this.subs.render();
    this.paintSkip(this.starting ? t : t + this.shift);
  }

  paintTime(t) {
    const d = this.duration();
    this.timeEl.textContent = clock(t);
    if (d && !this.totalEl.textContent) this.totalEl.textContent = clock(d);
    this.seekWrap.style.setProperty("--p", d ? `${Math.min(100, (t / d) * 100)}%` : "0%");
  }

  paintBuffer() {
    const v = this.v, d = this.duration();
    let end = 0;
    for (let i = 0; i < v.buffered.length; i++) {
      if (v.buffered.start(i) <= v.currentTime + 1) end = Math.max(end, v.buffered.end(i));
    }
    this.buf.style.width = d ? `${Math.min(100, (end / d) * 100)}%` : "0";
  }

  // paintTip shows the time (and the chapter) at a point of the seek bar,
  // under the pointer while hovering, over the knob while dragging.
  paintTip(t) {
    const d = this.duration();
    if (!d) return;
    t = Math.max(0, Math.min(d, t));
    const ch = this.info.chapters.reduce((cur, c) => (c.start_s <= t + this.shift ? c : cur), null);
    swap(this.tip, ch && ch.name ? h("span", ch.name) : null, h("b", clock(t)));
    this.tip.hidden = false;
    const w = this.seekWrap.clientWidth, half = this.tip.offsetWidth / 2;
    // Kept inside the bar at both ends.
    this.tip.style.left = `${Math.max(half, Math.min(w - half, (t / d) * w))}px`;
  }

  tipAt(e) {
    const r = this.seekWrap.getBoundingClientRect();
    this.paintTip(((e.clientX - r.left) / r.width) * this.duration());
  }

  paintPlay() {
    const paused = this.v.paused;
    for (const b of [this.playBtn, this.bigPlay]) this.setIcon(b, paused ? "play" : "pause", paused ? "Play" : "Pause");
    this.el.classList.toggle("paused", paused);
  }

  paintVolume() {
    const v = this.v;
    const silent = v.muted || v.volume === 0;
    this.setIcon(this.muteBtn, silent ? "mute" : "volume", silent ? "Unmute" : "Mute");
    this.vol.value = v.muted ? 0 : v.volume;
  }

  paintFullscreen() {
    const on = !!(document.fullscreenElement || document.webkitFullscreenElement);
    this.setIcon(this.fsBtn, on ? "fullscreenExit" : "fullscreen", on ? "Exit fullscreen" : "Fullscreen");
  }

  // paintSkip shows "Skip intro" (and the like) inside a segment, and the
  // Next episode button in the credits or the last seconds.
  paintSkip(t) {
    const seg = this.info.segments.find((s) => t >= s.start_s && t < s.end_s - 1);
    this.skipBtn.hidden = !seg;
    if (seg) {
      this.skipBtn.textContent = SKIP_LABEL[seg.kind];
      this.skipSeg = seg;
    }
    if (this.nextBox) {
      const d = this.duration();
      const credits = seg && seg.kind === "credits";
      this.nextBox.hidden = !(this.v.ended || credits || (d && t >= d - NEXT_BEFORE_END));
      if (!this.nextBox.hidden && credits) this.skipBtn.hidden = true;
    }
  }

  // wake shows the controls, and hides them again after IDLE_AFTER without
  // a move, a touch or a key, unless paused, a menu is open or the seek bar
  // is held. The cursor goes with them (CSS: .pl.idle).
  wake() {
    if (this.el.classList.contains("idle") || !this.clockAt || Date.now() - this.clockAt > 10_000) {
      this.clockAt = Date.now();
      this.paintClock();
    }
    this.el.classList.remove("idle");
    clearTimeout(this.idleTimer);
    this.idleTimer = setTimeout(() => this.sleep(), IDLE_AFTER);
  }

  sleep() {
    clearTimeout(this.idleTimer);
    if (!this.v.paused && this.menuEl.hidden && !this.dragging) this.el.classList.add("idle");
  }

  // tap is a finger lifted on the picture. pointerdown has already shown
  // the controls (wake), so a tap while they showed hides them. A second
  // tap within DOUBLE_TAP on the same outer third jumps instead, and puts
  // the controls back as they were before the first.
  tap(e) {
    if (this.resuming()) return;
    const r = this.v.getBoundingClientRect();
    const x = (e.clientX - r.left) / r.width;
    const side = x < 1 / 3 ? -1 : x > 2 / 3 ? 1 : 0;
    const last = this.lastTap;
    const now = performance.now();
    if (last && side && side === last.side && now - last.at < DOUBLE_TAP) {
      this.lastTap = { side, at: now, idle: last.idle };
      this.jump(side * 10);
      this.osd(side < 0 ? "−10 s" : "+10 s");
      if (last.idle) this.sleep();
      return;
    }
    this.lastTap = { side, at: now, idle: this.wasIdle };
    if (!this.wasIdle) this.sleep();
  }

  // ---------------------------------------------------------------- actions

  play() {
    const p = this.v.play();
    // A browser may refuse to start with sound until it is touched: the
    // big Play button stays for that.
    if (p && p.catch) p.catch(() => this.paintPlay());
  }

  toggle() {
    if (this.resuming()) return;
    if (this.v.paused) this.play(); else this.v.pause();
  }

  jump(s) {
    const d = this.duration();
    this.v.currentTime = Math.max(0, Math.min(d || Infinity, this.v.currentTime + s));
    this.wake();
  }

  mute() { this.v.muted = !this.v.muted; }

  volumeBy(step) {
    this.v.muted = false;
    this.v.volume = Math.max(0, Math.min(1, Math.round((this.v.volume + step) * 20) / 20));
    store("volume", this.v.volume);
  }

  fullscreen() {
    if (document.fullscreenElement || document.webkitFullscreenElement) {
      (document.exitFullscreen || document.webkitExitFullscreen).call(document);
      return;
    }
    const el = this.el;
    if (el.requestFullscreen) el.requestFullscreen().catch(() => {});
    else if (el.webkitRequestFullscreen) el.webkitRequestFullscreen();
    else if (this.v.webkitEnterFullscreen) this.v.webkitEnterFullscreen(); // iPhone
  }

  pipSupported() {
    return (document.pictureInPictureEnabled && !this.v.disablePictureInPicture) || !!this.v.webkitSupportsPresentationMode;
  }

  pip() {
    if (document.pictureInPictureElement) { document.exitPictureInPicture().catch(() => {}); return; }
    if (this.v.requestPictureInPicture) { this.v.requestPictureInPicture().catch(() => {}); return; }
    if (this.v.webkitSetPresentationMode) {
      this.v.webkitSetPresentationMode(this.v.webkitPresentationMode === "picture-in-picture" ? "inline" : "picture-in-picture");
    }
  }

  setSpeed(s) {
    this.speed = s;
    this.v.playbackRate = s;
    this.paintClock();
    if (this.ass) this.ass.setRate?.(s);
  }

  speedBy(dir) {
    const i = SPEEDS.indexOf(this.speed);
    const next = SPEEDS[Math.max(0, Math.min(SPEEDS.length - 1, (i < 0 ? 2 : i) + dir))];
    this.setSpeed(next);
    this.osd(`Speed ${next}×`);
  }

  setPicture(p) {
    this.picture = p;
    this.el.dataset.picture = p;
  }

  skip() {
    const seg = this.skipSeg;
    if (!seg) return;
    if (seg.kind === "credits" && this.info.next && seg.end_s >= this.duration() - 2) { this.next(); return; }
    this.v.currentTime = seg.end_s - this.shift;
  }

  next() {
    const n = this.info.next;
    if (!n) return;
    go(`/watch/tv/${this.tmdbId}?season=${n.season}&episode=${n.episode}`, { replace: true });
  }

  ended() {
    this.paintPlay();
    this.paintSkip(this.v.currentTime);
    this.stop(this.duration());
    this.el.classList.remove("idle");
    if (this.nextBox) this.nextBox.querySelector("button").focus();
  }

  // chooseQuality plays the film on at a preset (null: Original) from this
  // second. The pick is kept for this browser once the server has taken it;
  // a refusal (no transcode slot) is shown by restart and the film plays on
  // as it was.
  async chooseQuality(id) {
    if ((this.info.quality || null) === id) return;
    this.osd("Changing quality…", { hold: true });
    if (!(await this.restart({ quality: id }))) return;
    if (id) store(QUALITY_KEY, id); else unstore(QUALITY_KEY);
  }

  // ---------------------------------------------------------------- subtitles

  // chooseSub shows a track (null: none). remember: the person picked it,
  // so the title's next play starts with it (sent alongside, not waited
  // for).
  async chooseSub(index, { remember = false } = {}) {
    const t = this.info.subtitles.find((s) => s.index === index) || null;
    const burnt = this.info.burnt_subtitle;
    this.sub = t ? t.index : null;
    // The menu ticks the new track at once, not when its stream is ready.
    if (!this.menuEl.hidden && this.menuName === "subs") this.paintMenu();
    if (remember) this.remember(t);
    this.useDelay(t);
    if (t && t.kind === "image") {
      // A picture subtitle is burnt into the video: a new stream, made
      // from this second (a few seconds before it plays). Said on the
      // picture until it does.
      this.clearSubs();
      if (burnt !== t.index) {
        this.osd("Preparing subtitles…", { hold: true });
        await this.restart({ burn: t.index });
      }
      return;
    }
    if (burnt != null) {
      // Leaving a burnt-in subtitle: a clean stream first.
      if (!(await this.restart({ burn: null }))) return;
    }
    this.clearSubs();
    if (t) await this.showSub(t);
  }

  remember(t) {
    put(`/api/v1/title/${this.media}/${this.tmdbId}/subtitle-choice`, {
      ticket: this.info.ticket, track: t ? String(t.index) : "",
      language: (t && t.language) || "", forced: !!(t && t.forced), hearing_impaired: !!(t && t.hearing_impaired),
    }).catch((e) => toast(e.message, { error: true }));
  }

  async showSub(t) {
    try {
      if (t.kind === "ass") await this.showAss(t);
      else await this.subs.load(t.url, t.label, t.language || "");
    } catch (e) {
      toast(e.message || "Subtitles didn't load", { error: true });
    }
  }

  clearSubs() {
    this.subs.clear();
    if (this.ass) { this.ass.destroy(); this.ass = null; }
  }

  // JASSUB draws styled subtitles on a canvas over the video, in a worker,
  // with the fonts embedded in the file.
  async showAss(t) {
    const { default: Jassub } = await import(JASSUB + "jassub.es.js");
    if (this.destroyed || this.sub !== t.index) return;
    if (this.ass) this.ass.destroy();
    this.ass = new Jassub({
      video: this.v, subUrl: t.url, workerUrl: JASSUB + "jassub-worker.js", wasmUrl: JASSUB + "jassub-worker.wasm",
      availableFonts: { "liberation sans": JASSUB + "default.woff2" }, fallbackFont: "liberation sans",
      fonts: this.info.fonts,
      // Never ask for the computer's own fonts: a permission prompt
      // in the middle of a film.
      useLocalFonts: false,
      // JASSUB's offset runs the other way: a positive delay shows lines later.
      timeOffset: this.shift - this.subs.delay,
    });
  }

  // cycleSub is the c key: Off and the text tracks in turn. Picture
  // tracks are left out: each would restart the stream to burn it in (a
  // few seconds of waiting per press); the menu still offers them.
  cycleSub() {
    const list = [null, ...this.info.subtitles.filter((s) => s.kind !== "image").map((s) => s.index)];
    const i = list.indexOf(this.sub);
    const next = list[(i + 1) % list.length];
    this.chooseSub(next, { remember: true });
    const t = this.info.subtitles.find((s) => s.index === next);
    this.osd(t ? t.label : "Subtitles off");
  }

  // A track found online keeps its own delay, on the server (every device
  // gets it); the file's own tracks share one per title, in this browser.
  useDelay(t) {
    const d = isOnline(t) ? t.online.delay : store(this.delayKey) || 0;
    this.subs.setDelay(d);
    if (this.ass) this.ass.timeOffset = this.shift - d;
  }

  setDelay(d) {
    d = Math.round(d * 10) / 10;
    this.subs.setDelay(d);
    if (this.ass) this.ass.timeOffset = this.shift - d;
    const t = this.info.subtitles.find((s) => s.index === this.sub);
    if (isOnline(t)) this.online.saveDelay(t, d);
    else if (d) store(this.delayKey, d); else unstore(this.delayKey);
    if (this.delayEl) this.delayEl.textContent = signed(d);
  }

  delayBy(step) {
    this.setDelay(this.subs.delay + step);
    this.osd(`Subtitle delay ${signed(this.subs.delay)}`);
  }

  applySize() {
    this.el.style.setProperty("--sub-scale", String(this.size));
    if (this.sizeEl) this.sizeEl.textContent = `${Math.round(this.size * 100)}%`;
  }

  sizeBy(dir) {
    const i = SIZES.indexOf(this.size);
    this.size = SIZES[Math.max(0, Math.min(SIZES.length - 1, (i < 0 ? 2 : i) + dir))];
    store("subsize", this.size);
    this.applySize();
  }

  // ---------------------------------------------------------------- menus

  item(label, on, onclick, extra = null) {
    return h("button.pl-mi", { type: "button", role: "menuitemradio", "aria-checked": on ? "true" : "false", onclick },
      h("span", label), extra ? h("small", extra) : null);
  }

  menu(name, anchor) {
    if (!this.menuEl.hidden && this.menuName === name) { this.closeMenu(); return; }
    if (this.menuAnchor && this.menuAnchor !== anchor) this.menuAnchor.removeAttribute("aria-expanded");
    this.menuName = name;
    this.menuAnchor = anchor;
    anchor?.setAttribute("aria-expanded", "true");
    this.paintMenu();
    this.menuEl.hidden = false;
    this.menuScrim.hidden = false;
    this.placeMenu();
    this.el.classList.add("menu-open");
    (this.menuEl.querySelector('[aria-checked="true"], select') || this.menuEl.querySelector("button"))?.focus();
  }

  paintMenu() {
    const name = this.menuName;
    const redo = (fn) => async () => { await fn(); if (!this.menuEl.hidden) this.paintMenu(); };
    let body;
    if (name === "subs") {
      const subs = this.info.subtitles;
      body = [
        h("div.pl-mh", "Subtitles"),
        // First, as Kodi has it: finding one when none of these will do.
        this.online.enabled ? h("button.pl-mi.pl-find", { type: "button", onclick: () => this.online.open() },
          icon("download"), h("span", "Download subtitles"), icon("right")) : null,
        this.item("Off", this.sub == null, redo(() => this.chooseSub(null, { remember: true }))),
        subs.map((s) => {
          const it = this.item(s.label, this.sub === s.index,
            redo(() => this.chooseSub(s.index, { remember: true })), s.kind === "image" ? "burnt in" : null);
          // A track added online has a bin beside it (a button can't
          // hold another).
          return isOnline(s) ? h("div.pl-mirow", it, this.online.removeButton(s)) : it;
        }),
        h("div.pl-mh", "Delay"),
        h("div.pl-step",
          h("button.pl-sb", { type: "button", "aria-label": "Subtitles earlier", onclick: () => this.setDelay(this.subs.delay - DELAY_STEP) }, "−"),
          this.delayEl = h("output.pl-val", signed(this.subs.delay)),
          h("button.pl-sb", { type: "button", "aria-label": "Subtitles later", onclick: () => this.setDelay(this.subs.delay + DELAY_STEP) }, "+"),
          h("button.pl-reset", { type: "button", onclick: () => this.setDelay(0) }, "Reset")),
        h("div.pl-mh", "Size"),
        h("div.pl-step",
          h("button.pl-sb", { type: "button", "aria-label": "Smaller subtitles", onclick: () => this.sizeBy(-1) }, "−"),
          this.sizeEl = h("output.pl-val", `${Math.round(this.size * 100)}%`),
          h("button.pl-sb", { type: "button", "aria-label": "Larger subtitles", onclick: () => this.sizeBy(1) }, "+")),
      ];
    } else if (name === "online") {
      body = this.online.panel();
    } else if (name === "audio") {
      body = [h("div.pl-mh", "Audio"), this.info.audio.map((a) => this.item(a.label, this.audio === a.index,
        redo(() => (this.audio === a.index ? null : this.restart({ audio: a.index })))))];
    } else {
      const t = this.fileTime();
      const ch = this.info.chapters;
      const at = ch.reduce((cur, c, i) => (c.start_s <= t ? i : cur), -1);
      const qs = this.info.qualities || [];
      body = [
        // First, as Jellyfin's menu has it; only for a file a preset shrinks.
        qs.length ? [h("div.pl-mh", "Quality"),
          this.item("Original", !this.info.quality, redo(() => this.chooseQuality(null))),
          qs.map((q) => this.item(q.id, this.info.quality === q.id, redo(() => this.chooseQuality(q.id)), mbps(q.bitrate)))] : null,
        ch.length ? [h("div.pl-mh", "Chapters"), ch.map((c, i) => this.item(c.name || `Chapter ${i + 1}`, i === at,
          () => { this.v.currentTime = c.start_s - this.shift; this.closeMenu(); }, clock(c.start_s)))] : null,
        h("div.pl-mh", "Speed"),
        h("div.pl-chips", SPEEDS.map((s) => h("button.pl-chip" + (s === this.speed ? ".on" : ""),
          { type: "button", "aria-pressed": s === this.speed ? "true" : "false", onclick: redo(() => this.setSpeed(s)) }, `${s}×`))),
        h("div.pl-mh", "Picture"),
        h("div.pl-chips", PICTURES.map(([id, label]) => h("button.pl-chip" + (id === this.picture ? ".on" : ""),
          { type: "button", "aria-pressed": id === this.picture ? "true" : "false", onclick: redo(() => this.setPicture(id)) }, label))),
      ];
    }
    swap(this.menuEl, body);
  }

  // placeMenu puts a desktop popover above the button that opened it, kept
  // inside the window; a phone's sheet is placed by CSS alone.
  placeMenu() {
    const a = this.menuAnchor;
    if (!a || !a.isConnected) return;
    const box = this.el.getBoundingClientRect(), r = a.getBoundingClientRect();
    const right = box.right - (r.left + r.width / 2) - this.menuEl.offsetWidth / 2;
    this.menuEl.style.setProperty("--menu-right", `${Math.max(16, right)}px`);
  }

  closeMenu() {
    this.menuEl.hidden = true;
    this.menuScrim.hidden = true;
    this.el.classList.remove("menu-open");
    this.delayEl = this.sizeEl = null;
    this.menuAnchor?.removeAttribute("aria-expanded");
    if (this.menuAnchor && this.menuAnchor.isConnected) this.menuAnchor.focus({ preventScroll: true });
    this.wake();
  }

  // ---------------------------------------------------------------- keys

  key(e) {
    if (this.destroyed || !this.el.isConnected || e.metaKey || e.ctrlKey || e.altKey) return;
    if (document.querySelector(".sheet.open")) return;
    const t = e.target;
    if (this.resuming()) {
      // Only the dialog's own keys: up and down between its rows, Enter
      // and Space press one (the buttons' own), Escape leaves the player as
      // Kodi's resume dialog does. Nothing reaches the seek bar or volume.
      const rows = [...this.resumeBox.querySelectorAll("button")];
      if (e.key === "Escape") { e.preventDefault(); this.exit(); return; }
      if (e.key === "ArrowDown" || e.key === "ArrowUp") {
        e.preventDefault();
        const i = rows.indexOf(document.activeElement);
        rows[(i + (e.key === "ArrowDown" ? 1 : rows.length - 1)) % rows.length].focus();
        return;
      }
      if (!rows.includes(t) || (e.key !== "Enter" && e.key !== " ")) e.preventDefault();
      return;
    }
    const onButton = t instanceof HTMLButtonElement;
    const onRange = t instanceof HTMLInputElement && t.type === "range";
    if (!this.menuEl.hidden) {
      if (e.key === "Escape") { e.preventDefault(); this.closeMenu(); return; }
      if ((e.key === "ArrowDown" || e.key === "ArrowUp") && !(t instanceof HTMLSelectElement)) {
        e.preventDefault();
        const items = [...this.menuEl.querySelectorAll("button")];
        const i = items.indexOf(document.activeElement);
        items[(i + (e.key === "ArrowDown" ? 1 : items.length - 1)) % items.length]?.focus();
        return;
      }
      if (this.menuEl.contains(t)) return; // Enter and Space press the menu's own buttons
    }
    // One map for every layout: letters by their lower case (Shift+F is
    // still f), the rest by their key name.
    const k = e.key.length === 1 ? e.key.toLowerCase() : e.key;
    const act = {
      " ": () => (onButton ? false : this.toggle()),
      k: () => this.toggle(),
      ArrowLeft: () => this.jump(-10),
      ArrowRight: () => this.jump(10),
      ArrowUp: () => this.volumeBy(0.05),
      ArrowDown: () => this.volumeBy(-0.05),
      f: () => this.fullscreen(),
      m: () => this.mute(),
      c: () => this.cycleSub(),
      "[": () => this.delayBy(-DELAY_STEP),
      "]": () => this.delayBy(DELAY_STEP),
      "<": () => this.speedBy(-1),
      ">": () => this.speedBy(1),
    }[k];
    if (!act) return;
    // The volume slider keeps its own arrows; the seek bar's are ±10 s.
    if (onRange && (t === this.vol || !e.key.startsWith("Arrow"))) return;
    if (act() === false) return;
    e.preventDefault();
    this.wake();
  }

  // ---------------------------------------------------------------- reports

  body(event, position) {
    return {
      ticket: this.info.ticket, event, position_s: Math.max(0, position ?? this.fileTime()),
      duration_s: this.duration() || 0, paused: this.v.paused, transcoded: this.info.mode === "hls",
      // A track added online is Movie Night's, not one of Jellyfin's.
      ...(this.audio != null ? { audio: this.audio } : {}), ...(typeof this.sub === "number" ? { subtitle: this.sub } : {}),
    };
  }

  send(event) {
    if (!this.info || !this.startedTicket && event !== "start") return;
    report("/api/v1/watch/report", this.body(event)).catch(() => { /* the next report carries on */ });
  }

  // stop is the last report of a play: at the end (the watch is recorded
  // when it is past the end rule), or as the page goes away.
  stop(position) {
    if (!this.info || !this.startedTicket || this.stopped) return;
    this.stopped = true;
    const title = this.info.title, key = this.info.key, movie = this.media === "movie";
    report("/api/v1/watch/report", this.body("stop", position), { keepalive: true }).then((res) => {
      if (!res || !res.watched) return;
      const st = states.get(key) || {};
      setState(key, { watched: (st.watched || 0) + 1, ...(movie ? { watchlist: false } : {}) });
      toast(`Marked ${title} as watched`);
    }).catch(() => { /* nothing to undo */ }).finally(() => {
      // The title page (shown again by Back before this answer came)
      // reads its "Watching now" line again.
      document.dispatchEvent(new CustomEvent("mn:played", { detail: { key } }));
    });
  }

  destroy() {
    if (this.destroyed) return;
    this.stop();
    this.destroyed = true;
    clearInterval(this.timer);
    clearTimeout(this.idleTimer);
    clearTimeout(this.osdTimer);
    if (this.frame) cancelAnimationFrame(this.frame);
    this.frame = null;
    for (const off of this.listeners) off();
    this.listeners = [];
    if (this.v) {
      this.v.pause();
      this.clearSubs();
      this.teardownEngine();
    }
    if (document.fullscreenElement) document.exitFullscreen().catch(() => {});
    this.root.replaceChildren();
  }
}
