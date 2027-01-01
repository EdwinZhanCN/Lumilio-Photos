// The desktop app around the app: one window that hides when closed, and one
// way out that stops this computer's Server first. On macOS the Dock brings
// the window back and quits; elsewhere a tray icon does.
import { cleanup, effect, platform, signal } from "nsh";
import type { JSX } from "nsh/jsx-runtime";
import { t } from "nsh/i18n";
import { Application, Tray, Window } from "nsh/desktop";
import trayIcon from "../assets/desktop/tray.svg";
import { connection, ConnectionGate } from "../src/features/connection";
import { stopLocalServer } from "../src/platform/desktop";

const show = () => Window.get("main")?.focus();

/** Ends the downloads and stops the Server, then ends the app with `end`; only the first call counts. */
let leaving = false;
async function leave(end: () => void) {
  if (leaving) return;
  leaving = true;
  // Toasts come with it, which the first screen does without.
  await (await import("../src/lib/download")).endDownloads();
  // A Server that cannot be stopped ends with this process: its lifeline closes.
  await stopLocalServer().catch((error: unknown) => console.warn(String(error)));
  end();
}
const quit = () => leave(() => Application.quit());
const restart = () => leave(() => Application.restart());

export function DesktopApp(props: { app: (props: { signedOutFooter: () => JSX.Element }) => JSX.Element }) {
  // The Quit item, the quit key, and logging out or shutting down, which
  // wait for the answer.
  Application.setQuitRequestOptions({ system: true });
  Application.on("quitRequest", () => void quit());
  Application.on("reopen", show);
  // The menu bar gets an icon only while the Server is shared (DESIGN 5):
  // until then the Dock does all it would.
  if (platform.os !== "macos") {
    effect(() =>
      Tray.set({
        icon: trayIcon,
        tooltip: t("app.name"),
        menu: [{ label: t("desktop.tray.open"), onSelect: show }, { type: "separator" }, { label: t("desktop.tray.quit"), onSelect: () => void quit() }],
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
      <ConnectionGate app={props.app} restart={restart} />
      <If when={requests()}>
        {(mod) => {
          const { FolderRequests } = mod();
          return <FolderRequests show={show} />;
        }}
      </If>
    </Window>
  );
}
