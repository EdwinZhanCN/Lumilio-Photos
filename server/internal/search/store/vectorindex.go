package store

import (
	"encoding/json"
	"fmt"
	"math"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/search"
)

// The ANN training of search_embeddings_vec: product quantization of the
// residuals, codesize bytes a vector, sqrt(rows) buckets within
// [annMinBuckets, annMaxBuckets] and at most a quarter of the sample, on at
// most annMaxTrainingRows vectors taken evenly by id.
const (
	annCodeSize        = 48
	annMinBuckets      = 16
	annMaxBuckets      = 4096
	annMaxTrainingRows = int64(100_000)
	annMaxThreads      = 8
)

// trainingConfig is the vec1_train configuration, which the row's config
// records once the model is installed.
type trainingConfig struct {
	Distance  string `json:"distance"`
	CodeSize  int    `json:"codesize"`
	Buckets   int    `json:"nbucket"`
	Quantizer string `json:"quantizer"`
	Residual  bool   `json:"residual"`
	Threads   int    `json:"nthread"`
}

// VectorIndex is the only writer of semantic_vector_index_state and of
// search_embeddings_vec's model: machine semantic-vector-index. The triggers
// of this schema keep the row's count (events E1 and E2) and the index's rows;
// this type takes the policy steps, and a step that changes the index rebuilds
// it in the same transaction: flat for E6 and E8, with the trained model for
// E4 and E5.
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

// Train trains an ANN model of search_embeddings_vec on the vectors of
// canonical length, on this read's one connection (vec1_config is per
// connection). The Training it returns names the row count it was read with,
// which Maintain compares with the row it finds. A read error is the caller's
// TrainFailed.
func (VectorIndex) Train(threads int) db.Read[search.Training] {
	return func(q db.Query) (search.Training, error) {
		row, err := loadVector(q)
		if err != nil {
			return search.Training{}, err
		}
		var indexed int64
		// sqlc:unsupported vec1 a statement of the Vec1 training
		if err := q.Row(`SELECT count(*) FROM search_embeddings WHERE length(vector) = ?1`, search.CanonicalDim*4).Scan(&indexed); err != nil {
			return search.Training{}, fmt.Errorf("count indexed semantic vectors: %w", err)
		}
		if indexed < 2 {
			return search.Training{}, fmt.Errorf("train semantic vector index: %d vectors", indexed)
		}
		step := max(int64(1), (indexed+annMaxTrainingRows-1)/annMaxTrainingRows)
		samples := (indexed + step - 1) / step
		threads = min(max(threads, 1), annMaxThreads)
		cfg := trainingConfig{
			Distance: "l2", CodeSize: annCodeSize, Buckets: annBuckets(indexed, samples),
			Quantizer: "pq", Residual: true, Threads: threads,
		}
		text, err := json.Marshal(cfg)
		if err != nil {
			return search.Training{}, fmt.Errorf("encode semantic vector training config: %w", err)
		}
		var set int
		// sqlc:unsupported vec1 a statement of the Vec1 training
		if err := q.Row(`SELECT vec1_config('nthread', ?1)`, threads).Scan(&set); err != nil {
			return search.Training{}, fmt.Errorf("configure semantic vector training threads: %w", err)
		}
		var model []byte
		// sqlc:unsupported vec1 a statement of the Vec1 training
		if err := q.Row(`SELECT vec1_train(vector, ?1) FROM (
				SELECT vector FROM (
					SELECT vector, row_number() OVER (ORDER BY id) AS n
					FROM search_embeddings WHERE length(vector) = ?2
				) WHERE (n - 1) % ?3 = 0 LIMIT ?4
			)`, string(text), search.CanonicalDim*4, step, annMaxTrainingRows).Scan(&model); err != nil {
			return search.Training{}, fmt.Errorf("train semantic vector index: %w", err)
		}
		if len(model) == 0 {
			return search.Training{}, fmt.Errorf("train semantic vector index: empty model")
		}
		return search.Training{Outcome: search.TrainOK, Model: model, Config: string(text), Rows: row.RowCount}, nil
	}
}

func annBuckets(rows, samples int64) int {
	b := int(math.Sqrt(float64(rows)))
	b = min(max(b, annMinBuckets), annMaxBuckets)
	b = min(b, int(samples/4))
	return max(b, 2)
}

// outcome is the training outcome a step applies: a model trained on another
// population than the row's now is TrainChanged (E9), so a model is never
// installed for an obsolete population.
func outcome(r search.VectorRow, t search.Training) search.Train {
	if t.Outcome == search.TrainOK && t.Rows != r.RowCount {
		return search.TrainChanged
	}
	return t.Outcome
}

// apply writes a step: the index's rebuild the step's event makes, then the
// row.
func apply(tx db.Tx, m search.Maintenance, t search.Training) error {
	if !m.Write {
		return nil
	}
	config := search.FlatConfig
	switch m.Event {
	case search.VectorE4MaintainFlatToAnn, search.VectorE5MaintainAnnRetrain:
		if len(t.Model) == 0 {
			return fmt.Errorf("%w: %s without a trained model", search.ErrTarget, m.Event)
		}
		if err := rebuildIndex(tx, t.Model); err != nil {
			return err
		}
		config = t.Config
	case search.VectorE6MaintainToFlat, search.VectorE8TrainingFailed:
		if err := rebuildIndex(tx, search.FlatConfig); err != nil {
			return err
		}
	case search.VectorE7MaintainClearPending, search.VectorE9TrainingSnapshotChanged:
		if m.Mode == search.ModeANN {
			cur, err := vectorConfig(tx)
			if err != nil {
				return err
			}
			config = cur
		}
	case search.VectorE1EmbeddingInserted, search.VectorE2EmbeddingDeleted, search.VectorE3StartupReconcile,
		search.VectorE10MaintainCalledAfterWrite, search.VectorE11SemanticReset:
		return fmt.Errorf("%w: %s is not a policy step", search.ErrTarget, m.Event)
	default:
		return fmt.Errorf("%w: semantic vector index step %s", search.ErrTarget, m.Event)
	}
	if err := writeVectorIndex(tx, writeVectorIndexParams{
		Mode: m.Mode, TrainedRowCount: m.Trained, RebuildPending: boolInt(m.Pending), Config: config, UpdatedAt: db.TimeOf(tx.Now()),
	}); err != nil {
		return fmt.Errorf("write semantic vector index state: %w", err)
	}
	return nil
}

// rebuildIndex rebuilds search_embeddings_vec flat (the flat config) or with
// a trained model.
func rebuildIndex(tx db.Tx, arg any) error {
	// sqlc:unsupported vec1 a Vec1 command row
	if _, err := tx.Exec(`INSERT INTO search_embeddings_vec (cmd, arg) VALUES ('rebuild', ?1)`, arg); err != nil {
		return fmt.Errorf("rebuild semantic vector index: %w", err)
	}
	return nil
}

func vectorConfig(q db.Query) (string, error) {
	var c string
	if err := q.Row(`SELECT config FROM semantic_vector_index_state WHERE id = 1`).Scan(&c); err != nil {
		return "", fmt.Errorf("read semantic vector index config: %w", err)
	}
	return c, nil
}

// repairIndex refills search_embeddings_vec from search_embeddings when the
// two disagree on how many vectors of canonical length there are, and marks
// the row pending (the index changed under its model). It says whether it
// repaired.
func repairIndex(tx db.Tx) (bool, error) {
	var indexed, held int64
	// sqlc:unsupported vec1 search_embeddings_vec is a Vec1 table
	if err := tx.Row(`SELECT (SELECT count(*) FROM search_embeddings WHERE length(vector) = ?1),
			(SELECT count(*) FROM search_embeddings_vec)`, search.CanonicalDim*4).Scan(&indexed, &held); err != nil {
		return false, fmt.Errorf("count semantic vector index rows: %w", err)
	}
	if indexed == held {
		return false, nil
	}
	// sqlc:unsupported vec1 search_embeddings_vec is a Vec1 table
	if _, err := tx.Exec(`DELETE FROM search_embeddings_vec`); err != nil {
		return false, fmt.Errorf("clear semantic vector index: %w", err)
	}
	// sqlc:unsupported vec1 search_embeddings_vec is a Vec1 table
	if _, err := tx.Exec(`INSERT INTO search_embeddings_vec (rowid, embedding, space_id, owner_id, lifecycle_state, asset_type)
		SELECT e.id, e.vector, e.space_id, a.owner_id, a.lifecycle_state, a.type
		FROM search_embeddings e JOIN assets a ON a.asset_id = e.asset_id
		WHERE length(e.vector) = ?1`, search.CanonicalDim*4); err != nil {
		return false, fmt.Errorf("refill semantic vector index: %w", err)
	}
	if _, err := tx.Exec(`UPDATE semantic_vector_index_state SET rebuild_pending = 1, updated_at = ?1 WHERE id = 1`, db.TimeOf(tx.Now())); err != nil {
		return false, fmt.Errorf("mark semantic vector index pending: %w", err)
	}
	return true, nil
}

// Reconcile is event E3, run at every catalog open: search_embeddings_vec is
// refilled if it does not hold the vectors it should, the vectors are counted
// and compared with the row's count, a mismatch is repaired and marks the row
// pending, then the size policy runs once with the training given. A step that
// the cell of the row's state does not name writes nothing and is
// search.ErrTarget.
func (VectorIndex) Reconcile(t search.Training) db.Write[search.Reconcile] {
	return func(tx db.Tx) (search.Reconcile, error) {
		refilled, err := repairIndex(tx)
		if err != nil {
			return search.Reconcile{}, err
		}
		count, err := searchEmbeddingCount(tx)
		if err != nil {
			return search.Reconcile{}, fmt.Errorf("count semantic vectors: %w", err)
		}
		counted := count.Total
		row, err := loadVector(tx)
		if err != nil {
			return search.Reconcile{}, err
		}
		dec, err := search.DecideReconcile(row, counted, outcome(search.VectorRow{RowCount: counted}, t))
		if err != nil {
			return search.Reconcile{}, err
		}
		if dec.Repair {
			if err := repairVectorIndex(tx, repairVectorIndexParams{RowCount: counted, UpdatedAt: db.TimeOf(tx.Now())}); err != nil {
				return search.Reconcile{}, fmt.Errorf("repair semantic vector row count: %w", err)
			}
		}
		if err := apply(tx, dec.After, t); err != nil {
			return search.Reconcile{}, err
		}
		dec.Repair = dec.Repair || refilled
		return dec, nil
	}
}

// Maintain applies a pending policy step with the training given: a row that
// is not pending, which the cells of E4 to E7 refuse, changes nothing and is
// not an error, and so does a step that trains under search.TrainDeferred. It
// returns the step taken.
func (VectorIndex) Maintain(t search.Training) db.Write[search.Maintenance] {
	return func(tx db.Tx) (search.Maintenance, error) {
		row, err := loadVector(tx)
		if err != nil {
			return search.Maintenance{}, err
		}
		m, err := search.DecideMaintain(row, outcome(row, t))
		if err != nil {
			if refusedCell(err) {
				return m, nil
			}
			return search.Maintenance{}, err
		}
		if err := apply(tx, m, t); err != nil {
			return search.Maintenance{}, err
		}
		return m, nil
	}
}
