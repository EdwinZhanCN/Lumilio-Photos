-- The table of the setup unit (DESIGN 6.3): the one row that holds the
-- bootstrap phase of the catalog (machine bootstrap-phase). The row is written
-- by the start-up reconcile or the Primary's creation (setup/store.SystemState,
-- amendment 506), never by a migration: no row is `fresh`, and the library
-- identity is made from the id source when the row is first written, so the
-- schema holds no random value. Times are INTEGER
-- microseconds UTC.

CREATE TABLE system_state (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    library_id TEXT NOT NULL UNIQUE CHECK (length(library_id) = 32 AND library_id = lower(library_id)),
    bootstrap_phase TEXT NOT NULL DEFAULT 'fresh'
        CHECK (bootstrap_phase IN ('fresh', 'catalog_ready', 'admin_created', 'ready')),
    updated_at INTEGER NOT NULL
) STRICT;
