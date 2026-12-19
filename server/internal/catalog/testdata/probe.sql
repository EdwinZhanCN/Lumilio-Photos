CREATE TABLE catalog_probe (
    id INTEGER PRIMARY KEY,
    v TEXT NOT NULL UNIQUE,
    at INTEGER,
    ident TEXT,
    payload BLOB
);
CREATE TABLE catalog_probe_child (
    id INTEGER PRIMARY KEY,
    probe_id INTEGER NOT NULL REFERENCES catalog_probe(id) ON DELETE CASCADE
);
CREATE TABLE catalog_probe_stamp (
    at INTEGER NOT NULL,
    ident TEXT NOT NULL
);
CREATE TRIGGER catalog_probe_stamp_on_insert AFTER INSERT ON catalog_probe
BEGIN
    INSERT INTO catalog_probe_stamp (at, ident) VALUES (tx_now(), tx_new_id());
END;
