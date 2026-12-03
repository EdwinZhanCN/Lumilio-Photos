// Package dbtypes holds the catalog's column codecs: how a Go value is
// stored in a SQLite column and read back. [Timestamp] is UTC Unix
// microseconds in an INTEGER, [JSON] validated JSON in TEXT, [UUIDs] and
// [Strings] JSON arrays in TEXT, and [Vector] little-endian float32 values in
// a BLOB. [UUIDsJSONParam], [StringsJSONParam], and [IntegersJSONParam]
// encode list parameters for json_each filters.
//
// It holds no product vocabulary and imports no other server package. Types
// that mean something to a capability (an Asset's type and metadata, a
// Repository's role, a species prediction) live with their owner; the
// sqlc package names them through leaf packages such as
// [server/internal/media/assetmeta] and
// [server/internal/storage/storagestate].
package dbtypes
