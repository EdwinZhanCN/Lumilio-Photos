// What the desktop app has around its window while someone is signed in: the
// macOS application menu, upload progress on the Dock or the taskbar, and a
// notification when an upload ends while the user is in another app. Photos
// the system opens the app with go to the Upload dialog.
import { cleanup, computed, effect, Notifications, platform, untracked } from "nsh";
import { t } from "nsh/i18n";
import { Application, focusedWindow, Menu, Window } from "nsh/desktop";
import { modalOpen } from "lumilio-ui/overlays";
import { finishedNotice, isActivePhase, offerUpload, onJobFinished, overallProgress, uploadDialogOpen, uploadJobs } from "../../src/features/upload";
import { REPOSITORY } from "../../src/features/settings";
import { canSeeSubjects } from "../../src/features/subjects";
import { shortcuts } from "../../src/lib/shortcuts";
import { toast } from "../../src/lib/toast";
import { openExternal } from "../../src/platform/download";
import { openedFiles } from "../../src/platform/files";
import { navTargets, type NavKey } from "./navigation";
import { labels } from "./SideBar";

type Navigate = (path: string) => void;

/** Where the Go menu leads, in the sidebar's order; the first nine have ⌘1 to ⌘9. */
const PLACES: NavKey[] = ["assets", "events", "people", "subjects", "places", "map", "albums", "folders", "tags", "favourites", "pinboard", "music", "utilities", "trash"];

/** Call from the Shell's body: everything here ends when the user signs out. */
export function attachDesktop(navigate: Navigate): void {
  if (platform.os === "macos") applicationMenu(navigate);
  uploadProgress();
  uploadNotifications();
  // Dropped on the app's icon, or Open With. Those that come before someone
  // signs in wait for this listener.
  cleanup(
    Application.on("openFiles", ({ paths }) => {
      Window.get("main")?.focus();
      void offerUpload(openedFiles(paths));
      // nsh keeps the last 64 of those that come at once and drops the others.
      if (paths.length >= 64) toast(t("desktop.opened.title"), { tone: "danger", description: t("desktop.opened.description") });
    }),
  );
}

/** nsh adds the Edit and Window menus, and its own menu while nobody is signed in. */
function applicationMenu(navigate: Navigate): void {
  // Out of a command's window the user may have hidden.
  const shown = (run: () => void) => () => {
    Window.get("main")?.focus();
    run();
  };
  effect(() => {
    const names = labels();
    // Under a dialog the page waits, as it does for the pointer.
    const disabled = modalOpen();
    const places = PLACES.filter((key) => key !== "subjects" || canSeeSubjects());
    Menu.setApplicationMenu([
      {
        label: t("app.name"),
        submenu: [
          { role: "about" },
          { type: "separator" },
          { label: t("desktop.menu.settings"), shortcut: "mod+,", disabled, onSelect: shown(() => navigate(navTargets.settings.to)) },
          { type: "separator" },
          { role: "hide" },
          { role: "hideOthers" },
          { role: "showAll" },
          { type: "separator" },
          { role: "quit" },
        ],
      },
      { label: t("desktop.menu.file"), submenu: [{ label: t("desktop.menu.upload"), shortcut: "mod+u", disabled, onSelect: shown(() => uploadDialogOpen.set(true)) }] },
      {
        label: t("desktop.menu.go"),
        submenu: [
          // The commands the page shown binds to keys of their own.
          ...shortcuts()
            .filter((shortcut) => shortcut.keys.startsWith("mod+"))
            .map((shortcut) => ({ label: shortcut.label(), shortcut: shortcut.keys, disabled, onSelect: shown(shortcut.run) })),
          { type: "separator" },
          ...places.map((key, index) => ({ label: names[key], shortcut: index < 9 ? `mod+${index + 1}` : undefined, disabled, onSelect: shown(() => navigate(navTargets[key].to)) })),
        ],
      },
      { label: t("desktop.menu.help"), submenu: [{ label: t("desktop.menu.projectPage"), onSelect: () => void openExternal(REPOSITORY) }] },
    ]);
  });
  cleanup(() => Menu.setApplicationMenu(null));
}

function uploadProgress(): void {
  effect(() => {
    const progress = overallProgress(uploadJobs());
    Window.get("main")?.set({ progress: progress && { value: progress.value, state: progress.paused ? "paused" : "normal" } });
  });
  cleanup(() => Window.get("main")?.set({ progress: null }));
}

function uploadNotifications(): void {
  // Asked when there is something to be told of: the first upload.
  let asked = false;
  effect(() => {
    if (asked || !uploadJobs().some((job) => isActivePhase(job.phase))) return;
    asked = true;
    void Notifications.requestPermission().catch(() => null);
  });
  cleanup(
    onJobFinished((job) => {
      const notice = untracked(focusedWindow) ? null : finishedNotice(job);
      if (notice) void Notifications.show({ id: job.id, ...notice }).catch(() => false);
    }),
  );
  // Seen in the app, or the user has signed out.
  const clear = () => void Notifications.closeAll().catch(() => null);
  const inFront = computed(() => focusedWindow() !== null);
  effect(() => {
    if (inFront()) clear();
  });
  cleanup(clear);
}
