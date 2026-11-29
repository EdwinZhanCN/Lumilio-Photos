// Package bleveocr maintains the rebuildable Bleve full-text index over OCR
// text, stored beside the catalog at [PathForDatabase].
//
// SQLite OCR rows are authoritative. Each OCR or lifecycle change appends the
// Asset's revision to an outbox in its own transaction; the catalog scheduler
// derives an OCR projection pass while rows are pending, and [Writer] drains
// the outbox in bounded batches into the [Index], so a missed wake or restart
// only delays the index and never corrupts it. English and Chinese text are indexed
// separately ([SplitText]).
//
// The index lives at <sqlite-directory>/indexes/bleve/ocr-v1. A missing,
// corrupt, mapping-mismatched, or post-restore index is deleted and rebuilt
// before HTTP starts.
package bleveocr
