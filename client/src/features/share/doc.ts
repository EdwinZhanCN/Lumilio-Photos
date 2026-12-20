/**
 * # Share
 *
 * Share owns share links: creating one for assets or an event, the Shared links
 * page, and the public share page anyone with the link opens.
 *
 * ## State
 *
 * Pages keep their links in local signals; {@link shareLinkState} names a
 * link's state.
 *
 * ## Flows
 *
 * ```mermaid
 * flowchart LR
 *   ShareDialog --> createShareLink
 *   SharedLinksPage --> revokeShareLink
 *   PublicSharePage --> loadPublicShare
 * ```
 *
 * ## Data
 *
 * {@link createShareLink}, {@link shareEvent}, {@link listShareLinks},
 * {@link extendShareLink}, {@link revokeShareLink}, {@link deleteShareLink},
 * {@link loadPublicShare} and {@link loadPublicAssets}. The public page lays its
 * assets out in {@link justifiedRows}; its Download, offered when the link
 * allows downloads and originals, posts for the archive of originals.
 *
 * @module
 */
import type { PublicSharePage } from "./PublicSharePage";
import type { ShareDialog } from "./ShareDialog";
import type { SharedLinksPage } from "./SharedLinksPage";
import type { justifiedRows } from "./justifiedRows";
import type { createShareLink, deleteShareLink, extendShareLink, listShareLinks, loadPublicAssets, loadPublicShare, revokeShareLink, shareEvent, shareLinkState } from "./api";

export {};
