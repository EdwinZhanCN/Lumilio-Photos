// Whether the Server answers (web/'s HealthPoller and useReachability): one
// GET /api/v1/health every healthCheckIntervalMs, read again before each wait
// so a changed preference applies at the next check. "unknown" until the first
// answer, so not having asked yet is never shown as down.
import { signal } from "nsh";
import { healthCheckIntervalMs } from "./preferences";
import { onWake, repeat } from "./repeat";
import { api } from "./session";

export type Reachability = "reachable" | "unreachable" | "unknown";
export const reachability = signal<Reachability>("unknown");

/** A computer that woke takes a while to join its network: for a minute, no answer is asked again soon. */
const WAKING_MS = 60_000;
const WAKING_INTERVAL_MS = 2_000;

/** Starts polling; returns the stop. */
export function pollHealth(): () => void {
  let wokeAt = -Infinity;
  onWake(() => {
    wokeAt = Date.now();
  });
  const interval = () => (reachability() === "unreachable" && Date.now() - wokeAt < WAKING_MS ? Math.min(WAKING_INTERVAL_MS, healthCheckIntervalMs()) : healthCheckIntervalMs());
  return repeat(interval, async () => {
    try {
      const { response } = await api.GET("/api/v1/health", {});
      reachability.set(response.ok ? "reachable" : "unreachable");
    } catch {
      reachability.set("unreachable");
    }
  });
}
