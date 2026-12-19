-- name: SystemStateRow :one
-- load: the one row of the bootstrap phase; a miss (a catalog no write has
-- reached yet) is db.ErrNoRows, which the store reads as `fresh` (amendment 506).
SELECT bootstrap_phase, library_id FROM system_state WHERE id = 1;

-- name: InsertSystemState :exec
-- The first write of the column, by StartupReconcile or PrimaryCreated: the row
-- with a new library identity (amendment 506; legacy: the baseline's seed).
INSERT INTO system_state (id, library_id, bootstrap_phase, updated_at) VALUES (1, ?1, ?2, ?3);

-- name: SetBootstrapPhase :execrows
-- Every later write of the column (legacy: SetBootstrapPhase, system_state.sql:5-11).
UPDATE system_state SET bootstrap_phase = ?1, updated_at = ?2 WHERE id = 1;
