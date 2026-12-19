// Package store is the store of the settings unit: its one table, the read of
// the system settings and the one write that applies a PATCH. The geocoding
// block is not a column here: it is place/store's table place_geocoding, which
// the PATCH writes through placestore.SetGeocoding in the same transaction
// (DESIGN 6.3, amendment 301; legacy: system/settings.go:443-480).
package store

import _ "embed"

// Schema is the schema.sql of this store. It references users (auth/store).
//
//go:embed schema.sql
var Schema string
