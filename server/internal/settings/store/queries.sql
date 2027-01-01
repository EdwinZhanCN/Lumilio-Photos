-- name: GetSettings :one
-- The one row; no row is the seed (settings.Seed).
SELECT llm_agent_enabled, llm_provider, llm_model_name, llm_base_url, llm_api_key_sealed, llm_api_key_configured,
       ml_semantic_enabled, ml_bioclip_enabled, ml_ocr_enabled, ml_face_enabled, ml_video_semantic_enabled,
       ml_video_max_frames, ml_video_long_threshold_seconds, ml_video_scene_threshold,
       backup_enabled, backup_interval_hours, backup_keep_last, registration_open, tailscale_enabled, updated_at, updated_by
FROM settings WHERE id = 1;

-- name: PutSettings :exec
-- Writes the one row, the first PATCH included.
INSERT INTO settings (id, llm_agent_enabled, llm_provider, llm_model_name, llm_base_url, llm_api_key_sealed, llm_api_key_configured,
        ml_semantic_enabled, ml_bioclip_enabled, ml_ocr_enabled, ml_face_enabled, ml_video_semantic_enabled,
        ml_video_max_frames, ml_video_long_threshold_seconds, ml_video_scene_threshold,
        backup_enabled, backup_interval_hours, backup_keep_last, registration_open, tailscale_enabled, updated_at, updated_by)
    VALUES (1, ?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10, ?11, ?12, ?13, ?14, ?15, ?16, ?17, ?18, ?19, ?20, ?21)
    ON CONFLICT (id) DO UPDATE SET llm_agent_enabled = excluded.llm_agent_enabled, llm_provider = excluded.llm_provider,
        llm_model_name = excluded.llm_model_name, llm_base_url = excluded.llm_base_url,
        llm_api_key_sealed = excluded.llm_api_key_sealed, llm_api_key_configured = excluded.llm_api_key_configured,
        ml_semantic_enabled = excluded.ml_semantic_enabled, ml_bioclip_enabled = excluded.ml_bioclip_enabled,
        ml_ocr_enabled = excluded.ml_ocr_enabled, ml_face_enabled = excluded.ml_face_enabled,
        ml_video_semantic_enabled = excluded.ml_video_semantic_enabled, ml_video_max_frames = excluded.ml_video_max_frames,
        ml_video_long_threshold_seconds = excluded.ml_video_long_threshold_seconds, ml_video_scene_threshold = excluded.ml_video_scene_threshold,
        backup_enabled = excluded.backup_enabled, backup_interval_hours = excluded.backup_interval_hours,
        backup_keep_last = excluded.backup_keep_last, registration_open = excluded.registration_open, tailscale_enabled = excluded.tailscale_enabled,
        updated_at = excluded.updated_at, updated_by = excluded.updated_by;
