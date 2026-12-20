// What a public share lets its recipient download, from the link's two
// switches. Engine-neutral.

/** What a recipient's downloads hold: none, the originals, or the web versions the Server made. */
export type ShareDownloads = "none" | "originals" | "web";

/**
 * The downloads a public share offers: none without Allow download; with
 * it, the originals when the link includes them, else the web versions the
 * Server made (a photo's WebP, a video's MP4, an audio's MP3), never an
 * original in their place.
 */
export function shareDownloads(share: { allow_download: boolean; include_originals: boolean }): ShareDownloads {
  if (!share.allow_download) return "none";
  return share.include_originals ? "originals" : "web";
}

/** The archive version the Server is asked for: `version` of the share download request. */
export function archiveVersion(downloads: Exclude<ShareDownloads, "none">): "original" | "web" {
  return downloads === "web" ? "web" : "original";
}
