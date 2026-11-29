// The watch API, as the player uses it: POST .../watch starts a play (or
// continues one on a fresh stream), POST /watch/report says where it is,
// and the stream itself comes from Movie Night's proxy (/api/v1/stream/...).
import { api, authHeaders, serverUrl, titlePath } from "../api";
import type { OnlineSubtitle, SubtitleLanguagesOut, SubtitleResult, SubtitleSearchOut, WatchOut, WatchReportIn, WatchReportOut } from "../types";
import { CAPS } from "./logic";

export type WatchAsk = {
  season?: number | null;
  episode?: number | null;
  audio?: number | null;
  burn?: number | null;
  /** The ticket of the play this continues (another audio track, a
   * burnt-in subtitle, a failed stream). */
  replace?: string | null;
};

export function askWatch(media: string, tmdbId: number, a: WatchAsk): Promise<WatchOut> {
  return api.post<WatchOut>(`${titlePath({ media_type: media, tmdb_id: tmdbId })}/watch`, {
    season: a.season ?? null, episode: a.episode ?? null, caps: CAPS,
    ...(a.audio != null ? { audio: a.audio } : {}),
    ...(a.burn != null ? { burn_subtitle: a.burn } : {}),
    ...(a.replace ? { replace: a.replace } : {}),
  });
}

export function report(body: WatchReportIn): Promise<WatchReportOut> {
  return api.post<WatchReportOut>("/api/v1/watch/report", body);
}

/** The server's stream paths are relative; mpv needs the whole address. */
export const absolute = (path: string) => (/^https?:\/\//i.test(path) ? path : `${serverUrl()}${path}`);

/** Sent with every stream request. The ticket in the address is what the
 * proxy checks; the token gets the request through a reverse proxy that
 * guards /api, as every other call of the app does. */
export const streamHeaders = () => authHeaders();

// ---------------------------------------------------------------------------
// Download subtitles (server/internal/rw/subtitles), as the website's player
// uses them: every call about a file names the play by its stream ticket.
// ---------------------------------------------------------------------------

const subtitlesPath = (media: string, tmdbId: number) => `${titlePath({ media_type: media, tmdb_id: tmdbId })}/subtitles`;

/** The languages Download subtitles offers, and the person's own. */
export const subtitleLanguages = () => api.get<SubtitleLanguagesOut>("/api/v1/subtitles/languages");

/** Every subtitle source at once, best first; machine-translated ones only when asked for. */
export function searchSubtitles(media: string, tmdbId: number, ticket: string, language: string, machine: boolean): Promise<SubtitleSearchOut> {
  const q = new URLSearchParams({ ticket, language, ...(machine ? { machine: "true" } : {}) });
  return api.get<SubtitleSearchOut>(`${subtitlesPath(media, tmdbId)}/search?${q}`, 60_000);
}

/** Downloads a result and keeps it as a track of the playing file for the household. */
export const addSubtitle = (media: string, tmdbId: number, ticket: string, r: Pick<SubtitleResult, "source" | "id">) =>
  api.post<OnlineSubtitle>(subtitlesPath(media, tmdbId), { ticket, source: r.source, id: r.id });

export const removeSubtitle = (id: number) => api.del<{ ok: boolean }>(`/api/v1/subtitles/${id}`);

/** A stored subtitle's delay, for every device. */
export const saveSubtitleDelay = (id: number, delay: number) => api.put<{ ok: boolean }>(`/api/v1/subtitles/${id}/delay`, { delay_s: delay });

/** The subtitle picked (or Off): the title's next play starts with it. */
export const rememberSubtitle = (media: string, tmdbId: number, body: { ticket: string; track: string; language?: string; forced?: boolean; hearing_impaired?: boolean }) =>
  api.put<{ ok: boolean }>(`${titlePath({ media_type: media, tmdb_id: tmdbId })}/subtitle-choice`, body);
