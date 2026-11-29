// Signing a TV in with a code, as Jellyfin's Quick Connect: the rules both
// ends share (the TV that shows the code, the phone that enters it), kept
// free of React and Expo so Node's tests load them as they are
// (tests/quick-connect.test.cjs).
//
// The TV asks POST /api/v1/app/pair for a code (ABCD-2345, 5 minutes, one
// use) and a polling secret, shows the code and a QR code to the website's
// /link page with the code in it, and polls /api/v1/app/pair/poll. Someone
// signed in enters the code (the website's /link, or Profile → Sign in a TV
// in the phone app) and the TV's next poll gets its own device token.
import qrcodeGenerator from "qrcode-generator";

/** Shown and typed as ABCD-2345: 8 letters and digits, any case, with or
 * without the dash or spaces (the server reads them the same way). Anything
 * past the 8th character is dropped. */
export function formatCode(input: string): string {
  const c = input.toUpperCase().replace(/[^A-Z0-9]/g, "").slice(0, 8);
  return c.length > 4 ? `${c.slice(0, 4)}-${c.slice(4)}` : c;
}

/** A whole code, ready to send. */
export function codeComplete(input: string): boolean {
  return formatCode(input).length === 9;
}

/** The website page a phone's camera opens from the TV's QR code. The code
 * goes without its dash, so the address stays short (a smaller QR code
 * reads from further away); the page shows it with the dash again. */
export function linkUrl(server: string, code: string): string {
  return `${server.replace(/\/+$/, "")}/link?code=${code.replace(/-/g, "")}`;
}

/** The address as the TV shows it under the QR code, for typing by hand. */
export function shortHost(server: string): string {
  return server.replace(/^https?:\/\//, "").replace(/\/+$/, "");
}

/** The QR code's squares, row by row (true: dark), for drawing with plain
 * SVG rectangles: no native QR library, so this reaches installed apps as
 * an over-the-air update. Error correction M, the usual for a screen. */
export function qrMatrix(text: string): boolean[][] {
  const qr = qrcodeGenerator(0, "M");
  qr.addData(text);
  qr.make();
  const n = qr.getModuleCount();
  return Array.from({ length: n }, (_, r) => Array.from({ length: n }, (_, c) => qr.isDark(r, c)));
}

/** The QR code as one SVG path (a run of dark squares in a row is one
 * rectangle), with the 4-square quiet zone the standard asks for. */
export function qrPath(text: string): { size: number; d: string } {
  const m = qrMatrix(text);
  const quiet = 4;
  let d = "";
  m.forEach((row, y) => {
    let x = 0;
    while (x < row.length) {
      if (!row[x]) { x += 1; continue; }
      let end = x;
      while (end < row.length && row[end]) end += 1;
      d += `M${x + quiet} ${y + quiet}h${end - x}v1h${x - end}z`;
      x = end;
    }
  });
  return { size: m.length + quiet * 2, d };
}

// ---------------------------------------------------------------------------
// Accounts this TV has been signed in to, shown as tiles on its sign-in
// screen, as Jellyfin's TV app does. Only who they are is kept (the
// username and the account's own profile's name, avatar and colour); never
// a password or a token, so a tile still asks for the password, or the
// code, every time: signing out stays signing out.

export type KnownAccount = {
  server: string;
  username: string;
  name: string;
  avatar: string;
  colour: string;
};

/** At most this many tiles: a household's TV, not a directory. */
export const MAX_ACCOUNTS = 8;

/** The account just signed in goes first; the same account (server and
 * username) is never listed twice. */
export function rememberAccount(list: KnownAccount[], a: KnownAccount): KnownAccount[] {
  const same = (x: KnownAccount) => x.server === a.server && x.username.toLowerCase() === a.username.toLowerCase();
  return [a, ...list.filter((x) => !same(x))].slice(0, MAX_ACCOUNTS);
}

export function forgetAccount(list: KnownAccount[], a: KnownAccount): KnownAccount[] {
  return list.filter((x) => !(x.server === a.server && x.username.toLowerCase() === a.username.toLowerCase()));
}

/** Reads the kept list, dropping anything that isn't one (an older or
 * damaged value): a bad entry must never stop the sign-in screen. */
export function parseAccounts(raw: string | null): KnownAccount[] {
  if (!raw) return [];
  try {
    const v = JSON.parse(raw);
    if (!Array.isArray(v)) return [];
    return v.filter((x) => x && typeof x.server === "string" && typeof x.username === "string" && x.username)
      .map((x) => ({ server: x.server, username: x.username, name: String(x.name || x.username),
        avatar: typeof x.avatar === "string" ? x.avatar : "", colour: typeof x.colour === "string" ? x.colour : "" }))
      .slice(0, MAX_ACCOUNTS);
  } catch {
    return [];
  }
}
