// The player's state and actions, between the watch API and <MpvView>; the
// screen and its controls only draw what this holds and call what it gives.
// It follows the website's player: the same start, resume prompt, reports,
// track rules, retry and end of play.
//
// Values the mpv callbacks read are kept in refs as well as state, so the
// callbacks never go stale and the native view never gets new handlers.
import { type RefObject, useCallback, useEffect, useMemo, useRef, useState } from "react";
import { AppState } from "react-native";
import { activateKeepAwakeAsync, deactivateKeepAwake } from "expo-keep-awake";

import type { MpvHandle, MpvTrack, MpvChapter } from "../../../modules/mpv-player";
import { ApiError } from "../api";
import { getTitleState, setTitleState } from "../titleState";
import type { OnlineSubtitle, SubtitleLanguagesOut, SubtitleResult, SubtitleSearchOut, WatchOut, WatchReportIn, WatchSegment } from "../types";
import { createClock } from "./clock";
import {
  type PendingSeek, type Picture, REPORT_EVERY_MS, SIZES, SPEEDS, type SubKey, choiceBody, jumpTarget, onlineKey, onlineOf, pictureSettings,
  planAudio, planSubtitle, reportBody, seekSettled, segmentAt, shouldAskResume, showNext, skipTarget, startingSub, step, trackOf,
} from "./logic";
import { loadPlayerPrefs, saveDelay, saveSize } from "./prefs";
import {
  absolute, addSubtitle, askWatch, rememberSubtitle, removeSubtitle, report, saveSubtitleDelay, searchSubtitles, streamHeaders, subtitleLanguages,
} from "./watchApi";

const KEEP_AWAKE_TAG = "movienight-player";

/** After the last delay change, how long before a stored online subtitle's delay is saved. */
const DELAY_SAVE_AFTER = 600;

export type Phase = "starting" | "resume" | "playing" | "failed";

export type PlayerTarget = { media: string; tmdbId: number; season: number | null; episode: number | null };

export function usePlayer(target: PlayerTarget, mpvRef: RefObject<MpvHandle | null>, { notify, onNext, onStopped }: {
  /** A short message for the person (a toast). */
  notify: (message: string, error?: boolean) => void;
  /** Go to this episode (Next episode, Skip credits at the end). */
  onNext: (season: number, episode: number) => void;
  /** The last report reached the server (or failed): screens behind can
   * show where the play got to. */
  onStopped: () => void;
}) {
  const { media, tmdbId, season, episode } = target;
  const clock = useMemo(() => createClock(), []);

  const [info, setInfoState] = useState<WatchOut | null>(null);
  const [phase, setPhase] = useState<Phase>("starting");
  const [error, setError] = useState("");
  const [paused, setPaused] = useState(false);
  const [buffering, setBuffering] = useState(true);
  const [ended, setEnded] = useState(false);
  const [audio, setAudio] = useState<number | null>(null);
  const [sub, setSub] = useState<SubKey | null>(null);
  // Subtitles found online for this file (the household's), and Download
  // subtitles' state: the languages, the one searched, the last answer.
  const [online, setOnlineState] = useState<OnlineSubtitle[]>([]);
  const [languages, setLanguages] = useState<SubtitleLanguagesOut | null>(null);
  const [language, setLanguage] = useState("en");
  const [machine, setMachine] = useState(false);
  const [found, setFound] = useState<SubtitleSearchOut | null>(null);
  const [searching, setSearching] = useState(false);
  const [picking, setPicking] = useState(false);
  const [delay, setDelayState] = useState(0);
  const [size, setSizeState] = useState(1);
  const [speed, setSpeedState] = useState(1);
  const [picture, setPictureState] = useState<Picture>("fit");
  const [aspect, setAspectState] = useState<string | null>(null);
  const [fileChapters, setFileChapters] = useState<MpvChapter[]>([]);
  // What shows over the picture: changes a few times a play, not per tick.
  const [segment, setSegment] = useState<WatchSegment | null>(null);
  const [nextShown, setNextShown] = useState(false);

  const box = useRef({
    info: null as WatchOut | null,
    tracks: [] as MpvTrack[],
    audio: null as number | null,
    sub: null as SubKey | null,
    online: [] as OnlineSubtitle[],
    fileDelay: 0,           // the file's own tracks: one delay per title, on this phone
    delayTimer: null as ReturnType<typeof setTimeout> | null,
    pendingDelay: null as { id: number; delay: number } | null,
    paused: false,
    ended: false,
    loaded: false,          // the current ticket's file is open
    started: null as string | null, // the ticket "start" was reported for
    stopped: false,
    retried: false,
    applyOnTracks: false,   // put the chosen tracks in once mpv lists them
    destroyed: false,
    // A seek mpv hasn't finished (logic.ts, Seeking): its target is shown
    // meanwhile; seeking is mpv's buffering flag, which a seek raises.
    pending: null as PendingSeek | null,
    seeking: false,
    delay: 0,
    size: 1,
    speed: 1,
  });

  const setInfo = useCallback((i: WatchOut) => { box.current.info = i; setInfoState(i); }, []);
  const setOnline = useCallback((o: OnlineSubtitle[]) => { box.current.online = o; setOnlineState(o); }, []);
  // The screen's callbacks, read when used, so a new one never restarts the play.
  const say = useRef(notify);
  const next = useRef(onNext);
  const stopped = useRef(onStopped);
  useEffect(() => { say.current = notify; next.current = onNext; stopped.current = onStopped; });
  const phaseRef = useRef(phase);
  useEffect(() => { phaseRef.current = phase; }, [phase]);

  // ------------------------------------------------------------------ reports

  const send = useCallback((event: WatchReportIn["event"], position?: number) => {
    const i = box.current.info;
    if (!i || (!box.current.started && event !== "start")) return null;
    const c = clock.get();
    return report(reportBody(i, event, {
      position: position ?? c.position, duration: c.duration || i.duration_s, paused: box.current.paused, audio: box.current.audio, subtitle: box.current.sub,
    })).catch(() => null); // the next report carries on
  }, [clock]);

  // The last report of a play: at the end (recording the watch when it is
  // past the end rule), or as the player closes.
  const stop = useCallback((position?: number) => {
    const i = box.current.info;
    if (!i || !box.current.started || box.current.stopped) return;
    box.current.stopped = true;
    send("stop", position)?.then((res) => {
      stopped.current();
      if (!res?.watched) return;
      setTitleState(i.key, { watched: (getTitleState(i.key).watched || 0) + 1, ...(i.media_type === "movie" ? { watchlist: false } : {}) });
      say.current(`Marked ${i.title} as watched`);
    });
  }, [send]);

  // ------------------------------------------------------------------ loading

  const unend = useCallback(() => {
    if (!box.current.ended) return;
    box.current.ended = false;
    setEnded(false);
  }, []);

  const load = useCallback((i: WatchOut, at: number) => {
    box.current.loaded = false;
    box.current.applyOnTracks = true;
    box.current.tracks = [];
    box.current.pending = null;
    // The bar starts where the play does (a resume), not at 0:00.
    clock.set({ position: at });
    unend();
    // sid outlives a file in mpv: none until the chosen one is put in, so
    // the file's own default never flashes up first.
    mpvRef.current?.setSubtitleTrack(null);
    mpvRef.current?.load(absolute(i.url), streamHeaders(), at);
  }, [clock, mpvRef, unend]);

  // Every seek goes here: exact (MpvView), and the target held on screen
  // until mpv is there, so the bar never snaps back to the old second and
  // presses of ±10 s add up from where the last one was going.
  const seekTo = useCallback((t: number) => {
    const to = Math.max(0, t);
    box.current.pending = { target: to, at: Date.now(), started: false };
    clock.set({ position: to });
    mpvRef.current?.seek(to);
  }, [clock, mpvRef]);

  const fail = useCallback((message: string) => {
    stop();
    setError(message);
    setPhase("failed");
  }, [stop]);

  // Asks for a fresh stream of the same play (another audio track for HLS,
  // a burnt-in subtitle or none, a failed stream) and carries on from the
  // same second. Audio is sent only for HLS: with the file itself mpv
  // switches tracks on its own, and naming a non-default track would make
  // the server send HLS instead.
  const restart = useCallback(async ({ audio: a, burn }: { audio?: number | null; burn?: number | null } = {}) => {
    const i = box.current.info;
    if (!i) return false;
    const at = clock.get().position;
    setBuffering(true);
    let fresh: WatchOut;
    try {
      fresh = await askWatch(media, tmdbId, {
        season, episode, replace: i.ticket,
        audio: a !== undefined ? a : i.mode === "hls" ? box.current.audio : null,
        burn: burn !== undefined ? burn : i.burnt_subtitle,
      });
    } catch (e) {
      setBuffering(false);
      if (e instanceof ApiError && e.status === 403) fail(e.message);
      else say.current((e as Error).message, true);
      return false;
    }
    if (box.current.destroyed) return false;
    setInfo(fresh);
    setOnline(fresh.online_subtitles);
    if (fresh.mode === "hls") { box.current.audio = fresh.audio_index ?? null; setAudio(box.current.audio); }
    box.current.started = null; // a new stream is a new Jellyfin play session
    box.current.stopped = false;
    load(fresh, at);
    return true;
  }, [clock, episode, fail, load, media, season, setInfo, setOnline, tmdbId]);

  // ------------------------------------------------------------------ tracks

  const applySub = useCallback(async (key: SubKey | null) => {
    const i = box.current.info;
    const p = mpvRef.current;
    if (!i || !p) return;
    const t = trackOf(key, i, box.current.online);
    const plan = planSubtitle(t, i.mode, box.current.tracks, absolute);
    if (plan.do === "burn") {
      if (i.burnt_subtitle !== plan.index) await restart({ burn: plan.index });
      return;
    }
    if (i.burnt_subtitle != null) {
      // Leaving a burnt-in subtitle: a clean stream first; the choice is
      // put in when mpv lists the new stream's tracks.
      await restart({ burn: null });
      return;
    }
    if (plan.do === "off") await p.setSubtitleTrack(null);
    else if (plan.do === "select") await p.setSubtitleTrack(plan.id);
    else await p.addSubtitle(plan.url, { title: plan.title, lang: plan.lang, select: true });
  }, [mpvRef, restart]);

  // The delay that goes with a subtitle: a stored online one keeps its
  // own (on the server, for every device); the file's tracks share one.
  const applyDelay = useCallback((key: SubKey | null) => {
    const o = onlineOf(key, box.current.online);
    const d = o ? o.delay_s : box.current.fileDelay;
    box.current.delay = d;
    setDelayState(d);
    mpvRef.current?.setSubtitleDelay(d);
  }, [mpvRef]);

  /** Shows a subtitle (null: none). remember: the person picked it in the
   * menu, so the title's next play starts with it (sent alongside). */
  const chooseSub = useCallback((key: SubKey | null, remember = true) => {
    box.current.sub = key;
    setSub(key);
    applyDelay(key);
    applySub(key);
    const i = box.current.info;
    if (remember && i) {
      rememberSubtitle(media, tmdbId, choiceBody(i.ticket, key, trackOf(key, i, box.current.online)))
        .catch((e: Error) => say.current(e.message, true));
    }
  }, [applyDelay, applySub, media, tmdbId]);

  // ------------------------------------------------------------------ download subtitles

  const search = useCallback(async (lang: string, withMachine: boolean) => {
    const i = box.current.info;
    if (!i) return;
    setSearching(true);
    setFound(null);
    try {
      setFound(await searchSubtitles(media, tmdbId, i.ticket, lang, withMachine));
    } catch (e) {
      setFound({ results: [], hidden: 0, notes: [(e as Error).message] });
    }
    setSearching(false);
  }, [media, tmdbId]);

  /** Opens Download subtitles: the languages once, then a search at once. */
  const openSearch = useCallback(async () => {
    if (found || searching) return;
    let lang = language;
    if (!languages) {
      try {
        const l = await subtitleLanguages();
        setLanguages(l);
        lang = l.default;
        setLanguage(lang);
      } catch (e) {
        setFound({ results: [], hidden: 0, notes: [(e as Error).message] });
        return;
      }
    }
    search(lang, machine);
  }, [found, language, languages, machine, search, searching]);

  const chooseLanguage = useCallback((code: string) => { setLanguage(code); setMachine(false); search(code, false); }, [search]);
  /** Machine-translated results, only when asked for (as on the website). */
  const showMachine = useCallback(() => { setMachine(true); search(language, true); }, [language, search]);

  /** Downloads a result, keeps it as a track of this file and shows it;
   * the film plays on. Says whether it worked (the menu then closes). */
  const pickResult = useCallback(async (r: SubtitleResult): Promise<boolean> => {
    const i = box.current.info;
    if (!i || picking) return false;
    setPicking(true);
    try {
      const t = await addSubtitle(media, tmdbId, i.ticket, r);
      setOnline([...box.current.online.filter((o) => o.id !== t.id), t]);
      chooseSub(onlineKey(t.id));
      say.current(t.label);
      return true;
    } catch (e) {
      say.current((e as Error).message, true);
      return false;
    } finally {
      setPicking(false);
    }
  }, [chooseSub, media, picking, setOnline, tmdbId]);

  /** Removes a stored online subtitle for everyone (its adder or an admin). */
  const removeOnline = useCallback(async (o: OnlineSubtitle) => {
    try {
      await removeSubtitle(o.id);
    } catch (e) {
      say.current((e as Error).message, true);
      return;
    }
    setOnline(box.current.online.filter((x) => x.id !== o.id));
    if (box.current.sub === onlineKey(o.id)) chooseSub(null);
  }, [chooseSub, setOnline]);

  /** Sends a stored subtitle's delay waiting to be saved, if any. */
  const flushDelay = useCallback(() => {
    const b = box.current;
    if (b.delayTimer) { clearTimeout(b.delayTimer); b.delayTimer = null; }
    const p = b.pendingDelay;
    b.pendingDelay = null;
    if (p) saveSubtitleDelay(p.id, p.delay).catch((e: Error) => say.current(e.message, true));
  }, []);

  const chooseAudio = useCallback((index: number) => {
    const i = box.current.info;
    if (!i || index === box.current.audio) return;
    const plan = planAudio(index, i.mode, box.current.tracks);
    box.current.audio = index;
    setAudio(index);
    if (plan.do === "select") mpvRef.current?.setAudioTrack(plan.id);
    else restart({ audio: index });
  }, [mpvRef, restart]);

  // ------------------------------------------------------------------ start

  // One play per mount: the screen is keyed by title and episode, so the
  // next episode is a fresh player, not this one reset.
  useEffect(() => {
    let cancelled = false;
    const b = box.current;
    b.destroyed = false;
    (async () => {
      const [prefs, first] = await Promise.all([
        loadPlayerPrefs(media, tmdbId),
        askWatch(media, tmdbId, { season, episode }).catch((e: Error) => e),
      ]);
      if (cancelled) return;
      box.current.delay = prefs.delay; setDelayState(prefs.delay);
      box.current.size = prefs.size; setSizeState(prefs.size);
      if (first instanceof Error) { fail(first.message); return; }
      setInfo(first);
      box.current.audio = first.audio_index ?? null; setAudio(box.current.audio);
      setOnline(first.online_subtitles);
      box.current.fileDelay = prefs.delay;
      box.current.sub = startingSub(first); setSub(box.current.sub);
      if (onlineOf(box.current.sub, first.online_subtitles)) { box.current.delay = onlineOf(box.current.sub, first.online_subtitles)!.delay_s; setDelayState(box.current.delay); }
      if (shouldAskResume(first.resume_s, first.duration_s)) setPhase("resume");
      else { setPhase("playing"); load(first, 0); }
    })();
    return () => {
      cancelled = true;
      b.destroyed = true;
      flushDelay();
      stop();
    };
  }, [media, tmdbId, season, episode]); // eslint-disable-line react-hooks/exhaustive-deps

  /** The answer to "Resume from ...?": that second, or the start. */
  const begin = useCallback((at: number) => {
    if (!box.current.info) return;
    setPhase("playing");
    load(box.current.info, at);
  }, [load]);

  // Progress every 10 s while playing, as the website does.
  useEffect(() => {
    const timer = setInterval(() => { if (box.current.loaded && !box.current.paused && !box.current.ended) send("progress"); }, REPORT_EVERY_MS);
    return () => clearInterval(timer);
  }, [send]);

  // Into the background: pause (the report says where), as a phone's video
  // apps do. The screen stays awake only while the film plays.
  useEffect(() => {
    const sub = AppState.addEventListener("change", (s) => { if (s !== "active" && !box.current.paused) mpvRef.current?.pause(); });
    return () => sub.remove();
  }, [mpvRef]);
  useEffect(() => {
    if (phase === "playing" && !paused && !ended) activateKeepAwakeAsync(KEEP_AWAKE_TAG).catch(() => {});
    else deactivateKeepAwake(KEEP_AWAKE_TAG).catch(() => {});
  }, [phase, paused, ended]);
  useEffect(() => () => { deactivateKeepAwake(KEEP_AWAKE_TAG).catch(() => {}); }, []);

  // ------------------------------------------------------------------ mpv events

  const events = useMemo(() => ({
    onLoad: (duration: number) => {
      box.current.loaded = true;
      if (duration > 0) clock.set({ duration });
      // Subtitle delay and size carry over from the last time.
      mpvRef.current?.setSubtitleDelay(box.current.delay);
      mpvRef.current?.setSubtitleScale(box.current.size);
    },
    onProgress: (p: { position: number; duration: number; cached: number }) => {
      const i = box.current.info;
      const b = box.current;
      if (b.pending && seekSettled(b.pending, p.position, b.seeking, Date.now())) b.pending = null;
      // While a seek is under way mpv still reports the old second.
      const position = b.pending ? b.pending.target : p.position;
      clock.set({ position, duration: p.duration || i?.duration_s || 0, cached: p.cached });
      if (!i) return;
      const seg = segmentAt(i.segments, p.position);
      setSegment((old) => (old?.start_s === seg?.start_s && old?.kind === seg?.kind ? old : seg));
      setNextShown(showNext(i, p.position, p.duration || i.duration_s, box.current.ended, seg));
      if (box.current.loaded && !box.current.paused && box.current.started !== i.ticket) {
        box.current.started = i.ticket;
        box.current.stopped = false;
        send("start");
      }
    },
    onPlayback: (isPaused: boolean) => {
      box.current.paused = isPaused;
      setPaused(isPaused);
      if (isPaused && box.current.loaded && !box.current.ended) send("pause");
      // Played again after the end: the play goes on and will stop again.
      if (!isPaused && box.current.loaded && box.current.started === box.current.info?.ticket) box.current.stopped = false;
    },
    onBuffering: (on: boolean) => {
      const b = box.current;
      b.seeking = on;
      if (b.pending && on) b.pending.started = true;
      setBuffering(on);
    },
    onEnded: (position: number) => {
      const i = box.current.info;
      box.current.ended = true;
      setEnded(true);
      if (i) setNextShown(showNext(i, position, clock.get().duration, true, null));
      stop(clock.get().duration || position);
    },
    onTracks: (tracks: MpvTrack[]) => {
      box.current.tracks = tracks;
      // The first list of a newly opened file: put in the chosen audio and
      // subtitles (after a restart, the ones chosen before it).
      if (!box.current.applyOnTracks || !tracks.some((t) => t.type !== "sub")) return;
      box.current.applyOnTracks = false;
      const i = box.current.info;
      if (i?.mode === "direct" && box.current.audio != null) {
        const plan = planAudio(box.current.audio, "direct", tracks);
        if (plan.do === "select" && !tracks.find((t) => t.id === plan.id)?.selected) mpvRef.current?.setAudioTrack(plan.id);
      }
      applySub(box.current.sub);
    },
    onChapters: setFileChapters,
    onError: async (message: string) => {
      if (box.current.destroyed) return;
      // An expired ticket or a dropped connection gets one fresh stream
      // from the same second; a second failure is shown.
      if (!box.current.retried && box.current.info && phaseRef.current === "playing") {
        box.current.retried = true;
        if (await restart({})) return;
      }
      fail(/\b403\b/.test(message) ? "This stream link has expired" : "The stream stopped");
    },
  }), [applySub, clock, fail, mpvRef, restart, send, stop]);

  // ------------------------------------------------------------------ controls

  const controls = useMemo(() => ({
    toggle: () => {
      if (box.current.ended) { unend(); seekTo(0); mpvRef.current?.play(); }
      else if (box.current.paused) mpvRef.current?.play();
      else mpvRef.current?.pause();
    },
    seek: (t: number) => { unend(); seekTo(t); },
    jump: (s: number) => {
      if (s < 0) unend();
      const c = clock.get();
      seekTo(jumpTarget(c.position, c.duration, box.current.pending, s));
    },
    skip: () => {
      const i = box.current.info;
      const seg = i && segmentAt(i.segments, clock.get().position);
      if (!i || !seg) return;
      const to = skipTarget(seg, i, clock.get().duration);
      if (to === "next" && i.next) next.current(i.next.season, i.next.episode);
      else if (typeof to === "number") seekTo(to);
    },
    next: () => { const n = box.current.info?.next; if (n) next.current(n.season, n.episode); },
    setDelay: (d: number) => {
      d = Math.round(d * 10) / 10;
      const b = box.current;
      b.delay = d;
      setDelayState(d);
      mpvRef.current?.setSubtitleDelay(d);
      const o = onlineOf(b.sub, b.online);
      if (o) {
        // Saved on the server once the presses stop, for every device.
        setOnline(b.online.map((x) => (x.id === o.id ? { ...x, delay_s: d } : x)));
        b.pendingDelay = { id: o.id, delay: d };
        if (b.delayTimer) clearTimeout(b.delayTimer);
        b.delayTimer = setTimeout(flushDelay, DELAY_SAVE_AFTER);
      } else {
        b.fileDelay = d;
        saveDelay(media, tmdbId, d);
      }
    },
    sizeBy: (dir: 1 | -1) => {
      const s = step(SIZES, box.current.size, dir);
      box.current.size = s;
      setSizeState(s);
      mpvRef.current?.setSubtitleScale(s);
      saveSize(s);
    },
    setSpeed: (s: number) => { box.current.speed = s; setSpeedState(s); mpvRef.current?.setSpeed(s); },
    speedBy: (dir: 1 | -1) => { const s = step(SPEEDS, box.current.speed, dir); box.current.speed = s; setSpeedState(s); mpvRef.current?.setSpeed(s); },
    setPicture: (p: Picture) => {
      const s = pictureSettings(p);
      setPictureState(p);
      mpvRef.current?.setPanscan(s.panscan);
      mpvRef.current?.setKeepAspect(s.keepAspect);
      mpvRef.current?.setZoom(s.zoom);
    },
    setAspect: (a: string | null) => { setAspectState(a); mpvRef.current?.setAspect(a); },
    chooseSub,
    chooseAudio,
    begin,
    openSearch,
    chooseLanguage,
    showMachine,
    pickResult,
    removeOnline,
  }), [begin, chooseAudio, chooseLanguage, chooseSub, clock, flushDelay, media, mpvRef, openSearch, pickResult, removeOnline, seekTo, setOnline, showMachine, tmdbId, unend]);

  return {
    clock, events, controls,
    info, phase, error, paused, buffering, ended, audio, sub, delay, size, speed, picture, aspect, fileChapters, segment, nextShown,
    online, languages, language, machine, found, searching, picking,
  };
}

export type Player = ReturnType<typeof usePlayer>;
