package app

import receiptstore "lumilio.dev/server/internal/receipt/store"

// The receipt unit (manifest batch 8) owns a table and no route, delivery,
// loop or startup step: the operations that create and settle receipts
// belong to the units that follow it (upload, pipeline, search, place,
// backup), which call receipt/store inside their own transactions. The
// generation only needs its schema.
func init() {
	RegisterSchema(8, "receipt", receiptstore.Schema)
	Register(Wiring{Unit: "receipt", Batch: 8, Wire: func(*Gen) error { return nil }})
}
