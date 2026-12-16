// The app's keyboard shortcuts in one registry (plan Phase 1 step 8): each is
// bound through nsh's keymap while the component that registers it lives,
// and the list feeds the command palette and shortcut hints.
import { cleanup, keymap, signal } from "nsh";

export interface Shortcut {
  id: string;
  /** nsh keystrokes: "mod+k", "shift+?", "escape". */
  keys: string;
  label: () => string;
  run: () => void;
  /** "notEditing": never while a text input has the focus. */
  when?: "always" | "notEditing";
}

const active = signal<Shortcut[]>([]);

/**
 * Binds `list` until the calling component goes away. nsh already removes a
 * binding made during render with its component; the explicit unbind covers
 * a call from an effect.
 */
export function registerShortcuts(list: Shortcut[]) {
  const unbind = list.map((shortcut) =>
    keymap.bind(shortcut.keys, () => shortcut.run(), shortcut.when ? { when: shortcut.when } : undefined),
  );
  active.set([...active(), ...list]);
  cleanup(() => {
    unbind.forEach((off) => off());
    active.set(active().filter((shortcut) => !list.includes(shortcut)));
  });
}

/** What is bound now, newest last (for the palette and help). */
export const shortcuts = () => active();

/** A keystroke as the platform writes it: "⌘K" on Apple, "Ctrl+K" elsewhere. */
export const keyLabel = (keys: string) => keymap.label(keys);
