// The player's remembered choices, as the website keeps them: a subtitle
// delay per title (a file's subtitles are usually off by the same amount
// every time) and one subtitle size. Cleared with everything else of the
// person at sign-out.
import AsyncStorage from "@react-native-async-storage/async-storage";

const PREFIX = "mn:player:";
const delayKey = (media: string, tmdbId: number) => `${PREFIX}subdelay:${media}:${tmdbId}`;
const SIZE_KEY = `${PREFIX}subsize`;

async function read(key: string): Promise<number | null> {
  try {
    const v = await AsyncStorage.getItem(key);
    const n = v == null ? NaN : Number(v);
    return Number.isFinite(n) ? n : null;
  } catch {
    return null;
  }
}

export async function loadPlayerPrefs(media: string, tmdbId: number): Promise<{ delay: number; size: number }> {
  const [delay, size] = await Promise.all([read(delayKey(media, tmdbId)), read(SIZE_KEY)]);
  return { delay: delay ?? 0, size: size ?? 1 };
}

export function saveDelay(media: string, tmdbId: number, delay: number) {
  const key = delayKey(media, tmdbId);
  (delay ? AsyncStorage.setItem(key, String(delay)) : AsyncStorage.removeItem(key)).catch(() => {});
}

export function saveSize(size: number) {
  AsyncStorage.setItem(SIZE_KEY, String(size)).catch(() => {});
}

export async function clearPlayerPrefs() {
  try {
    const keys = (await AsyncStorage.getAllKeys()).filter((k) => k.startsWith(PREFIX));
    if (keys.length) await AsyncStorage.multiRemove(keys);
  } catch { /* nothing kept */ }
}
