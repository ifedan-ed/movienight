// What a season page offers to request, from the season the server sent
// (GET /api/v1/title/tv/{id}/season/{n}, SeasonOut): Request on each
// episode that isn't in a library and that nothing is asked for of, and
// Request on the season while any such episode is left. Kept apart from
// the screen so the rules can be tested without React Native
// (tests/season-requests.test.cjs); it imports nothing at run time.
//
// The rules are the website's (web/static/js/views/season.js). An
// episode's `request` is Sonarr's word for it (pending, processing,
// available) or "approval" (a kid asked, a grown-up hasn't answered).
import type { Episode } from "./types";

type Ep = Pick<Episode, "in_library" | "request">;

export type RequestAction =
  /** Nothing to offer or say: in a library, or requests aren't offered. */
  | { kind: "none" }
  /** Can be asked for. */
  | { kind: "request" }
  /** Asked for already: how far it is. */
  | { kind: "status"; icon: "clock" | "download" | "check"; label: string };

const WORDS: Record<string, { icon: "clock" | "download" | "check"; label: string }> = {
  pending: { icon: "clock", label: "Requested" },
  processing: { icon: "download", label: "Downloading" },
  available: { icon: "check", label: "Available" },
  approval: { icon: "clock", label: "Asked a grown-up" },
};

/** Whether an episode can be asked for: not here, and nothing of it is. */
export const askable = (e: Ep): boolean => !e.in_library && !e.request;

/** One episode's Request, or its status. requestable: the season page's
 * can_request and the profile may ask (canRequest). */
export function episodeAction(e: Ep, requestable: boolean): RequestAction {
  if (!requestable || e.in_library) return { kind: "none" };
  if (!e.request) return { kind: "request" };
  return { kind: "status", ...(WORDS[e.request] ?? WORDS.pending) };
}

/** The season's chip: Request while some episode can be asked for; else
 * how far the asked ones are (Downloading while any is, Asked a grown-up
 * when all wait for one, else Requested); nothing when every episode is
 * here or available. */
export function seasonAction(eps: Ep[], requestable: boolean): RequestAction {
  const missing = eps.filter((e) => !e.in_library);
  if (!requestable || missing.length === 0) return { kind: "none" };
  if (missing.some(askable)) return { kind: "request" };
  if (missing.every((e) => e.request === "available")) return { kind: "none" };
  if (missing.some((e) => e.request === "processing")) return { kind: "status", icon: "clock", label: "Downloading" };
  if (missing.every((e) => e.request === "approval")) return { kind: "status", icon: "clock", label: "Asked a grown-up" };
  return { kind: "status", icon: "clock", label: "Requested" };
}
