-- The table of the settings unit (DESIGN 6.3): the one row of the system
-- settings other than geocoding (place_geocoding is place's). An absent row
-- reads as the baseline's seeded row (settings.Seed), so no migration inserts
-- one; the first PATCH writes it. The API key is kept sealed (llm_api_key_sealed,
-- NULL when none) and the flag says whether one is stored. Times are INTEGER
-- microseconds UTC.

CREATE TABLE settings (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    llm_agent_enabled INTEGER NOT NULL DEFAULT 0 CHECK (llm_agent_enabled IN (0, 1)),
    -- The eight providers of llm.Providers (INV-65), or none.
    llm_provider TEXT NOT NULL DEFAULT '' CHECK (llm_provider IN ('', 'ark', 'openai', 'deepseek', 'ollama', 'claude', 'gemini', 'qwen', 'openrouter')),
    llm_model_name TEXT NOT NULL DEFAULT '',
    llm_base_url TEXT NOT NULL DEFAULT '',
    llm_api_key_sealed BLOB,
    llm_api_key_configured INTEGER NOT NULL DEFAULT 0 CHECK (llm_api_key_configured IN (0, 1)),
    ml_semantic_enabled INTEGER NOT NULL DEFAULT 0 CHECK (ml_semantic_enabled IN (0, 1)),
    ml_bioclip_enabled INTEGER NOT NULL DEFAULT 0 CHECK (ml_bioclip_enabled IN (0, 1)),
    ml_ocr_enabled INTEGER NOT NULL DEFAULT 0 CHECK (ml_ocr_enabled IN (0, 1)),
    ml_face_enabled INTEGER NOT NULL DEFAULT 0 CHECK (ml_face_enabled IN (0, 1)),
    ml_video_semantic_enabled INTEGER NOT NULL DEFAULT 0 CHECK (ml_video_semantic_enabled IN (0, 1)),
    ml_video_max_frames INTEGER NOT NULL DEFAULT 8 CHECK (ml_video_max_frames BETWEEN 1 AND 32),
    ml_video_long_threshold_seconds INTEGER NOT NULL DEFAULT 300 CHECK (ml_video_long_threshold_seconds BETWEEN 30 AND 3600),
    ml_video_scene_threshold REAL NOT NULL DEFAULT 0.4 CHECK (ml_video_scene_threshold BETWEEN 0.05 AND 0.95),
    backup_enabled INTEGER NOT NULL DEFAULT 1 CHECK (backup_enabled IN (0, 1)),
    backup_interval_hours INTEGER NOT NULL DEFAULT 24 CHECK (backup_interval_hours BETWEEN 1 AND 720),
    backup_keep_last INTEGER NOT NULL DEFAULT 14 CHECK (backup_keep_last BETWEEN 1 AND 365),
    -- Whether anyone who reaches the server may register an account.
    registration_open INTEGER NOT NULL DEFAULT 0 CHECK (registration_open IN (0, 1)),
    -- Whether the server joins a tailnet and serves there too.
    tailscale_enabled INTEGER NOT NULL DEFAULT 0 CHECK (tailscale_enabled IN (0, 1)),
    updated_at INTEGER NOT NULL,
    updated_by INTEGER REFERENCES users(user_id) ON DELETE NO ACTION,
    CHECK ((llm_api_key_sealed IS NOT NULL) = (llm_api_key_configured = 1))
) STRICT;
