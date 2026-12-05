/**
 * Decoded thumbnail images, shared by the map renderer and the panel. Loading
 * is lazy and capped: the least recently used image is dropped past `LIMIT`,
 * so panning over a large collection holds a bounded number of pictures.
 */
const LIMIT = 256;

interface Entry {
  image: HTMLImageElement;
  ready: boolean;
  failed: boolean;
  listeners: Set<() => void>;
}

const entries = new Map<string, Entry>();

/**
 * The decoded image for `url`, or `null` while it loads. `onReady` is called
 * once when it becomes available, so the caller redraws then and not before.
 */
export function imageFor(url: string, onReady?: () => void): HTMLImageElement | null {
  const known = entries.get(url);
  if (known) {
    // Refresh recency.
    entries.delete(url);
    entries.set(url, known);
    if (known.ready) return known.image;
    if (!known.failed && onReady) known.listeners.add(onReady);
    return null;
  }
  if (typeof Image === "undefined") return null;
  const image = new Image();
  image.decoding = "async";
  const entry: Entry = { image, ready: false, failed: false, listeners: new Set() };
  if (onReady) entry.listeners.add(onReady);
  image.onload = () => {
    entry.ready = true;
    const listeners = [...entry.listeners];
    entry.listeners.clear();
    for (const listener of listeners) listener();
  };
  image.onerror = () => {
    entry.failed = true;
    entry.listeners.clear();
  };
  image.src = url;
  entries.set(url, entry);
  while (entries.size > LIMIT) {
    const oldest = entries.keys().next().value;
    if (oldest === undefined) break;
    entries.delete(oldest);
  }
  return null;
}

/** Test seam: forget every cached image. */
export function clearImageCache(): void {
  entries.clear();
}
