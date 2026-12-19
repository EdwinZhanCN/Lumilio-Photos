-- name: GetNote :one
-- One note by its identifier.
SELECT note_id, body, tags, payload, score, created_at, seen_at, retry_at, thumb
FROM notes WHERE note_id = ? AND owner_id = ?;

-- name: ListNotes :many
-- column newest_at: db.Time
SELECT note_id, MAX(created_at) AS newest_at, COUNT(*) AS n
FROM notes WHERE owner_id = sqlc.arg(owner) AND (sqlc.arg(owner) > 0)
GROUP BY note_id ORDER BY note_id;

-- name: InsertNote :exec
INSERT INTO notes (note_id, owner_id, body, tags, payload, score, created_at)
VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7);

-- name: ExpireNotes :execrows
-- param cutoff: db.Time
DELETE FROM notes WHERE seen_at IS NOT NULL AND seen_at < sqlc.arg(cutoff) AND expires_after IS NULL;

-- name: PinNote :one
UPDATE notes SET pinned = 1 WHERE note_id = ? RETURNING note_id, pinned;

-- name: TouchNote :execresult
UPDATE notes SET seen_at = ?1 WHERE note_id = ?2;
