// Where the play is (position, length, how far it is buffered), kept
// outside React state: it changes twice a second, and only the parts that
// show it (the seek bar and the time) subscribe, so nothing else on the
// player screen redraws as the film plays, and nothing at all while the
// controls are hidden.
import { useSyncExternalStore } from "react";

export type ClockState = { position: number; duration: number; cached: number };

export type Clock = {
  get(): ClockState;
  set(next: Partial<ClockState>): void;
  subscribe(fn: () => void): () => void;
};

export function createClock(): Clock {
  let state: ClockState = { position: 0, duration: 0, cached: 0 };
  const listeners = new Set<() => void>();
  return {
    get: () => state,
    set(next) {
      state = { ...state, ...next };
      listeners.forEach((fn) => fn());
    },
    subscribe(fn) {
      listeners.add(fn);
      return () => listeners.delete(fn);
    },
  };
}

export function useClock(clock: Clock): ClockState {
  return useSyncExternalStore(clock.subscribe, clock.get, clock.get);
}
