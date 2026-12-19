-- name: Recorded :one
-- The entry recorded in a Repository for a content hash, present or trashed, at
-- any path: the one View before every quarantine verdict but unsupported_media
-- (amendment 101). A present entry is preferred, then the oldest. Recorded.
-- param full_hash: string
-- column asset_id: string
SELECT entry.entry_id, entry.asset_id
			FROM repository_entries entry
			JOIN content_objects content ON content.content_id = entry.content_id
			WHERE entry.repository_id = ?1 AND content.full_hash = ?2 AND entry.kind = 'file'
			  AND entry.state IN ('present', 'trashed') AND entry.asset_id IS NOT NULL
			ORDER BY entry.state = 'present' DESC, entry.updated_at, entry.entry_id
			LIMIT 1;
