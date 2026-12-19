package store

import (
	"fmt"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/search"
)

// annConfig is the config text a row trained for ANN would hold. This server
// trains nothing, so no function here writes it unless a caller reports a
// training that succeeded.
const annConfig = `{"index":"ann","distance":"l2"}`

// VectorIndex is the only writer of semantic_vector_index_state: machine
// semantic-vector-index, the bookkeeping of the semantic vector search. The
// comparison itself is exact (DESIGN 15 U6), so the row only counts
// search_embeddings (events E1 and E2 are the followers of this schema) and
// records whether the size policy has a step due.
type VectorIndex struct{}

func loadVector(q db.Query) (search.VectorRow, error) {
	row, err := vectorIndexRow(q)
	if err != nil {
		return search.VectorRow{}, fmt.Errorf("read semantic vector index state: %w", err)
	}
	return search.VectorRow{Mode: row.Mode, RowCount: row.RowCount, Trained: row.TrainedRowCount, Pending: row.RebuildPending != 0}, nil
}

// Row reads the row.
func (VectorIndex) Row() db.Read[search.VectorRow] {
	return func(q db.Query) (search.VectorRow, error) { return loadVector(q) }
}

// State is the state of the index.
func (VectorIndex) State() db.Read[search.VectorState] {
	return func(q db.Query) (search.VectorState, error) {
		r, err := loadVector(q)
		return search.VectorOf(r), err
	}
}

func writeMaintenance(tx db.Tx, m search.Maintenance) error {
	config := search.FlatConfig
	if m.Mode == search.ModeANN {
		config = annConfig
	}
	if err := writeVectorIndex(tx, writeVectorIndexParams{
		Mode: m.Mode, TrainedRowCount: m.Trained, RebuildPending: boolInt(m.Pending), Config: config, UpdatedAt: db.TimeOf(tx.Now()),
	}); err != nil {
		return fmt.Errorf("write semantic vector index state: %w", err)
	}
	return nil
}

// Reconcile is event E3, run at every catalog open (legacy: vectorindex.Reconcile):
// the vectors the table holds are counted and compared with the row's count; a
// mismatch is repaired and marks the row pending, then the size policy runs
// once with the outcome of the training the caller attempted (this server
// trains nothing, so its callers say search.TrainFailed, the old fallback to
// the exact flat rebuild). A step the cell of the row's state does not name
// writes nothing and is search.ErrTarget.
func (VectorIndex) Reconcile(train search.Train) db.Write[search.Reconcile] {
	return func(tx db.Tx) (search.Reconcile, error) {
		count, err := searchEmbeddingCount(tx)
		if err != nil {
			return search.Reconcile{}, fmt.Errorf("count semantic vectors: %w", err)
		}
		counted := count.Total
		row, err := loadVector(tx)
		if err != nil {
			return search.Reconcile{}, err
		}
		dec, err := search.DecideReconcile(row, counted, train)
		if err != nil {
			return search.Reconcile{}, err
		}
		if dec.Repair {
			if err := repairVectorIndex(tx, repairVectorIndexParams{RowCount: counted, UpdatedAt: db.TimeOf(tx.Now())}); err != nil {
				return search.Reconcile{}, fmt.Errorf("repair semantic vector row count: %w", err)
			}
		}
		if dec.After.Write {
			if err := writeMaintenance(tx, dec.After); err != nil {
				return search.Reconcile{}, err
			}
		}
		return dec, nil
	}
}

// Maintain applies a pending policy step (legacy: vectorindex.Maintain,
// "intentionally cheap when no transition is due"): a row that is not pending,
// which the cells of E4 to E7 refuse, changes nothing and is not an error. It
// returns the step taken.
func (VectorIndex) Maintain(train search.Train) db.Write[search.Maintenance] {
	return func(tx db.Tx) (search.Maintenance, error) {
		row, err := loadVector(tx)
		if err != nil {
			return search.Maintenance{}, err
		}
		m, err := search.DecideMaintain(row, train)
		if err != nil {
			if refusedCell(err) {
				return m, nil
			}
			return search.Maintenance{}, err
		}
		if m.Write {
			if err := writeMaintenance(tx, m); err != nil {
				return search.Maintenance{}, err
			}
		}
		return m, nil
	}
}
