// What <MpvView> reports, already parsed from mpv's JSON.

/** One entry of mpv's track-list. `id` is mpv's own track id (aid/sid);
 * `ffIndex` is the stream's index in the file, which is Jellyfin's index
 * for an embedded track. */
export type MpvTrack = {
  id: number;
  type: "video" | "audio" | "sub";
  title?: string;
  lang?: string;
  codec?: string;
  ffIndex?: number;
  external: boolean;
  externalFilename?: string;
  selected: boolean;
  default: boolean;
  forced: boolean;
};

export type MpvChapter = { title: string; time: number };

export type MpvProgress = { position: number; duration: number; cached: number };

/** The methods on a <MpvView> ref. */
export type MpvHandle = {
  /** Plays url from `start` seconds, sending `headers` with every request
   * (the file, HLS playlists and segments, added subtitles). */
  load(url: string, headers?: Record<string, string>, start?: number): Promise<void>;
  play(): Promise<void>;
  pause(): Promise<void>;
  /** An exact seek (mpv's +exact), to the second asked for. */
  seek(seconds: number, mode?: "absolute" | "relative"): Promise<void>;
  /** mpv's track id, or null for none. */
  setAudioTrack(id: number | null): Promise<void>;
  setSubtitleTrack(id: number | null): Promise<void>;
  /** Adds a subtitle file by URL (mpv's sub-add); `select` shows it at once. */
  addSubtitle(url: string, opts?: { title?: string; lang?: string; select?: boolean }): Promise<void>;
  /** Seconds; positive shows lines later. */
  setSubtitleDelay(seconds: number): Promise<void>;
  setSubtitleScale(scale: number): Promise<void>;
  setSpeed(speed: number): Promise<void>;
  /** "16:9", "4:3", "2.39:1"..., or null for the file's own. */
  setAspect(ratio: string | null): Promise<void>;
  /** 0 fits the picture, 1 crops it to fill the screen. */
  setPanscan(amount: number): Promise<void>;
  /** A scale factor: 1 is none, 1.25 is 25 % larger. */
  setZoom(factor: number): Promise<void>;
  /** false stretches the picture to the screen. */
  setKeepAspect(keep: boolean): Promise<void>;
  setChapter(index: number): Promise<void>;
  stop(): Promise<void>;
  /** Any other mpv command or property, for what the typed ones don't cover. */
  command(...args: string[]): Promise<void>;
  setProperty(name: string, value: string): Promise<void>;
};
