// Whether the Server answers (web/'s HealthPoller and useReachability): one
// GET /api/v1/health every healthCheckIntervalMs, read again before each wait
// so a changed preference applies at the next check. "unknown" until the first
// answer, so not having asked yet is never shown as down.
import { signal } from "nsh";
import { healthCheckIntervalMs } from "./preferences";
import { api } from "./session";

export type Reachability = "reachable" | "unreachable" | "unknown";
export const reachability = signal<Reachability>("unknown");

/** Starts polling; returns the stop. */
export function pollHealth(): () => void {
  let stopped = false;
  let timer: ReturnType<typeof setTimeout> | undefined;
  const tick = async () => {
    try {
      const { response } = await api.GET("/api/v1/health", {});
      reachability.set(response.ok ? "reachable" : "unreachable");
    } catch {
      reachability.set("unreachable");
    }
    if (!stopped) timer = setTimeout(() => void tick(), healthCheckIntervalMs());
  };
  void tick();
  return () => {
    stopped = true;
    if (timer !== undefined) clearTimeout(timer);
  };
}
