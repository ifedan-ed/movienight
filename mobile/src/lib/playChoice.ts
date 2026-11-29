// What Play does for one title, from the server's play info
// (GET /api/v1/title/{media}/{id}/play) and what this device can do. Kept
// apart from the sheet so the rules can be tested without React Native
// (tests/play-choice.test.cjs); it imports nothing at run time.
//
// Everything plays in the app's own player, the library's copy or
// Jellyfin's alike. Jellyfin, Infuse and Kodi still play by themselves, and
// their plays come into Movie Night as before.
import type { PlayInfo } from "./types";

export type PlayChoice =
  /** Not in any library (yet). */
  | { kind: "missing" }
  /** The app's own player, at once. */
  | { kind: "here" }
  /** This device has no player of its own (Android 7, the web build): the
   * website plays it. */
  | { kind: "website" };

export function playChoice(info: Pick<PlayInfo, "available">, device: { playHere: boolean }): PlayChoice {
  if (!info.available) return { kind: "missing" };
  return device.playHere ? { kind: "here" } : { kind: "website" };
}

/** The app's player screen, or the website's, for one title or episode. */
export function watchPath(media: string, id: number, season?: number | null, episode?: number | null) {
  return `/watch/${media}/${id}` + (season != null && episode != null ? `?season=${season}&episode=${episode}` : "");
}
