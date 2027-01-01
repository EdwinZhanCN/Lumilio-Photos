/**
 * # Share
 *
 * Share owns share links: creating one for assets or an event, the Shared links
 * page, and the public share page anyone with the link opens. An active link's
 * address can be copied from Shared links at any time: the Server derives its
 * token again for the owner. A link may ask for a password, which the public
 * page exchanges for a token that opens it for a day
 * ({@link unlockPublicShare}).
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
 *   PublicSharePage --> unlockPublicShare
 * ```
 *
 * ## Data
 *
 * {@link createShareLink}, {@link shareEvent}, {@link listShareLinks},
 * {@link extendShareLink}, {@link revokeShareLink}, {@link deleteShareLink},
 * {@link loadPublicShare} and {@link loadPublicAssets}. The public page lays its
 * assets out in {@link justifiedRows}. Its downloads follow
 * {@link shareDownloads}: a link that allows downloads and includes
 * originals hands out originals (one by one and as an archive); one that
 * allows downloads without originals hands out the web versions the Server
 * made (a photo's WebP, a video's MP4, an audio's MP3), and an Asset without
 * one is left out, never replaced by its original.
 *
 * @module
 */
import type { PublicSharePage } from "./PublicSharePage";
import type { ShareDialog } from "./ShareDialog";
import type { SharedLinksPage } from "./SharedLinksPage";
import type { justifiedRows } from "./justifiedRows";
import type { createShareLink, deleteShareLink, extendShareLink, listShareLinks, loadPublicAssets, loadPublicShare, revokeShareLink, shareEvent, shareLinkState, unlockPublicShare } from "./api";
import type { shareDownloads } from "./downloads";

export {};
