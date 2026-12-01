import { mediaQueries, useMediaQuery } from "@lumilio/ui";
import type { ReactNode } from "react";
import { Navigate, useLocation, useSearchParams } from "react-router-dom";

/** Sections of the Settings area, keyed by the `?tab=` value they replaced. */
const settingsTabToSection: Record<string, string> = {
  account: "account",
  appearance: "appearance",
  ai: "assistant",
  cloud: "cloud-import",
  server: "server",
  users: "users",
  about: "about",
};

/** `/settings` and the retired `/settings?tab=<tab>` resolve to a section route. */
export function SettingsIndexRedirect(): ReactNode {
  const [searchParams] = useSearchParams();
  // On a phone the Settings root is the list of sections (AreaNavLayout).
  const phone = useMediaQuery(mediaQueries.phone);
  if (phone && !searchParams.get("tab")) return null;
  const section = settingsTabToSection[searchParams.get("tab") ?? ""] ?? "account";
  const rest = new URLSearchParams(searchParams);
  rest.delete("tab");
  const query = rest.toString();
  return <Navigate to={`/settings/${section}${query ? `?${query}` : ""}`} replace />;
}

/**
 * `/server-monitor` was three tabs. Processing kept the queue; indexing and the
 * nodes became Lumen Intelligence.
 */
export function ServerMonitorRedirect(): ReactNode {
  const [searchParams] = useSearchParams();
  const tab = searchParams.get("tab");
  const section = tab === "ml" || tab === "capabilities" ? "lumen" : "processing";
  const rest = new URLSearchParams(searchParams);
  rest.delete("tab");
  const query = rest.toString();
  return <Navigate to={`/settings/${section}${query ? `?${query}` : ""}`} replace />;
}

/** Redirects to `to`, keeping the query string and hash of the retired URL. */
export function RedirectKeepingQuery({ to }: { to: string }): ReactNode {
  const location = useLocation();
  return <Navigate to={`${to}${location.search}${location.hash}`} replace />;
}
