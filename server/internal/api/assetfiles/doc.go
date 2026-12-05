// Package assetfiles opens an asset's files for the HTTP transport: the
// representation-pinned web media of video and audio ([OpenVariant],
// [VariantQuery]), the Content-Type of an audio original
// ([AudioContentType]), and originals streamed into a zip archive under
// unique names ([WriteZipEntry]). It knows neither gin nor Huma, so the gin
// asset handlers and the Huma public-share operations
// (server/internal/api/sharing) serve the same bytes the same way.
package assetfiles
