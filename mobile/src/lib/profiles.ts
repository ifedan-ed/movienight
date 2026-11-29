// "Who's watching?" in the app: when the picker shows, and switching.
//
// The profile in use is kept by the server with this device's sign-in
// (POST /api/v1/profiles/{id}/select puts the device token on it), so the
// app sends nothing extra with each request and trusts nothing here: this
// only decides when to ask.
//
// When: once per start of the app, and after every sign-in, on an account
// with more than one profile, as the website shows it once per visit and as
// TV apps do. Profile → Switch profile opens it at any time. With no answer
// from the server (offline) the app goes on as the profile it was on.
import { useSyncExternalStore } from "react";

import { api, ApiError } from "./api";
import { flush, waiting } from "./outbox";
import type { Profile, ProfileSelectOut, ProfilesOut } from "./types";

export type { Profile, ProfilesOut };

// The picker's state for this run of the app: "checking" until the
// server's answer (or no answer) is in, "pick" while it shows, "done" after.
// closable: opened from Profile (Back returns); after sign-in it must be
// answered.
type Gate = { state: "checking" | "pick" | "done"; closable: boolean };

let gate: Gate = { state: "checking", closable: false };
const listeners = new Set<() => void>();

function set(next: Gate) {
  gate = next;
  listeners.forEach((fn) => fn());
}

export function useProfileGate(): Gate {
  return useSyncExternalStore((fn) => { listeners.add(fn); return () => listeners.delete(fn); }, () => gate);
}

/** How long the start waits for the profiles before going on without the
 * picker: the picker must not hold the app up on a slow connection. */
const CHECK_TIMEOUT_MS = 4000;

/** Signed in (the app opened, or someone just signed in): ask the server
 * once whether the account has more than one profile. */
export async function checkProfiles(): Promise<void> {
  if (gate.state !== "checking") return;
  try {
    const p = await api.get<ProfilesOut>("/api/v1/profiles", CHECK_TIMEOUT_MS);
    set({ state: p.items.length > 1 ? "pick" : "done", closable: false });
  } catch {
    set({ state: "done", closable: false });
  }
}

/** Signed out: the next sign-in asks again. */
export function resetProfileGate() {
  set({ state: "checking", closable: false });
}

/** Profile → Switch profile. */
export function openPicker() {
  set({ state: "pick", closable: true });
}

/** The picker closed without a switch (Back, from Profile only). */
export function closePicker() {
  set({ state: "done", closable: false });
}

/** Why a switch can't happen yet: changes made on this device as the
 * profile in use haven't reached the server. Sent after the switch they
 * would land on the new profile (the server reads the profile from the
 * sign-in, not from the change), so they go first, and a switch waits while
 * any are left (offline). */
export class WaitingChanges extends Error {}

/** Puts this device on p (pin: "" when it has none). Throws the server's
 * words for a wrong PIN or too many tries (ApiError), or WaitingChanges.
 * onSwitched empties what the app kept of the profile before: every screen,
 * cached answer and title state belonged to it. */
export async function selectProfile(p: Profile, pin: string, onSwitched: () => void): Promise<void> {
  if (!p.active) {
    await flush();
    const n = await waiting();
    if (n) {
      throw new WaitingChanges(`${n} ${n === 1 ? "change hasn't" : "changes haven't"} reached Movie Night yet. Try again when this device is online.`);
    }
  }
  await api.post<ProfileSelectOut>(`/api/v1/profiles/${p.id}/select`, { pin });
  if (!p.active) onSwitched();
  set({ state: "done", closable: false });
}

/** A wrong PIN reads as the server says it ("Wrong PIN", or wait 15 minutes
 * after five); anything else as it came. */
export function pinError(e: unknown): string {
  if (e instanceof ApiError || e instanceof Error) return e.message;
  return "Something went wrong";
}
