// mpv's track-list and chapter-list arrive as JSON text (the native side
// observes them as strings). Kept free of React Native so the app's unit
// tests can load it.
import type { MpvChapter, MpvTrack } from "./types";

function parseArray(json: string): Record<string, unknown>[] {
  try {
    const v = JSON.parse(json);
    return Array.isArray(v) ? v : [];
  } catch {
    return [];
  }
}

const str = (v: unknown) => (typeof v === "string" && v ? v : undefined);

export function parseTracks(json: string): MpvTrack[] {
  return parseArray(json)
    .filter((t) => t.type === "video" || t.type === "audio" || t.type === "sub")
    .map((t) => ({
      id: Number(t.id),
      type: t.type as MpvTrack["type"],
      title: str(t.title),
      lang: str(t.lang),
      codec: str(t.codec),
      ffIndex: typeof t["ff-index"] === "number" ? (t["ff-index"] as number) : undefined,
      external: !!t.external,
      externalFilename: str(t["external-filename"]),
      selected: !!t.selected,
      default: !!t.default,
      forced: !!t.forced,
    }));
}

export function parseChapters(json: string): MpvChapter[] {
  return parseArray(json).map((c, i) => ({ title: str(c.title) ?? `Chapter ${i + 1}`, time: Number(c.time) || 0 }));
}

/** mpv's number format for a property: plain decimals, never exponents. */
export function num(v: number): string {
  return Number.isFinite(v) ? String(Math.round(v * 1e6) / 1e6) : "0";
}
