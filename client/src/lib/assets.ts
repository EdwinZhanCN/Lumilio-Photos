// Asset types and metadata guards (web/'s lib/assets/types and the guards of
// lib/http-commons), and the Server's media URLs with the media token (P2).
import type { components } from "lumilio-api";
import { session } from "./session";
import { signal } from "nsh";

type Schemas = components["schemas"];
export type Asset = Schemas["AssetDTO"];
export type StackPreview = Schemas["StackPreviewDTO"];
export type AssetFilter = Schemas["AssetFilterDTO"];
export type PhotoSpecificMetadata = Schemas["PhotoSpecificMetadata"];
export type VideoSpecificMetadata = Schemas["VideoSpecificMetadata"];
export type AudioSpecificMetadata = Schemas["AudioSpecificMetadata"];
export type SpecificMetadata = PhotoSpecificMetadata | VideoSpecificMetadata | AudioSpecificMetadata;

export function isPhotoMetadata(type: string | undefined, metadata: SpecificMetadata | undefined): metadata is PhotoSpecificMetadata {
  if (!type && !metadata) return false;
  return type === "PHOTO";
}
export function isVideoMetadata(type: string | undefined, metadata: SpecificMetadata | undefined): metadata is VideoSpecificMetadata {
  if (!type && !metadata) return false;
  return type === "VIDEO";
}
export function isAudioMetadata(type: string | undefined, metadata: SpecificMetadata | undefined): metadata is AudioSpecificMetadata {
  if (!type && !metadata) return false;
  return type === "AUDIO";
}
export function asPhotoMetadata(type: string | undefined, metadata: SpecificMetadata | undefined) {
  return isPhotoMetadata(type, metadata) ? metadata : undefined;
}
export function asVideoMetadata(type: string | undefined, metadata: SpecificMetadata | undefined) {
  return isVideoMetadata(type, metadata) ? metadata : undefined;
}
export function asAudioMetadata(type: string | undefined, metadata: SpecificMetadata | undefined) {
  return isAudioMetadata(type, metadata) ? metadata : undefined;
}

/**
 * The current media token, as a signal so media URLs re-render when it
 * rotates. `refreshMediaToken` reuses one token until shortly before expiry.
 */
export const mediaToken = signal<string | null>(null);
export async function refreshMediaToken(): Promise<string | null> {
  const next = await session.mediaToken().catch(() => null);
  if (next !== mediaToken()) mediaToken.set(next);
  return next;
}

const withMediaToken = (url: string): string => {
  const token = mediaToken();
  if (!token) return url;
  return `${url}${url.includes("?") ? "&" : "?"}mt=${encodeURIComponent(token)}`;
};

/** The bytes of UUIDs after one another, as unpadded base64url. */
function packed(ids: string[]): string {
  const digits = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_";
  const hex = ids.join("").replaceAll("-", "");
  let out = "";
  for (let at = 0; at < hex.length; at += 6) {
    const three = hex.slice(at, at + 6);
    const bits = parseInt(three.padEnd(6, "0"), 16);
    for (let n = 0; n <= three.length / 2; n++) out += digits[(bits >> (18 - 6 * n)) & 63];
  }
  return out;
}

/** web/'s assetUrls, on the session origin. */
export const assetUrls = {
  original: (id: string) => withMediaToken(`${session.origin}/api/v1/assets/${id}/original`),
  /** web/'s getExportUrl: the Server encodes the original as asked (no Studio edits). */
  export: (id: string, params: { format: "jpeg" | "png" | "webp" | "avif"; quality?: number; maxWidth?: number; maxHeight?: number; filename?: string }) => {
    const search = new URLSearchParams();
    search.set("format", params.format);
    if (params.quality != null) search.set("quality", String(params.quality));
    if (params.maxWidth != null) search.set("max_width", String(params.maxWidth));
    if (params.maxHeight != null) search.set("max_height", String(params.maxHeight));
    if (params.filename) search.set("filename", params.filename);
    return withMediaToken(`${session.origin}/api/v1/assets/${id}/export?${search.toString()}`);
  },
  /** `retry` makes an address of its own for each time a missing thumbnail is asked for again, so no image cache answers with the miss. */
  thumbnail: (id: string, size: "small" | "medium" | "large" | "waveform" = "small", retry = 0) =>
    withMediaToken(`${session.origin}/api/v1/assets/${id}/thumbnail?size=${size}${retry > 0 ? `&retry=${retry}` : ""}`),
  /** The small thumbnails of up to 64 assets on one image, 64 pixels each and eight in a row. */
  thumbnailSheet: (ids: string[]) => withMediaToken(`${session.origin}/api/v1/assets/thumbnail-sheet?assets=${packed(ids)}`),
  webVideo: (id: string) => withMediaToken(`${session.origin}/api/v1/assets/${id}/video/web`),
  webAudio: (id: string) => withMediaToken(`${session.origin}/api/v1/assets/${id}/audio/web`),
  personCover: (personId: number) => withMediaToken(`${session.origin}/api/v1/people/${personId}/cover`),
  faceCrop: (personId: number, faceId: number) => withMediaToken(`${session.origin}/api/v1/people/${personId}/faces/${faceId}/crop`),
};
