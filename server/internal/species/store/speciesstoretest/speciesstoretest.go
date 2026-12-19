// Package speciesstoretest writes species predictions for the tests of other
// units, as the enrichment commit would for an Asset in a bio album. Only
// _test.go files import it (DESIGN 6.3, amendment 459).
package speciesstoretest

import (
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/species"
	"lumilio.dev/server/internal/species/store"
)

// Predict replaces the Asset's predictions with these, inside tx.
func Predict(tx db.Tx, asset id.ID, predictions ...species.Prediction) error {
	return store.ApplyPredictions(tx, asset, true, predictions)
}
