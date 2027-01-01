// The desktop app around the app: one window that hides when closed, and one
// way out that stops this computer's Server first. On macOS the Dock brings
// the window back and quits; elsewhere a tray icon does.
import { cleanup, effect, Notifications, platform, signal } from "nsh";
import type { JSX } from "nsh/jsx-runtime";
import { t } from "nsh/i18n";
import { Application, Tray, Window } from "nsh/desktop";
import trayIcon from "../assets/desktop/tray.svg";
import { connection, ConnectionGate } from "../src/features/connection";
import { beforeLeaving, quitApp, restartApp } from "../src/platform/desktop";

const show = () => Window.get("main")?.focus();

export function DesktopApp(props: { app: (props: { signedOutFooter: () => JSX.Element }) => JSX.Element }) {
  // The Quit item, the quit key, and logging out or shutting down, which
  // wait for the answer.
  Application.setQuitRequestOptions({ system: true });
  // Toasts come with it, which the first screen does without.
  beforeLeaving(async () => (await import("../src/lib/download")).endDownloads());
  Application.on("quitRequest", () => void quitApp());
  Application.on("reopen", show);
  // Listened to from the start: a press can open the app.
  Notifications.on("press", show);
  // The menu bar gets an icon only while the Server is shared (DESIGN 5):
  // until then the Dock does all it would.
  if (platform.os !== "macos") {
    effect(() =>
      Tray.set({
        icon: trayIcon,
        tooltip: t("app.name"),
        menu: [{ label: t("desktop.tray.open"), onSelect: show }, { type: "separator" }, { label: t("desktop.tray.quit"), onSelect: () => void quitApp() }],
      }),
    );
    cleanup(() => Tray.set(null));
  }

  // Folders on this computer are its own Server's: nothing of it with another.
  const requests = signal<typeof import("../src/features/folder-requests") | null>(null);
  effect(() => {
    if (connection()?.local) void import("../src/features/folder-requests").then((m) => requests.set(m));
  });

  return (
    <Window id="main" title={t("app.name")} restoreBounds closeOnPress={false} onClosePress={() => Window.get("main")?.hide()}>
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
