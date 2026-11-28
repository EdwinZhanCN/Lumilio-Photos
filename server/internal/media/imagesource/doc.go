// Package imagesource turns a stored photo into the decodable image every
// consumer needs. [OpenPhoto] resolves RAW files to their embedded preview and
// falls back to a full LibRaw render; [NewMLImage] and [ReadMLImage] wrap an
// encoded derivative for inference, and a [Purpose] says which ML stage loads
// it; [PrepareSemanticThumbnail] produces an in-memory WebP for search by
// image without writing to the repository.
package imagesource
