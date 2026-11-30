import type { ShareLinkDTO } from "./useShareLinks";

/**
 * The address of an existing link, or `null` when it cannot be known.
 *
 * The Server stores only an HMAC of the token (share_link_service.go), so the
 * list endpoint cannot return a link's address; the raw token exists once, in
 * the create response. Until the Server offers a way to read an address back,
 * this reports it as unavailable and the manage page omits the Link column and
 * the Copy action. Backend backlog: "share link address on the list DTO".
 */
export function shareLinkAddress(link: ShareLinkDTO): string | null {
  void link;
  return null;
}
