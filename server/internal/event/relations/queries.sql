-- name: EventAlbums :many
-- The albums of an event: per album of the owner that holds an Asset of a
-- member, the distinct members (legacy: ForEvent, relations.go:68-76; DESIGN
-- 6.3 rule B, amendment 548).
-- column media_count: int64
SELECT al.album_id, count(DISTINCT emi.media_item_id) AS media_count
FROM event_media_items emi
JOIN media_item_assets mia ON mia.media_item_id = emi.media_item_id
JOIN album_assets aa ON aa.asset_id = mia.asset_id
JOIN albums al ON al.album_id = aa.album_id AND al.user_id = emi.owner_id
WHERE emi.event_id = sqlc.arg(event_id) AND emi.owner_id = sqlc.arg(owner_id)
GROUP BY al.album_id ORDER BY al.album_id;
