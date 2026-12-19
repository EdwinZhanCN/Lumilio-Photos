-- name: ContentSize :one
-- The byte length of a content object (Locate: the check that the file a
-- delivery opens is still the one the scan bound to it).
-- param content_id: string
SELECT file_size FROM content_objects WHERE content_id = sqlc.arg(content_id);

-- name: FirstReadsWaiting :one
-- Whether an active Asset other than except_asset, with a present file in the
-- Repository, has an analyze stage that was never applied and is not
-- terminal: its first metadata read is outstanding (ApplyStack,
-- DetectRequestedStacks; DESIGN 12, amendments 071, 231, 462).
-- param repository_id: string
-- param except_asset: string
-- column waiting: bool
SELECT EXISTS (
	SELECT 1 FROM repository_entries e
	JOIN assets a ON a.asset_id = e.asset_id AND a.lifecycle_state = 'active'
	JOIN asset_pipeline_state s ON s.asset_id = a.asset_id AND s.stage = 'analyze'
	WHERE e.repository_id = sqlc.arg(repository_id) AND e.state = 'present' AND e.kind = 'file'
	  AND a.asset_id <> sqlc.arg(except_asset)
	  AND s.applied_version = 0 AND s.desired_version > 0 AND s.terminal_error IS NULL) AS waiting;
