import type { ShareLinkDTO } from "../api/useShareLinks";

export type ShareLinkState = "active" | "expired" | "revoked";

/** The state a link is in right now: revoked wins, then a passed expiry, else active. */
export function shareLinkState(link: ShareLinkDTO, now: number = Date.now()): ShareLinkState {
  if (link.status === "revoked") return "revoked";
  if (link.expires_at && new Date(link.expires_at).getTime() < now) return "expired";
  return "active";
}
