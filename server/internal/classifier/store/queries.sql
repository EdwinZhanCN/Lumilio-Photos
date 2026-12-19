-- The static statements of the classifier store (DESIGN 6.2, amendment 482).
-- Each block is named after the store function that runs it.

-- name: EnabledDefinitions :many
-- The enabled definitions, prototype or not, by id (Definitions.Enabled;
-- legacy: loadDefinitions(false), classifier.go:370-382).
SELECT id, slug, display_name, tag_name, category, positive_prompts, negative_prompts,
       threshold, enabled, positive_prototype, negative_prototype,
       prototype_model, prototype_dimensions
FROM classifier_definitions
WHERE enabled = 1
ORDER BY id;

-- name: ScoredDefinitions :many
-- The enabled definitions with a positive prototype, by id: the set an image
-- vector is scored against (Definitions.Scored; legacy: loadDefinitions(true)).
SELECT id, slug, display_name, tag_name, category, positive_prompts, negative_prompts,
       threshold, enabled, positive_prototype, negative_prototype,
       prototype_model, prototype_dimensions
FROM classifier_definitions
WHERE enabled = 1 AND positive_prototype IS NOT NULL
ORDER BY id;

-- name: SavePrototypes :exec
-- The prototype columns of one definition, by id, with no fence
-- (Definitions.SavePrototypes; legacy: savePrototypes, classifier.go:426-446).
UPDATE classifier_definitions
SET positive_prototype = sqlc.arg(positive_prototype),
    negative_prototype = sqlc.arg(negative_prototype),
    prototype_model = sqlc.arg(prototype_model),
    prototype_dimensions = sqlc.arg(prototype_dimensions),
    prototype_built_at = sqlc.arg(built_at),
    updated_at = sqlc.arg(built_at)
WHERE id = sqlc.arg(id);

-- name: PreviewFrames :many
-- Every search vector of an active Asset in one space that the scope sees
-- (NULL owner_id: every owner's): the rows the preview scores (Frames.Active;
-- legacy: the scored CTE of Preview, classifier.go:298-314, which scored them
-- in SQL).
-- param owner_id: *int64
SELECT e.asset_id, e.vector
FROM search_embeddings e
JOIN assets a ON a.asset_id = e.asset_id
WHERE e.space_id = sqlc.arg(space_id) AND a.lifecycle_state = 'active'
	AND (sqlc.arg(owner_id) IS NULL OR a.owner_id = sqlc.arg(owner_id));
