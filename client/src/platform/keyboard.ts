import { host, platform, signal } from "nsh";

// The web runtime reports "web" even on a Mac.
export function searchShortcut() {
  const apple = signal(platform.os === "macos" || platform.os === "ios");
  if (host.available()) {
    void host
      .call<boolean>("keyboard.apple")
      .then((value) => apple.set(value))
      .catch(() => undefined);
  }
  return () => (apple() ? "⌘K" : "Ctrl K");
}
