-- The tables of the search unit (DESIGN 5.4, 6.3): the vector spaces and the
-- vectors stored in them, the aesthetic scores, the OCR results and the OCR
-- text index's outbox and pass, the rebuild requests and the filename full-text
-- projection. Times are INTEGER microseconds UTC; identifiers of Assets and
-- Repositories are lower-case UUID text. The references to assets, receipts and
-- repositories are followers of the earlier units (followers.tsv, DESIGN 6.3
-- form A): a purge of an Asset removes its vectors, scores and OCR result, a
-- removed Repository removes the rebuild requests scoped to it, and a receipt
-- takes its request row with it.
--
-- search_embeddings holds the vectors; search_embeddings_vec is the Vec1 index
-- (internal/catalog/vec1ext) of those of the canonical length (768 float32s,
-- 3072 bytes; a Vec1 table holds one length), kept equal to them by the
-- triggers below, with the space, owner, lifecycle state and type of each
-- vector's Asset as the columns a nearest-neighbour query filters on.
-- Distances are vec1_l2_distance over the BLOBs of search_embeddings.
--
-- asset_reindex_requests is the state of asset-reindex-request,
-- ocr_index_outbox and ocr_index_metadata of ocr-index-outbox,
-- ocr_projection_pipeline_state of ocr-projection-pass and
-- semantic_vector_index_state of semantic-vector-index; each is written only
-- by the type of this package that DESIGN 5.4 names, along a cell of its table.
-- ocr_index_metadata and ocr_index_outbox have no reference to assets: a purged
-- Asset's rows outlive it, which is how the index withdraws its document.

CREATE TABLE embedding_spaces (
    id INTEGER PRIMARY KEY,
    embedding_type TEXT NOT NULL,
    model_id TEXT NOT NULL,
    dimensions INTEGER NOT NULL CHECK (dimensions > 0),
    distance_metric TEXT NOT NULL CHECK (distance_metric = 'l2'),
    search_enabled INTEGER NOT NULL DEFAULT 0 CHECK (search_enabled IN (0, 1)),
    is_default_search INTEGER NOT NULL DEFAULT 0 CHECK (is_default_search IN (0, 1)),
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
) STRICT;

CREATE TABLE embeddings (
    id INTEGER PRIMARY KEY,
    asset_id TEXT NOT NULL REFERENCES assets(asset_id) ON DELETE CASCADE,
    embedding_type TEXT NOT NULL,
    embedding_model TEXT NOT NULL,
    embedding_dimensions INTEGER NOT NULL CHECK (embedding_dimensions > 0),
    vector BLOB, -- go:db.Vector
    is_primary INTEGER NOT NULL DEFAULT 0 CHECK (is_primary IN (0, 1)),
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    space_id INTEGER NOT NULL REFERENCES embedding_spaces(id) ON DELETE RESTRICT,
    UNIQUE (asset_id, embedding_type, embedding_model)
) STRICT;

-- Photos have one row (frame_ts_ms IS NULL); videos have one row per frame.
CREATE TABLE search_embeddings (
    id INTEGER PRIMARY KEY,
    asset_id TEXT NOT NULL REFERENCES assets(asset_id) ON DELETE CASCADE,
    space_id INTEGER NOT NULL REFERENCES embedding_spaces(id) ON DELETE RESTRICT,
    frame_ts_ms INTEGER,
    vector BLOB NOT NULL, -- go:db.Vector
    model_id TEXT NOT NULL,
    created_at INTEGER NOT NULL
) STRICT;

CREATE TABLE asset_quality_scores (
    asset_id TEXT PRIMARY KEY REFERENCES assets(asset_id) ON DELETE CASCADE,
    score REAL NOT NULL CHECK (score BETWEEN 1 AND 10),
    model_version TEXT NOT NULL DEFAULT 'v1',
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
) STRICT;

CREATE TABLE ocr_results (
    asset_id TEXT PRIMARY KEY REFERENCES assets(asset_id) ON DELETE CASCADE,
    model_id TEXT NOT NULL,
    total_count INTEGER NOT NULL DEFAULT 0 CHECK (total_count >= 0),
    processing_time_ms INTEGER,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
) STRICT;

CREATE TABLE ocr_text_items (
    id INTEGER PRIMARY KEY,
    asset_id TEXT NOT NULL REFERENCES ocr_results(asset_id) ON DELETE CASCADE,
    text_content TEXT NOT NULL,
    confidence REAL NOT NULL CHECK (confidence BETWEEN 0 AND 1),
    bounding_box TEXT NOT NULL CHECK (json_valid(bounding_box)), -- go:db.JSON
    text_length INTEGER NOT NULL CHECK (text_length >= 0),
    area_pixels REAL,
    created_at INTEGER NOT NULL
) STRICT;

CREATE TABLE ocr_index_metadata (
    asset_id TEXT PRIMARY KEY
        CHECK (asset_id = lower(asset_id) AND length(asset_id) = 36),
    revision INTEGER NOT NULL CHECK (revision > 0),
    updated_at INTEGER NOT NULL
) STRICT;

CREATE TABLE ocr_index_outbox (
    asset_id TEXT PRIMARY KEY
        CHECK (asset_id = lower(asset_id) AND length(asset_id) = 36),
    revision INTEGER NOT NULL CHECK (revision > 0),
    updated_at INTEGER NOT NULL
) STRICT;

CREATE TABLE ocr_projection_pipeline_state (
    scope TEXT PRIMARY KEY CHECK (scope = 'all'),
    source_revision INTEGER NOT NULL CHECK (source_revision > 0),
    projection_version INTEGER NOT NULL CHECK (projection_version > 0),
    applied_revision INTEGER NOT NULL DEFAULT 0
        CHECK (applied_revision >= 0 AND applied_revision <= source_revision),
    cursor TEXT,
    terminal_error TEXT,
    updated_at INTEGER NOT NULL
) STRICT;

CREATE TABLE asset_reindex_requests (
    receipt_id TEXT PRIMARY KEY REFERENCES catalog_operation_receipts(receipt_id) ON DELETE CASCADE,
    repository_id TEXT REFERENCES repositories(repo_id) ON DELETE CASCADE,
    tasks TEXT NOT NULL CHECK (json_valid(tasks)), -- go:db.Strings
    page_limit INTEGER NOT NULL CHECK (page_limit BETWEEN 1 AND 500),
    cursor TEXT,
    missing_only INTEGER NOT NULL CHECK (missing_only IN (0, 1)),
    reset_semantic INTEGER NOT NULL CHECK (reset_semantic IN (0, 1)),
    priority INTEGER NOT NULL CHECK (priority BETWEEN 1 AND 3),
    requested_revision INTEGER NOT NULL DEFAULT 1 CHECK (requested_revision > 0),
    applied_revision INTEGER NOT NULL DEFAULT 0 CHECK (applied_revision BETWEEN 0 AND requested_revision),
    updated_at INTEGER NOT NULL
) STRICT;

-- The one row of the semantic index's bookkeeping: whether search_embeddings_vec
-- is a flat (exact) index or an ANN one trained on trained_row_count vectors,
-- how many vectors it holds (row_count follows search_embeddings by the
-- triggers below), and whether the size policy has a step due.
CREATE TABLE semantic_vector_index_state (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    mode TEXT NOT NULL CHECK (mode IN ('flat', 'ann')),
    row_count INTEGER NOT NULL DEFAULT 0 CHECK (row_count >= 0),
    trained_row_count INTEGER NOT NULL DEFAULT 0 CHECK (trained_row_count >= 0),
    rebuild_pending INTEGER NOT NULL DEFAULT 0 CHECK (rebuild_pending IN (0, 1)),
    config TEXT NOT NULL CHECK (json_valid(config)),
    updated_at INTEGER NOT NULL
) STRICT;

INSERT INTO semantic_vector_index_state (id, mode, row_count, trained_row_count, rebuild_pending, config, updated_at)
VALUES (1, 'flat', 0, 0, 0, '{"index":"flat","distance":"l2"}', 0);

CREATE VIRTUAL TABLE search_embeddings_vec USING vec1(
    embedding,
    space_id,
    owner_id,
    lifecycle_state,
    asset_type
);

-- An empty index starts flat; the rebuild also writes Vec1's own
-- configuration rows.
INSERT INTO search_embeddings_vec (cmd, arg) VALUES ('rebuild', '{"index":"flat","distance":"l2"}');

-- A write-only projection of the old schema: the trigram index of the file
-- names. No query reads it.
CREATE VIRTUAL TABLE asset_search_fts USING fts5(
    original_filename,
    content = 'assets',
    content_rowid = 'rowid',
    tokenize = 'trigram'
);

CREATE INDEX ocr_index_outbox_updated_at_idx ON ocr_index_outbox (updated_at, asset_id);
CREATE INDEX ocr_results_created_at_idx ON ocr_results (created_at);
CREATE INDEX ocr_results_model_id_idx ON ocr_results (model_id);
CREATE INDEX ocr_text_items_asset_id_idx ON ocr_text_items (asset_id);
CREATE INDEX ocr_text_items_confidence_idx ON ocr_text_items (confidence);
CREATE INDEX ocr_text_items_text_length_idx ON ocr_text_items (text_length);
CREATE INDEX search_embeddings_asset_idx ON search_embeddings (asset_id);
CREATE INDEX embeddings_asset_type_idx ON embeddings (asset_id, embedding_type);
CREATE INDEX embeddings_primary_idx ON embeddings (embedding_type, is_primary) WHERE is_primary = 1;
CREATE INDEX embeddings_space_primary_asset_idx ON embeddings (space_id, is_primary, asset_id);
CREATE INDEX embeddings_type_model_idx ON embeddings (embedding_type, embedding_model);
CREATE UNIQUE INDEX embedding_spaces_default_per_type_idx ON embedding_spaces (embedding_type) WHERE is_default_search = 1;
CREATE UNIQUE INDEX embedding_spaces_identity_idx ON embedding_spaces (embedding_type, model_id, dimensions, distance_metric);
CREATE UNIQUE INDEX embeddings_one_primary_per_asset_type_idx ON embeddings (asset_id, embedding_type) WHERE is_primary = 1;
CREATE UNIQUE INDEX search_embeddings_asset_frame_uniq ON search_embeddings (asset_id, frame_ts_ms) WHERE frame_ts_ms IS NOT NULL;
CREATE UNIQUE INDEX search_embeddings_asset_primary_uniq ON search_embeddings (asset_id) WHERE frame_ts_ms IS NULL;

-- The followers of `assets`. A lifecycle change re-publishes the Asset's OCR
-- document (event E2 of ocr-index-outbox).
CREATE TRIGGER ocr_index_follow_lifecycle
AFTER UPDATE OF lifecycle_state ON assets
WHEN old.lifecycle_state IS NOT new.lifecycle_state
BEGIN
    INSERT INTO ocr_index_metadata (asset_id, revision, updated_at)
    SELECT new.asset_id, 1, tx_now()
    WHERE EXISTS (SELECT 1 FROM ocr_results WHERE asset_id = new.asset_id)
    ON CONFLICT (asset_id) DO UPDATE SET
        revision = ocr_index_metadata.revision + 1,
        updated_at = excluded.updated_at;
    INSERT INTO ocr_index_outbox (asset_id, revision, updated_at)
    SELECT metadata.asset_id, metadata.revision, metadata.updated_at
    FROM ocr_index_metadata metadata
    WHERE metadata.asset_id = new.asset_id
      AND EXISTS (SELECT 1 FROM ocr_results WHERE asset_id = new.asset_id)
    ON CONFLICT (asset_id) DO UPDATE SET
        revision = excluded.revision,
        updated_at = excluded.updated_at;
END;

-- A purged Asset's published OCR document is withdrawn: the outbox writer
-- deletes the document of an Asset that no longer exists (event E7).
CREATE TRIGGER ocr_index_follow_asset_delete
AFTER DELETE ON assets
BEGIN
    UPDATE ocr_index_metadata
    SET revision = revision + 1, updated_at = tx_now()
    WHERE asset_id = old.asset_id;
    INSERT INTO ocr_index_outbox (asset_id, revision, updated_at)
    SELECT metadata.asset_id, metadata.revision, metadata.updated_at
    FROM ocr_index_metadata metadata
    WHERE metadata.asset_id = old.asset_id
    ON CONFLICT (asset_id) DO UPDATE SET
        revision = excluded.revision,
        updated_at = excluded.updated_at;
END;

CREATE TRIGGER asset_search_fts_delete AFTER DELETE ON assets BEGIN
    INSERT INTO asset_search_fts (asset_search_fts, rowid, original_filename)
    VALUES ('delete', old.rowid, old.original_filename);
END;

CREATE TRIGGER asset_search_fts_insert AFTER INSERT ON assets BEGIN
    INSERT INTO asset_search_fts (rowid, original_filename)
    VALUES (new.rowid, new.original_filename);
END;

CREATE TRIGGER asset_search_fts_update AFTER UPDATE OF original_filename ON assets BEGIN
    INSERT INTO asset_search_fts (asset_search_fts, rowid, original_filename)
    VALUES ('delete', old.rowid, old.original_filename);
    INSERT INTO asset_search_fts (rowid, original_filename)
    VALUES (new.rowid, new.original_filename);
END;

-- The count of an OCR result's items, which a cascade can change.
CREATE TRIGGER ocr_text_items_count_delete AFTER DELETE ON ocr_text_items BEGIN
    UPDATE ocr_results
    SET total_count = (SELECT count(*) FROM ocr_text_items WHERE asset_id = old.asset_id)
    WHERE asset_id = old.asset_id;
END;

CREATE TRIGGER ocr_text_items_count_insert AFTER INSERT ON ocr_text_items BEGIN
    UPDATE ocr_results
    SET total_count = (SELECT count(*) FROM ocr_text_items WHERE asset_id = new.asset_id)
    WHERE asset_id = new.asset_id;
END;

-- search_embeddings_vec follows search_embeddings, and the Asset columns it
-- filters on follow assets.
CREATE TRIGGER search_embeddings_vec_insert AFTER INSERT ON search_embeddings BEGIN
    INSERT INTO search_embeddings_vec (rowid, embedding, space_id, owner_id, lifecycle_state, asset_type)
    SELECT new.id, new.vector, new.space_id, asset.owner_id, asset.lifecycle_state, asset.type
    FROM assets asset
    WHERE asset.asset_id = new.asset_id AND length(new.vector) = 3072;
END;

CREATE TRIGGER search_embeddings_vec_delete AFTER DELETE ON search_embeddings BEGIN
    DELETE FROM search_embeddings_vec WHERE rowid = old.id;
END;

CREATE TRIGGER search_embeddings_vec_update
AFTER UPDATE OF vector, space_id, asset_id ON search_embeddings BEGIN
    DELETE FROM search_embeddings_vec WHERE rowid = old.id;
    INSERT INTO search_embeddings_vec (rowid, embedding, space_id, owner_id, lifecycle_state, asset_type)
    SELECT new.id, new.vector, new.space_id, asset.owner_id, asset.lifecycle_state, asset.type
    FROM assets asset
    WHERE asset.asset_id = new.asset_id AND length(new.vector) = 3072;
END;

CREATE TRIGGER search_embeddings_vec_follow_asset
AFTER UPDATE OF owner_id, lifecycle_state, type ON assets BEGIN
    DELETE FROM search_embeddings_vec
    WHERE rowid IN (SELECT id FROM search_embeddings WHERE asset_id = new.asset_id);
    INSERT INTO search_embeddings_vec (rowid, embedding, space_id, owner_id, lifecycle_state, asset_type)
    SELECT e.id, e.vector, e.space_id, new.owner_id, new.lifecycle_state, new.type
    FROM search_embeddings e
    WHERE e.asset_id = new.asset_id AND length(e.vector) = 3072;
END;

-- The vector index's population, which a cascade from assets changes (events
-- E1 and E2 of semantic-vector-index).
CREATE TRIGGER semantic_vector_index_count_delete AFTER DELETE ON search_embeddings BEGIN
    UPDATE semantic_vector_index_state
    SET row_count = max(row_count - 1, 0),
        rebuild_pending = CASE
            WHEN mode = 'ann' AND row_count - 1 < 5000 THEN 1
            WHEN mode = 'ann'
             AND trained_row_count > 0
             AND max(row_count - 1, 0) * 2 < trained_row_count THEN 1
            ELSE rebuild_pending
        END
    WHERE id = 1;
END;

CREATE TRIGGER semantic_vector_index_count_insert AFTER INSERT ON search_embeddings BEGIN
    UPDATE semantic_vector_index_state
    SET row_count = row_count + 1,
        rebuild_pending = CASE
            WHEN mode = 'flat' AND row_count + 1 >= 5000 THEN 1
            WHEN mode = 'ann'
             AND trained_row_count > 0
             AND row_count + 1 >= trained_row_count * 2 THEN 1
            ELSE rebuild_pending
        END
    WHERE id = 1;
END;
