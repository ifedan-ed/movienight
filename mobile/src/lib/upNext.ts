// What an Up next card on Home offers, from the card the server sent
// (GET /api/v1/home, UpNextItem) and, after a tap on Request, the state the
// request came back with. Kept apart from the card so the rules can be
// tested without React Native (tests/up-next.test.cjs); it imports nothing
// at run time.
//
// The rules are the website's (web/static/js/ui.js landscapeCard and
// actions.js primaryButton with compact and seasons): a next episode nobody
// has yet gets no play button but Request for its season, or how far Sonarr
// is with that season. A card's state is its season's, never the show's:
// the show being in a library (other seasons of it) is no Play here.
import type { Profile, TitleState, UpNextItem } from "./types";

type Request = TitleState["request"];
type Progress = TitleState["progress"];

export type UpNextAction =
  /** In a library: the card plays (opens the episode). */
  | { kind: "play" }
  /** Nobody has it and this profile may ask: Request asks for `season`. */
  | { kind: "request"; season: number }
  /** Requested, downloading, available, waiting for a grown-up, or a
   * kid's profile that cannot request: a label and no action. `percent`
   * fills the label's background while downloading; `spoken`, when set, is
   * the label in full for a screen reader. */
  | { kind: "status"; icon: "clock" | "download" | "check" | "info"; label: string; spoken?: string; percent?: number };

/** How long until `iso`, in the words the title page uses. `now` is for
 * tests. */
export function until(iso?: string | null, now = Date.now()): string {
  if (!iso) return "";
  const s = (new Date(iso).getTime() - now) / 1000;
  if (s <= 60) return "almost done";
  if (s < 3600) return `${Math.round(s / 60)} min left`;
  if (s < 86400) return `${Math.round(s / 3600)} h left`;
  return `${Math.round(s / 86400)} d left`;
}

/** A kid's profile asks only when its requests wait for a parent (the
 * website's canRequest). No profile loaded yet: the server decides. */
export function canRequest(profile?: Pick<Profile, "kid" | "requests"> | null): boolean {
  return !profile || !profile.kid || profile.requests === "approval";
}

/** Whether the card is one waiting for its episode (no Play). Only a show's
 * card with a season can be asked for; anything else keeps its play button,
 * as on the website. */
export function isWaiting(e: Pick<UpNextItem, "playable" | "key" | "season">): boolean {
  return e.playable === false && !!e.key && e.season != null;
}

/**
 * The card's action.
 * live: the request's state after a tap on Request on this card (the
 *   server's answer), which stands until Home sends the card again.
 * now: for tests (the download's time left).
 */
export function upNextAction(
  e: Pick<UpNextItem, "playable" | "key" | "season" | "request" | "download">,
  opts: { live?: { request?: Request; progress?: Progress } | null; profile?: Pick<Profile, "kid" | "requests"> | null; now?: number } = {},
): UpNextAction {
  if (!isWaiting(e)) return { kind: "play" };
  const request: Request = opts.live ? opts.live.request : e.request;
  const progress: Progress | undefined = opts.live ? opts.live.progress : e.download;
  if (request === "processing" || request === "partial") {
    // Sonarr has a download under way only once it found a release; until
    // then the season is just requested.
    if (!progress) return { kind: "status", icon: "clock", label: "Requested" };
    // The card's button has room for about twenty characters on a phone
    // beside the episode's name: the icon and the filling bar say
    // "downloading", so the words are the numbers, "62% · 25 min" (the
    // screen reader gets the whole sentence).
    const left = until(progress.eta, opts.now);
    const tail = left ? " · " + left : "";
    const short = left ? " · " + left.replace(/ left$/, "") : "";
    return { kind: "status", icon: "download", label: `${progress.percent}%${short}`, spoken: `Downloading ${progress.percent}%${tail}`, percent: progress.percent };
  }
  if (request === "pending") return { kind: "status", icon: "clock", label: "Requested" };
  // Sonarr has the files; the library shows them by its next scan.
  if (request === "available") return { kind: "status", icon: "check", label: "Available" };
  if (request === "approval") return { kind: "status", icon: "clock", label: "Asked a grown-up" };
  if (request === "dry_run") return { kind: "status", icon: "info", label: "Test mode: request not sent" };
  if (!canRequest(opts.profile)) return { kind: "status", icon: "info", label: "Not in the library" };
  return { kind: "request", season: e.season! };
}
