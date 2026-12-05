-- name: AgentLookupEvents :many
SELECT e.event_id,e.start_at,e.end_at,e.title_override,count(emi.media_item_id) AS media_count
FROM events e
JOIN event_media_items emi ON emi.event_id=e.event_id AND emi.owner_id=e.owner_id
WHERE e.owner_id=? AND e.status='active'
  AND (sqlc.narg(title_query) IS NULL OR e.title_override LIKE '%' || sqlc.narg(title_query) || '%')
GROUP BY e.event_id
ORDER BY e.start_at DESC,e.event_id DESC
LIMIT ?;
