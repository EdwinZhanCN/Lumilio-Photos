// Package sharing is the HTTP transport of share links, registered on Huma
// through [server/internal/api/httpx] and calling
// [server/internal/sharing.Service].
//
// The owner operations under /api/v1/share-links create, list, update,
// revoke, and delete the signed-in user's links; the raw token is returned
// once, at creation. The public operations under /api/v1/public/shares/{token}
// need no session: the token itself is the capability, resolved on every
// request, and an expired, revoked, or unknown token is the same 404 so a
// token cannot be probed. A public asset is authorized against the share's
// snapshot before any media is opened.
//
// Public media is written by the operation itself ([httpx.Stream]): the
// thumbnail, the representation-pinned web video and audio
// ([server/internal/api/assetfiles]), and the original are served with
// http.ServeContent, so Range and conditional requests work, under short
// private caching or no-store; the download streams a zip archive as it is
// built.
package sharing
