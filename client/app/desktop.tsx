// The desktop app around the app: one window, and one way out that stops this
// computer's Server first. Closing the window hides it on macOS, where the Dock
// brings it back, and elsewhere while others use the Server, which a tray icon
// then shows; otherwise it quits.
import { cleanup, effect, Notifications, platform, signal, untracked } from "nsh";
import type { JSX } from "nsh/jsx-runtime";
import { t } from "nsh/i18n";
import { AlertDialog } from "nsh/base";
import { Application, Tray, Window } from "nsh/desktop";
import trayIcon from "../assets/desktop/tray.svg";
import { changeable, changeLocalServer, connection, ConnectionGate, localServer, readLocalServer, trouble } from "../src/features/connection";
import { repeat } from "../src/lib/repeat";
import { transferring } from "../src/lib/transfers";
import { beforeLeaving, quitApp, restartApp } from "../src/platform/desktop";
import { openExternal } from "../src/platform/download";
import { readPreference, writePreference } from "../src/platform/storage";

/** The address in the local network changes with the network. */
const LOOK_AGAIN_MS = 30_000;

const show = () => Window.get("main")?.focus();

/** Says once, on this computer, that a closed window leaves the app in the tray. */
async function sayStillShared(): Promise<void> {
  if (await readPreference("toldOfTray", false)) return;
  const shown = await Notifications.show({ id: "tray", title: t("desktop.stillShared.title"), body: t("desktop.stillShared.body") }).catch(() => false);
  if (shown) await writePreference("toldOfTray", true);
}

/** Ends the app, after a question while it sends or saves files: nothing goes on with them later. */
let asking = false;
async function quit(): Promise<void> {
  if (asking) return;
  if (untracked(transferring)) {
    asking = true;
    show();
    const { action } = await AlertDialog.show({
      title: t("desktop.quit.title"),
      description: t("desktop.quit.description"),
      actions: [
        { id: "cancel", role: "cancel", label: t("common.cancel") },
        { id: "quit", role: "destructive", label: t("desktop.quit.confirm") },
      ],
    }).finally(() => (asking = false));
    if (action !== "quit") return Application.cancelQuitRequest();
  }
  // Its Server takes a moment to end.
  Window.get("main")?.hide();
  await quitApp();
}

export function DesktopApp(props: { app: (props: { signedOutFooter: () => JSX.Element }) => JSX.Element }) {
  // The Quit item, the quit key, and logging out or shutting down, which
  // wait for the answer.
  Application.setQuitRequestOptions({ system: true });
  // Toasts come with it, which the first screen does without.
  beforeLeaving(async () => (await import("../src/lib/download")).endDownloads());
  Application.on("quitRequest", () => void quit());
  Application.on("reopen", show);
  // Listened to from the start: a press can open the app.
  Notifications.on("press", show);
  // A Server others use has an icon in the tray (on macOS, the menu bar) that
  // says so; without one, the Dock or the taskbar does all it would (DESIGN 5).
  const shared = () => (connection()?.local ? localServer()?.shared : null) ?? null;
  const sharing = () => connection()?.local === true && localServer()?.settings.lan === true && localServer()?.storage != null;
  repeat(
    () => LOOK_AGAIN_MS,
    readLocalServer,
    () => connection()?.local === true && (!localServer() || sharing()),
  );
  // It stopped, or runs again.
  effect(() => {
    trouble();
    if (untracked(connection)?.local) void readLocalServer();
  });
  effect(() => {
    if (!sharing()) return Tray.set(null);
    Tray.set({
      icon: trayIcon,
      tooltip: t("app.name"),
      menu: [
        { label: shared() ? t("desktop.tray.shared", { address: shared()! }) : t("desktop.tray.noNetwork"), disabled: true },
        { type: "separator" },
        { label: t("desktop.tray.open"), onSelect: show },
        { label: t("desktop.tray.browser"), onSelect: () => void openExternal(connection()!.origin) },
        { type: "separator" },
        {
          label: t("desktop.tray.stopSharing"),
          disabled: !changeable(),
          // The icon goes, and with it the way back to a hidden window.
          onSelect: () => {
            show();
            void changeLocalServer({ lan: false });
          },
        },
        { type: "separator" },
        { label: t("desktop.tray.quit"), onSelect: () => void quit() },
      ],
    });
  });
  cleanup(() => Tray.set(null));

  // macOS keeps an app without a window in the Dock. Elsewhere only the tray
  // would show it, so closing quits unless the Server is shared.
  const close = () => {
    if (platform.os !== "macos" && !untracked(sharing)) return void quit();
    Window.get("main")?.hide();
    if (platform.os !== "macos") void sayStillShared();
  };

  // Folders on this computer are its own Server's: nothing of it with another.
  const requests = signal<typeof import("../src/features/folder-requests") | null>(null);
  effect(() => {
    if (connection()?.local) void import("../src/features/folder-requests").then((m) => requests.set(m));
  });

  return (
    <Window id="main" title={t("app.name")} restoreBounds closeOnPress={false} onClosePress={close}>
      <ConnectionGate app={props.app} restart={restartApp} />
      <If when={requests()}>
        {(mod) => {
          const { FolderRequests } = mod();
          return <FolderRequests show={show} />;
        }}
      </If>
    </Window>
  );
}
