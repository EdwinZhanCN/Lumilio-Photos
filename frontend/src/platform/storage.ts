// Preferences kept on the device (theme, locale, layout), as JSON in nsh's
// Storage: localStorage on the web, the app's store natively.
import { Storage } from "nsh";

export async function readPreference<T>(key: string, fallback: T): Promise<T> {
  const raw = await Storage.getItem(`pref:${key}`);
  if (raw === null) return fallback;
  try {
    return JSON.parse(raw) as T;
  } catch {
    return fallback;
  }
}

export function writePreference(key: string, value: unknown): Promise<void> {
  return Storage.setItem(`pref:${key}`, JSON.stringify(value));
}
