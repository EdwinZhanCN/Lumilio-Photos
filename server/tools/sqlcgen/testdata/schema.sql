CREATE TABLE notes (
    note_id TEXT PRIMARY KEY,
    owner_id INTEGER NOT NULL,
    body TEXT,
    tags TEXT NOT NULL DEFAULT '[]', -- go:db.Strings
    payload TEXT, -- go:db.JSON
    score REAL NOT NULL,
    pinned INTEGER NOT NULL DEFAULT 0,
    created_at INTEGER NOT NULL,
    seen_at INTEGER,
    expires_after INTEGER,
    retry_at INTEGER, -- go:int64
    thumb BLOB
) STRICT;
