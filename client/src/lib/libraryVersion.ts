// The library changed: photographs came, went or moved, so every count and
// wall read before is out of date. What changes it says so here (an upload,
// this app's own commands, the Server's work that the sidebar follows), and
// what shows it reads again.
import { cleanup, effect, signal, untracked } from "nsh";
import { PageActive } from "./pageActive";

/** Grows each time the library changed. */
export const libraryVersion = signal(0);

export const libraryChanged = (): void => libraryVersion.set(untracked(libraryVersion) + 1);

/**
 * Runs `listener` each time the library changed, for as long as the calling
 * component lives: at once on the page shown, and when it shows again on one
 * the Shell keeps hidden. What `listener` reads does not run it again.
 */
export function onLibraryChange(listener: () => void): void {
  const shown = PageActive();
  let seen = untracked(libraryVersion);
  effect(() => {
    const version = libraryVersion();
    if (!shown() || version === seen) return;
    // Reading again writes signals: after this reactive pass.
    let gone = false;
    cleanup(() => (gone = true));
    queueMicrotask(() => {
      if (gone) return;
      seen = version;
      untracked(listener);
    });
  });
}
