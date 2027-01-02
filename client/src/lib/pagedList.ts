// A collection's list, loaded page by page as its end nears (TileList), and
// read again in place when the library changed.
import { batch, signal } from "nsh";

export interface Page<T, At> {
  items: T[];
  total?: number;
  /** Where the next page starts; `undefined` at the end. */
  next?: At;
}

/** Reads pages by offset: the next one starts after this one, up to the total. */
export const byOffset =
  <T>(read: (offset: number, limit: number) => Promise<{ items: T[]; total: number }>) =>
  async (at: number | undefined, limit: number): Promise<Page<T, number>> => {
    const offset = at ?? 0;
    const { items, total } = await read(offset, limit);
    const end = offset + items.length;
    return { items, total, next: items.length > 0 && end < total ? end : undefined };
  };

export function createPagedList<T, At>(options: {
  /** How many items a page has. */
  size: number;
  /** The most one request may ask for; 100 by default. */
  most?: number;
  read: (at: At | undefined, limit: number) => Promise<Page<T, At>>;
  key: (item: T) => unknown;
  /** What a failed first page says. */
  failed: (error: unknown) => string;
}) {
  const items = signal<T[] | null>(null);
  const total = signal<number | undefined>(undefined);
  const failure = signal("");
  const next = signal<At | undefined>(undefined);
  const loadingMore = signal(false);
  const moreFailed = signal(false);
  // Only the latest load counts: a new query supersedes a page in flight.
  let generation = 0;
  /** What is shown is not this query's, or nothing is. */
  let starting = true;
  let refreshing = false;
  /** The list asks for its next page once: one asked for during another read comes after it. */
  let wanted = false;

  /** As many as `count`, in as many requests as that takes; `null` once superseded. */
  async function read(mine: number, count: number): Promise<Page<T, At> | null> {
    const all: Page<T, At> = { items: [] };
    for (;;) {
      const page = await options.read(all.next, Math.min(options.most ?? 100, count - all.items.length));
      if (mine !== generation) return null;
      all.items.push(...page.items);
      all.total = page.total;
      all.next = page.next;
      if (page.next === undefined || page.items.length === 0 || all.items.length >= count) return all;
    }
  }
  const show = (page: Page<T, At>, before: T[] = []) =>
    batch(() => {
      // A page is a little behind the one before it: what moved between them comes once.
      const seen = new Set(before.map(options.key));
      const fresh = page.items.filter((item) => !seen.has(options.key(item)) && seen.add(options.key(item)));
      items.set([...before, ...fresh]);
      total.set(page.total);
      next.set(page.next);
      failure.set("");
      moreFailed.set(false);
      loadingMore.set(false);
    });

  /** The first page of a query; what was shown stays until it is there. Writes nothing before it waits, so an effect may call it. */
  async function start(): Promise<void> {
    const mine = ++generation;
    starting = true;
    refreshing = wanted = false;
    try {
      const page = await options.read(undefined, options.size);
      if (mine !== generation) return;
      const asked = wanted;
      starting = wanted = false;
      show(page);
      if (asked) await more();
    } catch (error) {
      if (mine !== generation) return;
      loadingMore.set(false);
      failure.set(options.failed(error));
    }
  }

  async function more(): Promise<void> {
    if (starting || refreshing) {
      wanted = true;
      return loadingMore.set(true);
    }
    if (loadingMore() || next() === undefined) return;
    const mine = generation;
    loadingMore.set(true);
    try {
      const page = await options.read(next(), options.size);
      if (mine === generation) show(page, items() ?? []);
    } catch {
      // It waits for Retry at the end of the list; what is loaded stays.
      if (mine !== generation) return;
      loadingMore.set(false);
      moreFailed.set(true);
    }
  }

  /** As many as are loaded, in their place; what is shown stays until then, and when that fails. */
  async function again(): Promise<void> {
    if (starting) return start();
    const mine = ++generation;
    // The list asks for a page once per length: also one that failed, and one
    // past the end, which more items may have moved.
    if (loadingMore() || moreFailed() || next() === undefined) wanted = true;
    refreshing = true;
    const page = await read(mine, Math.max(options.size, items()?.length ?? 0)).catch(() => null);
    if (mine !== generation) return;
    const asked = wanted;
    refreshing = wanted = false;
    if (page) show(page);
    else loadingMore.set(false);
    if (asked) await more();
  }

  return {
    items,
    total,
    /** Why the query shows nothing; "" otherwise. */
    failure,
    hasMore: () => next() !== undefined,
    /** TileList's `moreStatus`. */
    moreStatus: (): "pending" | "error" | "idle" => (loadingMore() ? "pending" : moreFailed() ? "error" : "idle"),
    /** CollectionState's `status`. */
    status: (): "error" | "loading" | "empty" | "ready" => (failure() ? "error" : items() === null ? "loading" : items()!.length === 0 ? "empty" : "ready"),
    start,
    more,
    again,
    /** A query of other things: nothing of the last one stays. */
    clear: () => {
      items.set(null);
      failure.set("");
    },
  };
}
