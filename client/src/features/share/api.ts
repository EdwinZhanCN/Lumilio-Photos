// Share links (web/'s useShareLinks and shareUrls): the owner's links through
// the session, and the public share through plain unauthenticated requests:
// the token in the path is the recipient's only capability.
import { isKnownType, normalizeProblem, type components, type KnownProblemType } from "lumilio-api";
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
  body: { title: string; description?: string; expires_in_days?: number; allow_download?: boolean; include_originals?: boolean; password?: string },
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

/** What a public link answers: its facts, or why it shows none. */
export type PublicShareAnswer = { state: "open"; share: PublicShare } | { state: "locked" | "expired" | "revoked" | "unknown" };

const REFUSALS: Partial<Record<KnownProblemType, "locked" | "expired" | "revoked">> = {
  "https://lumilio.org/problems/share/password-required": "locked",
  "https://lumilio.org/problems/share/link-expired": "expired",
  "https://lumilio.org/problems/share/link-revoked": "revoked",
};

/** The body of a refusal, or the status of one that has none. */
const refusal = (response: Response): Promise<unknown> => response.json().catch(() => new Error(`share: ${response.status}`));

/** What a refused request says became of the link; undefined when it says nothing about it. */
export function closedBy(error: unknown): "locked" | "expired" | "revoked" | undefined {
  const problem = normalizeProblem(error);
  return problem.kind === "problem" && isKnownType(problem.type) ? REFUSALS[problem.type] : undefined;
}

export async function loadPublicShare(token: string): Promise<PublicShareAnswer> {
  const response = await fetch(`${session.origin}/api/v1/public/shares/${encodeURIComponent(token)}`);
  if (response.ok) return { state: "open", share: (await response.json()) as PublicShare };
  if (response.status === 404) return { state: "unknown" };
  const problem = await refusal(response);
  const state = closedBy(problem);
  if (!state) throw problem;
  return { state };
}

/** The token that opens a link with a password in place of its own, for a day. */
export async function unlockPublicShare(token: string, password: string): Promise<string> {
  const response = await fetch(`${session.origin}/api/v1/public/shares/${encodeURIComponent(token)}/unlock`, {
    method: "POST",
    headers: { "content-type": "application/json" },
    body: JSON.stringify({ password }),
  });
  if (!response.ok) throw await refusal(response);
  return ((await response.json()) as Schemas["UnlockPublicShareResponseDTO"]).token;
}

export async function loadPublicAssets(token: string, offset: number, limit = 60): Promise<{ items: PublicAsset[]; total: number }> {
  const response = await fetch(`${session.origin}/api/v1/public/shares/${encodeURIComponent(token)}/assets/list`, {
    method: "POST",
    headers: { "content-type": "application/json" },
    body: JSON.stringify({ limit, offset }),
  });
  if (!response.ok) throw await refusal(response);
  const body = (await response.json()) as { items?: PublicAsset[]; total?: number };
  return { items: body.items ?? [], total: body.total ?? 0 };
}
