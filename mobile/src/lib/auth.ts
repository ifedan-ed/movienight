// Signing in, three ways to the same device token (mn_app_...):
//  - the browser: Movie Night's own page (/app/connect, behind your sign-in)
//    opens in a secure browser sheet; you confirm, the page hands back a
//    one-time code, and the app swaps it for its own device token, proving
//    with a PKCE verifier that it is the app that asked;
//  - a username and password typed in the app (POST /api/v1/auth/password),
//    where the install has PASSWORD_SIGNIN on (GET /api/v1/auth/methods says);
//  - on a TV, a code someone signed in enters elsewhere (startTVCode,
//    pollTVCode; lib/quickConnect has the rest), as Jellyfin's Quick Connect.
import * as Crypto from "expo-crypto";
import Constants from "expo-constants";
import * as Linking from "expo-linking";
import * as WebBrowser from "expo-web-browser";
import { Platform } from "react-native";

import { ApiError } from "./api";
import { load, save } from "./storage";
import type { AppPairPollOut, AppTokenOut, PairStartOut, PasswordSignInIn, SignInMethodsOut } from "./types";

export type SignedIn = { token: string; user: string; deviceId: number | null };

const NO_CONNECTION = "No connection — check your network and the address";

function signedIn(data: AppTokenOut): SignedIn {
  return { token: data.token, user: data.user, deviceId: typeof data.device_id === "number" ? data.device_id : null };
}

function base64url(bytes: Uint8Array): string {
  let s = "";
  bytes.forEach((b) => { s += String.fromCharCode(b); });
  return btoa(s).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

function b64ToUrl(b64: string): string {
  return b64.replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

export function normalizeServer(input: string): string {
  let s = input.trim();
  if (!s) return "";
  if (!/^https?:\/\//i.test(s)) s = `https://${s}`;
  return s.replace(/\/+$/, "");
}

function deviceName(): string {
  const name = Constants.deviceName || "";
  const os = Platform.isTV ? "Android TV" : Platform.OS === "ios" ? "iPhone" : Platform.OS === "android" ? "Android" : "Browser";
  return (name ? `${name} (Movie Night app)` : `Movie Night app on ${os}`).slice(0, 100);
}

/** How this server lets people sign in, or null when it can't be told (no
 * answer, not a Movie Night, or one from before the password sign-in): the
 * screen then offers the browser sign-in only, which every version has. */
export async function signInMethods(server: string, signal: AbortSignal): Promise<SignInMethodsOut | null> {
  try {
    const res = await fetch(`${server}/api/v1/auth/methods`, { signal, headers: { Accept: "application/json" } });
    if (!res.ok) return null;
    const data = await res.json();
    return typeof data?.password === "boolean" ? (data as SignInMethodsOut) : null;
  } catch {
    return null;
  }
}

/** Where this phone keeps a server's known-device card: one per server
 * (a card only means something to the server that signed it), named in
 * the characters the keychain allows. */
function cardKey(server: string): string {
  return `known_device.${server.replace(/^https?:\/\//i, "").replace(/[^A-Za-z0-9._-]/g, "_")}`;
}

/** The username and password sign-in. Wrong pair, "Too many tries. Wait N
 * minutes." once the account's wrong passwords earn a wait, password
 * sign-in turned off: each is the server's own sentence, thrown as an
 * ApiError.
 *
 * The phone sends the known-device card its last password sign-in to this
 * server returned, and keeps the new one: with it, the owner's wrong
 * passwords on this phone count apart from a stranger's, so someone
 * guessing elsewhere can never shut this phone out. The card is kept
 * through sign-out (it signs nobody in); losing it only means the next
 * sign-in counts as from a new device. */
export async function signInWithPassword(server: string, username: string, password: string): Promise<SignedIn> {
  const card = (await load(cardKey(server)).catch(() => null)) || undefined;
  const body: PasswordSignInIn = { username, password, device: deviceName(), known_device: card };
  let res: Response;
  try {
    res = await fetch(`${server}/api/v1/auth/password`, {
      method: "POST",
      headers: { "Content-Type": "application/json", "X-Requested-With": "movienight" },
      body: JSON.stringify(body),
    });
  } catch {
    throw new ApiError(0, NO_CONNECTION);
  }
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new ApiError(res.status, (data && data.detail && String(data.detail)) || `Sign-in failed (${res.status})`);
  const out = data as AppTokenOut;
  if (out.known_device) await save(cardKey(server), out.known_device).catch(() => {});
  return signedIn(out);
}

export async function signIn(server: string): Promise<SignedIn | null> {
  const verifier = base64url(Crypto.getRandomBytes(48));
  const challenge = b64ToUrl(await Crypto.digestStringAsync(Crypto.CryptoDigestAlgorithm.SHA256, verifier, {
    encoding: Crypto.CryptoEncoding.BASE64,
  }));
  const redirect = Linking.createURL("auth");
  const url = `${server}/app/connect?challenge=${encodeURIComponent(challenge)}&redirect=${encodeURIComponent(redirect)}&device=${encodeURIComponent(deviceName())}`;
  // A sheet of its own on iOS, sharing no cookies with Safari, as other
  // apps do: with the shared session, signing out of the app left the SSO provider
  // signed in there, and the next Sign in went straight back into the last
  // account (2026-10-08).
  const result = await WebBrowser.openAuthSessionAsync(url, redirect, { preferEphemeralSession: true });
  if (result.type !== "success") return null;
  const parsed = Linking.parse(result.url);
  const code = parsed.queryParams?.code;
  if (typeof code !== "string" || !code) {
    if (parsed.queryParams?.error === "cancelled") return null;
    throw new ApiError(400, "Sign-in didn't finish; try again");
  }
  const res = await fetch(`${server}/api/v1/app/token`, {
    method: "POST",
    headers: { "Content-Type": "application/json", "X-Requested-With": "movienight" },
    body: JSON.stringify({ code, verifier }),
  });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new ApiError(res.status, data.detail || "Sign-in failed");
  return signedIn(data as AppTokenOut);
}

/** POSTs to a sign-in route before there is a token: the server's own
 * sentence on failure, as an ApiError with its status. */
async function postOpen<T>(server: string, path: string, body: unknown, signal?: AbortSignal): Promise<T> {
  let res: Response;
  try {
    res = await fetch(`${server}${path}`, {
      method: "POST", signal,
      headers: { "Content-Type": "application/json", "X-Requested-With": "movienight" },
      body: JSON.stringify(body),
    });
  } catch {
    throw new ApiError(0, NO_CONNECTION);
  }
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new ApiError(res.status, (data && data.detail && String(data.detail)) || `Sign-in failed (${res.status})`);
  return data as T;
}

/** A TV asks for a code to show (5 minutes, one use) and the secret it
 * polls with. */
export function startTVCode(server: string, signal?: AbortSignal): Promise<PairStartOut> {
  return postOpen<PairStartOut>(server, "/api/v1/app/pair", { device: deviceName() }, signal);
}

/** null while nobody has entered the code yet; the sign-in once someone
 * has. A code that ran out or was used throws an ApiError with status 410:
 * the TV then asks for a new one. */
export async function pollTVCode(server: string, poll: string, signal?: AbortSignal): Promise<SignedIn | null> {
  const got = await postOpen<AppPairPollOut>(server, "/api/v1/app/pair/poll", { poll }, signal);
  if (got.status !== "ok" || !got.token) return null;
  return { token: got.token, user: got.user || "", deviceId: typeof got.device_id === "number" ? got.device_id : null };
}
