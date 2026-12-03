// Package assetmedia is the HTTP transport of Asset media, registered on
// Huma through [server/internal/api/httpx]: thumbnails, originals, the web
// video and audio representations, image export, and the zip download of
// originals. It reads Assets through [server/internal/assets.Service] and
// opens files through [Files].
//
// Each operation writes its own response ([httpx.Stream]):
// [net/http.ServeContent] answers Range, HEAD, and conditional requests, and
// GET and HEAD are registered as separate operations. An owned Asset needs
// its owner or an administrator, signed in or presenting a media token
// ([MediaTokens]) for an element that cannot send a session; the refusals
// are the about:blank 401 and 403. An original or web representation whose
// Asset is offline, trashed, or missing answers its asset/* Problem first.
//
// A web representation URL without a variant redirects to the one available
// now, so a playing element keeps range-requesting the representation it
// started with ([server/internal/api/assetfiles.VariantQuery]). A thumbnail
// carries a content ETag and answers a matching If-None-Match with 304.
package assetmedia
