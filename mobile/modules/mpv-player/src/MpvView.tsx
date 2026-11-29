// <MpvView>: the native player view, and the typed methods on its ref.
// Native code only loads files, runs mpv commands and sets properties; what
// each control means in mpv's terms is written here, once for both platforms.
import { useImperativeHandle, useMemo, useRef, type Ref } from "react";
import type { NativeSyntheticEvent, ViewProps } from "react-native";
import { requireNativeView } from "expo";

import { num, parseChapters, parseTracks } from "./parse";
import type { MpvChapter, MpvHandle, MpvProgress, MpvTrack } from "./types";

type Native = {
  load(url: string, headers: Record<string, string>, start: number): Promise<void>;
  command(args: string[]): Promise<void>;
  setProperty(name: string, value: string): Promise<void>;
};

type Ev<T> = NativeSyntheticEvent<T>;

type NativeProps = ViewProps & {
  ref?: Ref<Native>;
  hwdec?: string;
  progressInterval?: number;
  onLoad?: (e: Ev<{ duration: number }>) => void;
  onProgress?: (e: Ev<MpvProgress>) => void;
  onPlayback?: (e: Ev<{ paused: boolean }>) => void;
  onBuffering?: (e: Ev<{ buffering: boolean }>) => void;
  onEnded?: (e: Ev<{ position: number }>) => void;
  onTracks?: (e: Ev<{ json: string }>) => void;
  onChapters?: (e: Ev<{ json: string }>) => void;
  onError?: (e: Ev<{ message: string; code?: number }>) => void;
};

const NativeMpvView = requireNativeView<NativeProps>("MpvPlayer");

export type MpvViewProps = ViewProps & {
  ref?: Ref<MpvHandle>;
  /** mpv's hwdec; auto-safe (hardware decoding where mpv trusts it) by default. */
  hwdec?: string;
  /** Milliseconds between position events while playing; 500 by default. */
  progressInterval?: number;
  onLoad?: (duration: number) => void;
  onProgress?: (p: MpvProgress) => void;
  onPlayback?: (paused: boolean) => void;
  onBuffering?: (buffering: boolean) => void;
  onEnded?: (position: number) => void;
  onTracks?: (tracks: MpvTrack[]) => void;
  onChapters?: (chapters: MpvChapter[]) => void;
  onError?: (message: string) => void;
};

export function MpvView({ ref, hwdec = "auto-safe", progressInterval = 500, onLoad, onProgress, onPlayback, onBuffering, onEnded, onTracks, onChapters, onError, ...rest }: MpvViewProps) {
  const native = useRef<Native>(null);

  useImperativeHandle(ref, (): MpvHandle => {
    const prop = (name: string, value: string) => native.current?.setProperty(name, value) ?? Promise.resolve();
    const cmd = (...args: string[]) => native.current?.command(args) ?? Promise.resolve();
    return {
      load: (url, headers = {}, start = 0) => native.current?.load(url, headers, start) ?? Promise.resolve(),
      play: () => prop("pause", "no"),
      pause: () => prop("pause", "yes"),
      // Always exact: mpv's default for a relative seek is the nearest
      // keyframe, which in a film with keyframes 10 s apart turned +10 s into
      // +18.5 s and -10 s into -11.5 s (measured 2026-11-28). Exact decodes
      // from the keyframe before and shows the very second asked for.
      seek: (seconds, mode = "absolute") => cmd("seek", num(seconds), `${mode}+exact`),
      setAudioTrack: (id) => prop("aid", id == null ? "no" : String(id)),
      setSubtitleTrack: (id) => prop("sid", id == null ? "no" : String(id)),
      addSubtitle: (url, { title = "", lang = "", select = true } = {}) => cmd("sub-add", url, select ? "select" : "auto", title, lang),
      setSubtitleDelay: (s) => prop("sub-delay", num(s)),
      setSubtitleScale: (x) => prop("sub-scale", num(x)),
      setSpeed: (x) => prop("speed", num(x)),
      setAspect: (ratio) => prop("video-aspect-override", ratio ?? "no"),
      setPanscan: (v) => prop("panscan", num(v)),
      // video-zoom is a power of two: log2(1.25) makes the picture 25 % larger.
      setZoom: (f) => prop("video-zoom", num(Math.log2(Math.max(f, 0.01)))),
      setKeepAspect: (keep) => prop("keepaspect", keep ? "yes" : "no"),
      setChapter: (i) => prop("chapter", String(i)),
      stop: () => cmd("stop"),
      command: cmd,
      setProperty: prop,
    };
  }, []);

  // Native events are unwrapped here so screens never see nativeEvent.
  const handlers = useMemo(() => ({
    onLoad: onLoad && ((e: Ev<{ duration: number }>) => onLoad(e.nativeEvent.duration)),
    onProgress: onProgress && ((e: Ev<MpvProgress>) => onProgress(e.nativeEvent)),
    onPlayback: onPlayback && ((e: Ev<{ paused: boolean }>) => onPlayback(e.nativeEvent.paused)),
    onBuffering: onBuffering && ((e: Ev<{ buffering: boolean }>) => onBuffering(e.nativeEvent.buffering)),
    onEnded: onEnded && ((e: Ev<{ position: number }>) => onEnded(e.nativeEvent.position)),
    onTracks: onTracks && ((e: Ev<{ json: string }>) => onTracks(parseTracks(e.nativeEvent.json))),
    onChapters: onChapters && ((e: Ev<{ json: string }>) => onChapters(parseChapters(e.nativeEvent.json))),
    onError: onError && ((e: Ev<{ message: string }>) => onError(e.nativeEvent.message)),
  }), [onLoad, onProgress, onPlayback, onBuffering, onEnded, onTracks, onChapters, onError]);

  return <NativeMpvView ref={native} hwdec={hwdec} progressInterval={progressInterval} {...handlers} {...rest} />;
}
