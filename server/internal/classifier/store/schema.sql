-- The table of the classifier unit (DESIGN 12 "The zero-shot tags", amendment
-- 565): the zero-shot classifier definitions, smart-album recipes whose prompts
-- are embedded into prototype vectors. Its columns, CHECKs, defaults and index
-- are the old ones (legacy: server/migrations/000001_storage_baseline.up.sql:
-- 361-378, :1750). Times are INTEGER microseconds UTC. The table has no
-- machine (no state column), no reference and no trigger; its one writer is
-- store.Definitions, whose one write replaces the prototype columns of a row.
-- Nothing deletes a definition and no route writes or reads the table.

CREATE TABLE classifier_definitions (
    id INTEGER PRIMARY KEY,
    slug TEXT NOT NULL UNIQUE,
    display_name TEXT NOT NULL,
    tag_name TEXT NOT NULL,
    category TEXT NOT NULL DEFAULT 'smart_album',
    positive_prompts TEXT NOT NULL CHECK (json_valid(positive_prompts) AND json_type(positive_prompts) = 'array'), -- go:db.Strings
    negative_prompts TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(negative_prompts) AND json_type(negative_prompts) = 'array'), -- go:db.Strings
    threshold REAL NOT NULL DEFAULT 0,
    enabled INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
    positive_prototype BLOB, -- go:db.Vector
    negative_prototype BLOB, -- go:db.Vector
    prototype_model TEXT,
    prototype_dimensions INTEGER,
    prototype_built_at INTEGER,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
) STRICT;

CREATE INDEX idx_classifier_definitions_enabled ON classifier_definitions (enabled);

-- The three seed definitions, word for word (legacy: :2749-2772), created and
-- updated at 0.
INSERT INTO classifier_definitions (
    slug, display_name, tag_name, category, positive_prompts, negative_prompts,
    threshold, created_at, updated_at
) VALUES
(
    'documents', 'Documents', 'document', 'smart_album',
    '["a scanned document","a photo of a page of text","a document or paperwork","a page from a book or contract","an official form or letter"]',
    '["a receipt or invoice","a natural scene photograph","a photo of people","a drawing or illustration"]',
    0.03, 0, 0
),
(
    'receipts', 'Receipts', 'receipt', 'smart_album',
    '["a receipt","a store receipt","a restaurant receipt","a photo of an invoice","a bill or purchase receipt"]',
    '["a page from a book or contract","an official form or letter","a natural scene photograph","a photo of people"]',
    0.03, 0, 0
),
(
    'illustration', 'Illustration', 'illustration', 'smart_album',
    '["a digital illustration","a drawing or artwork","a cartoon or anime image","a painting","computer generated art","a comic book page","a manga page with text and speech bubbles","a comic panel with dialogue","an illustrated story page","a screenshot of a digital comic"]',
    '["a real photograph","a photo taken with a camera","a natural scene photograph","a photo of people"]',
    0.03, 0, 0
);
