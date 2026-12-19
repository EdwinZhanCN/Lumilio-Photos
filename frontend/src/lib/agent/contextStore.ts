// web/'s useContextStore: the shared bus a page uses to tell the Agent what
// the person is looking at. A contributor owns one stable chip. Its label
// follows the locale and its asset ids follow the mounted page. Excluding a
// chip drops it for one send and never edits the selection.
import { batch, cleanup, computed, effect, signal, untracked } from "nsh";

export interface ContextContribution {
  id: string;
  type: "selection" | "viewing";
  assetIds: string[];
  label: string;
}

type Contribution = Omit<ContextContribution, "id">;

const contributions = signal(new Map<string, ContextContribution>());
const excluded = signal(new Set<string>());

const same = (a: ContextContribution, b: ContextContribution) =>
  a.type === b.type && a.label === b.label && a.assetIds.length === b.assetIds.length && a.assetIds.every((id, i) => id === b.assetIds[i]);

export function register(item: ContextContribution) {
  const current = untracked(contributions);
  const prior = current.get(item.id);
  if (prior && same(prior, item)) return;
  contributions.set(new Map(current).set(item.id, { ...item, assetIds: [...item.assetIds] }));
}

export function include(id: string) {
  const next = new Set(untracked(excluded));
  if (next.delete(id)) excluded.set(next);
}

export function unregister(id: string) {
  const current = untracked(contributions);
  if (current.has(id)) {
    const next = new Map(current);
    next.delete(id);
    contributions.set(next);
  }
  include(id);
}

export function exclude(id: string) {
  excluded.set(new Set(untracked(excluded)).add(id));
}

/** The chips both composers show: what the next send carries. */
export const activeContext = computed(() =>
  [...contributions().values()].filter((item) => item.assetIds.length && !excluded().has(item.id)),
);

export function snapshotForSend() {
  return untracked(activeContext).map(({ type, label, assetIds }) => ({ type, label, asset_ids: [...assetIds] }));
}

export function clearExclusions() {
  if (untracked(excluded).size) excluded.set(new Set());
}

export function resetSession() {
  batch(() => {
    contributions.set(new Map());
    clearExclusions();
  });
}

/**
 * One change of a contributor (web/'s contributor effect and its cleanup):
 * nothing to offer removes the chip; a changed contribution (another
 * selection, the next photo) replaces the old one and is offered again even
 * if the person dropped the old one; the same contribution keeps its chip.
 */
export function offer(id: string, item: Contribution | null) {
  batch(() => {
    if (!item?.assetIds.length) {
      unregister(id);
      return;
    }
    const next = { id, ...item };
    const prior = untracked(contributions).get(id);
    if (prior && !same(prior, next)) unregister(id);
    register(next);
  });
}

/**
 * Keeps `id`'s chip in step with `read` while the calling component lives,
 * and removes it when the component goes. Call from a component body. The
 * writes step outside the effect (ARCHITECTURE.md: an effect writes no
 * signal it tracks), so the effect follows only what `read` reads.
 */
export function contribute(id: string, read: () => Contribution | null) {
  effect(() => {
    const item = read();
    untracked(() => offer(id, item));
  });
  cleanup(() => untracked(() => unregister(id)));
}
