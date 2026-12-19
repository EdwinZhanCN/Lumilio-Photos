// The app's keyboard shortcuts in one registry (plan Phase 1 step 8): each is
// bound through nsh's keymap while the component that registers it lives and
// its page is shown (the Shell keeps recent pages mounted, hidden:
// PageActive), and the list feeds the command palette and shortcut hints.
import { cleanup, effect, keymap, signal, untracked } from "nsh";
import { PageActive } from "./pageActive";

export interface Shortcut {
  id: string;
  /** nsh keystrokes: "mod+k", "shift+?", "escape". */
  keys: string;
  label: () => string;
  run: () => void;
  /** "notEditing": never while a text input has the focus. */
  when?: "always" | "notEditing";
}

const active = signal<{ shown: () => boolean; list: Shortcut[] }[]>([]);

/**
 * Binds `list` while the calling component lives and its page is shown, and
 * unbinds it while the page is hidden and when the component goes away.
 */
export function registerShortcuts(list: Shortcut[]) {
  const entry = { shown: PageActive(), list };
  effect(() => {
    if (!entry.shown()) return;
    const unbind = list.map((shortcut) =>
      keymap.bind(shortcut.keys, () => shortcut.run(), shortcut.when ? { when: shortcut.when } : undefined),
    );
    return () => unbind.forEach((off) => off());
  });
  // Registration belongs to this mount and must not subscribe it to other panels.
  untracked(() => active.update((current) => [...current, entry]));
  cleanup(() => untracked(() => active.update((current) => current.filter((other) => other !== entry))));
}

/** What is bound now, newest last (for the palette and help). */
export const shortcuts = () => active().flatMap((entry) => (entry.shown() ? entry.list : []));

/** A keystroke as the platform writes it: "⌘K" on Apple, "Ctrl+K" elsewhere. */
export const keyLabel = (keys: string) => keymap.label(keys);
