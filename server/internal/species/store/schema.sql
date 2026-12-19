-- The table of the species unit (DESIGN 5.4, 6.3): the species labels the
-- classifier gave an Asset that is in a bio album, and the full-text index
-- over the labels. Times are INTEGER microseconds UTC; the Asset identifier
-- is lower-case UUID text. The reference to assets is a follower of the
-- earlier unit (followers.tsv, DESIGN 6.3 form A): a purge of an Asset removes
-- its predictions. The triggers species_search_fts_* keep the index that a
-- cascade changes (followers.tsv, intra-unit derived state).

CREATE TABLE species_predictions (
    prediction_id INTEGER PRIMARY KEY,
    asset_id TEXT NOT NULL REFERENCES assets(asset_id) ON DELETE CASCADE,
    label TEXT NOT NULL,
    score REAL NOT NULL CHECK (score BETWEEN 0 AND 1),
    created_at INTEGER NOT NULL,
    UNIQUE (asset_id, label)
) STRICT;

CREATE VIRTUAL TABLE species_search_fts USING fts5(
    label,
    content = 'species_predictions',
    content_rowid = 'rowid',
    tokenize = 'trigram'
);

CREATE INDEX idx_species_predictions_asset_id ON species_predictions (asset_id);

CREATE INDEX idx_species_predictions_label ON species_predictions (label);

CREATE INDEX idx_species_predictions_label_asset_score
    ON species_predictions (label, asset_id, score DESC) WHERE score >= 0.5;

CREATE INDEX idx_species_predictions_label_score ON species_predictions (label, score DESC);

CREATE INDEX idx_species_predictions_score ON species_predictions (score DESC);

CREATE TRIGGER species_search_fts_delete AFTER DELETE ON species_predictions BEGIN
    INSERT INTO species_search_fts (species_search_fts, rowid, label)
    VALUES ('delete', old.rowid, old.label);
END;

CREATE TRIGGER species_search_fts_insert AFTER INSERT ON species_predictions BEGIN
    INSERT INTO species_search_fts (rowid, label) VALUES (new.rowid, new.label);
END;

CREATE TRIGGER species_search_fts_update AFTER UPDATE OF label ON species_predictions BEGIN
    INSERT INTO species_search_fts (species_search_fts, rowid, label)
    VALUES ('delete', old.rowid, old.label);
    INSERT INTO species_search_fts (rowid, label) VALUES (new.rowid, new.label);
END;
