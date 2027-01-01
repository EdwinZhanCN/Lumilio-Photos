// Share links (web/'s useShareLinks and shareUrls): the owner's links through
// the session, and the public share through plain unauthenticated requests:
// the token in the path is the recipient's only capability.
import type { components } from "lumilio-api";
import { api, session } from "../../lib/session";
import { localServer } from "../connection";

type Schemas = components["schemas"];
export type ShareLink = Schemas["ShareLinkDTO"];
export type CreatedShareLink = Schemas["CreateShareLinkResponseDTO"];
export type CreateShareLinkRequest = Schemas["CreateShareLinkRequestDTO"];
export type PublicShare = Schemas["PublicShareMetadataDTO"];
export type PublicAsset = Schemas["PublicAssetDTO"];

export async function createShareLink(body: CreateShareLinkRequest): Promise<CreatedShareLink> {
  const { data, error } = await api.POST("/api/v1/share-links", { body });
  if (!data) throw error ?? new Error("share failed");
  return data;
}

/** An Event's frozen snapshot (web/'s useEvent share): later corrections do not change it. */
export async function shareEvent(
  eventId: string,
  body: { title: string; description?: string; expires_in_days?: number; allow_download?: boolean; include_originals?: boolean },
): Promise<CreatedShareLink> {
  const { data, error } = await api.POST("/api/v1/events/{id}/share", { params: { path: { id: eventId } }, body });
  if (!data) throw error ?? new Error("event share failed");
  return data as CreatedShareLink;
}

export async function listShareLinks(): Promise<ShareLink[]> {
  const { data, error } = await api.GET("/api/v1/share-links", {});
  if (!data) throw error ?? new Error("share links failed");
  return data.items ?? [];
}

export async function extendShareLink(id: string): Promise<void> {
  const { response, error } = await api.PATCH("/api/v1/share-links/{id}", { params: { path: { id } }, body: { extend_days: 30 } });
  if (!response.ok) throw error;
}

export async function revokeShareLink(id: string): Promise<void> {
  const { response, error } = await api.POST("/api/v1/share-links/{id}/revoke", { params: { path: { id } } });
  if (!response.ok) throw error;
}

export async function deleteShareLink(id: string): Promise<void> {
  const { response, error } = await api.DELETE("/api/v1/share-links/{id}", { params: { path: { id } } });
  if (!response.ok) throw error;
}

export type ShareLinkState = "active" | "expired" | "revoked";

/** The state a link is in now: revoked wins, then a passed expiry, else active. */
export function shareLinkState(link: ShareLink, now: number = Date.now()): ShareLinkState {
  if (link.status === "revoked") return "revoked";
  if (link.expires_at && new Date(link.expires_at).getTime() < now) return "expired";
  return "active";
}

export const shareUrls = {
  /** Where others open it: in the local network when this computer's Server is shared there. */
  publicShareUrl: (token: string) => `${localServer()?.shared ?? session.origin}/s/${token}`,
  thumbnail: (token: string, assetId: string, size: "small" | "medium" | "large" = "medium") => `${session.origin}/api/v1/public/shares/${token}/assets/${assetId}/thumbnail?size=${size}`,
  media: (token: string, assetId: string, variant: "web-audio" | "web-video" | "original" | "web-version") =>
    `${session.origin}/api/v1/public/shares/${encodeURIComponent(token)}/assets/${encodeURIComponent(assetId)}/${variant}`,
  download: (token: string) => `${session.origin}/api/v1/public/shares/${token}/download`,
};

/** The public share's facts; null once the token is unknown, expired or revoked (all 404). */
export async function loadPublicShare(token: string): Promise<PublicShare | null> {
  const response = await fetch(`${session.origin}/api/v1/public/shares/${encodeURIComponent(token)}`);
  if (response.status === 404) return null;
  if (!response.ok) throw new Error(`share: ${response.status}`);
  return (await response.json()) as PublicShare;
}

export async function loadPublicAssets(token: string, offset: number, limit = 60): Promise<{ items: PublicAsset[]; total: number }> {
  const response = await fetch(`${session.origin}/api/v1/public/shares/${encodeURIComponent(token)}/assets/list`, {
    method: "POST",
    headers: { "content-type": "application/json" },
    body: JSON.stringify({ limit, offset }),
  });
  if (!response.ok) throw new Error(`share assets: ${response.status}`);
  const body = (await response.json()) as { items?: PublicAsset[]; total?: number };
  return { items: body.items ?? [], total: body.total ?? 0 };
}
