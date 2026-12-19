-- The static statements of the agent store (DESIGN 6.2, amendment 482). Each
-- block is named after the store function that runs it; the old statement it
-- ports is named in its comment (legacy: catalog/repo/queries/agent.sql, AQ;
-- agent/core/agent_service.go, AS; agent/core/effect_runtime.go, ER). The
-- authorization of a membership reads json_each and stays in membership.go.

-- name: GetThread :one
-- A thread of a user (getThread; legacy GetAgentThread, AQ:37-39).
SELECT thread_id, checkpoint_key, mode, context_bindings, mention_bindings, policy_version, status,
	active_run_id, created_at, updated_at
	FROM agent_threads WHERE user_id = ?1 AND thread_id = ?2;

-- name: CreateThread :exec
-- The insert of a thread, active with no run (Threads.Ensure, agent-thread-status
-- (none) x U; legacy UpsertAgentThread's insert, AQ:17-26).
INSERT INTO agent_threads (user_id, thread_id, checkpoint_key, mode, context_bindings, mention_bindings,
		policy_version, status, created_at, updated_at)
	VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, 'active', ?8, ?8);

-- name: RewriteThread :exec
-- The mode and bindings of a thread while no run is bound (Threads.Ensure,
-- agent-thread-mode S and M; legacy UpsertAgentThread's update, AQ:27-34).
UPDATE agent_threads SET mode = ?3, context_bindings = ?4, mention_bindings = ?5, policy_version = ?6,
		checkpoint_key = ?7, updated_at = ?8
	WHERE user_id = ?1 AND thread_id = ?2 AND active_run_id IS NULL;

-- name: GetRun :one
-- A run of a user's thread (getRun; legacy GetAgentRun, AQ:63-65).
SELECT run_id, status, activation_state, cancel_requested_at, started_at, finished_at, created_at, updated_at
	FROM agent_runs WHERE run_id = ?1 AND user_id = ?2 AND thread_id = ?3;

-- name: ThreadHasActiveRun :one
-- Whether the thread has a run idx_agent_runs_one_active_thread covers, which
-- refuses a second ordinary insert (Runs.Begin, agent-run (none) x N create).
-- column live: bool
SELECT EXISTS (SELECT 1 FROM agent_runs
	WHERE user_id = ?1 AND thread_id = ?2 AND activation_state = 'active'
	  AND status IN ('running', 'cancel_requested', 'awaiting_confirmation')) AS live;

-- name: CreateRun :exec
-- The insert of a run with the states DecideCreateRun stepped from (none)
-- (insertRun; legacy CreateAgentRun, AQ:41-49, and CreatePreparedAgentRun,
-- AQ:51-61).
INSERT INTO agent_runs (run_id, user_id, thread_id, status, activation_state, started_at, created_at, updated_at)
	VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?6, ?6);

-- name: BindRun :exec
-- A new run takes the thread (Runs.Begin, agent-thread-status B; legacy
-- bindRun, AS:231-243).
UPDATE agent_threads SET active_run_id = ?3, status = 'active', updated_at = ?4
	WHERE user_id = ?1 AND thread_id = ?2 AND active_run_id IS NULL;

-- name: ConsumeAwaitingRun :exec
-- The awaiting run a resume consumes, with the states agent.DecideResume
-- stepped (Runs.Activate, agent-run G and agent-run-activation finish-terminal;
-- legacy transitionAwaitingRun, AS:254-262).
UPDATE agent_runs SET status = sqlc.arg(status), activation_state = sqlc.arg(activation_state),
		finished_at = COALESCE(finished_at, sqlc.arg(updated_at)), updated_at = sqlc.arg(updated_at)
	WHERE run_id = sqlc.arg(run_id) AND user_id = sqlc.arg(user_id) AND thread_id = sqlc.arg(thread_id);

-- name: ActivatePreparedRun :exec
-- The prepared run a resume activates, with the state agent.DecideResume
-- stepped (Runs.Activate, agent-run-activation activate; legacy
-- transitionAwaitingRun, AS:269-272).
UPDATE agent_runs SET activation_state = ?4, updated_at = ?5
	WHERE run_id = ?1 AND user_id = ?2 AND thread_id = ?3;

-- name: SwapThreadRun :exec
-- The thread's run moves to the activated one (Runs.Activate,
-- agent-thread-status R; legacy transitionAwaitingRun, AS:283-286).
UPDATE agent_threads SET active_run_id = sqlc.arg(next_run_id), status = 'active', updated_at = sqlc.arg(updated_at)
	WHERE user_id = sqlc.arg(user_id) AND thread_id = sqlc.arg(thread_id) AND active_run_id = sqlc.arg(old_run_id);

-- name: RequestRunCancel :exec
-- The write of a cancel on a live run (Runs.RequestCancel, agent-run D;
-- legacy RequestAgentRunCancel, AQ:67-76).
UPDATE agent_runs SET status = ?4, cancel_requested_at = COALESCE(cancel_requested_at, ?5), updated_at = ?5
	WHERE run_id = ?1 AND user_id = ?2 AND thread_id = ?3;

-- name: RunCommittedEffect :one
-- Whether the run committed an effect, read by the finish transaction
-- (finish; legacy AgentRunHasCommittedEffect, AQ:244-252).
-- column committed: bool
SELECT EXISTS (SELECT 1 FROM agent_pending_effects
	WHERE user_id = ?1 AND thread_id = ?2 AND executing_run_id = ?3 AND status = 'committed') AS committed;

-- name: CheckpointExists :one
-- Whether the thread's checkpoint exists, read by the finish transaction
-- (finish; DESIGN 6.3, amendment 517).
-- column present: bool
SELECT EXISTS (SELECT 1 FROM agent_checkpoints WHERE id = ?1) AS present;

-- name: FinishRun :exec
-- The run's status and activation as the finish decided (finish; legacy
-- FinishAgentRun, AQ:78-94). A NULL finished_at leaves the column as it is.
UPDATE agent_runs SET status = sqlc.arg(status), activation_state = sqlc.arg(activation_state),
		finished_at = COALESCE(finished_at, sqlc.arg(finished_at)), updated_at = sqlc.arg(updated_at)
	WHERE run_id = sqlc.arg(run_id) AND user_id = sqlc.arg(user_id) AND thread_id = sqlc.arg(thread_id)
	  AND status NOT IN ('cancelled', 'completed', 'failed');

-- name: FinishThread :exec
-- The thread follows the run it is bound to (finish; legacy FinishAgentThread,
-- AQ:96-111).
-- param bound_run_id: *string
UPDATE agent_threads SET status = sqlc.arg(status), active_run_id = sqlc.arg(bound_run_id), updated_at = sqlc.arg(updated_at)
	WHERE user_id = sqlc.arg(user_id) AND thread_id = sqlc.arg(thread_id) AND active_run_id = sqlc.arg(run_id);

-- name: DeleteCheckpoint :exec
-- A thread's checkpoint goes (finish, agent-checkpoint D or X; legacy
-- DeleteCheckpoint, AQ:13-15).
DELETE FROM agent_checkpoints WHERE id = ?1;

-- name: ThreadEffectStatuses :many
-- Every effect of a thread with its status, which a cancelled finish steps
-- through agent-pending-effect L (finish; legacy CancelPendingAgentEffects,
-- AQ:254-257, read row by row).
SELECT effect_id, status FROM agent_pending_effects WHERE user_id = ?1 AND thread_id = ?2
	ORDER BY created_at, effect_id;

-- name: SetEffectStatus :exec
-- An effect takes the status agent-pending-effect L stepped it to (finish;
-- legacy CancelPendingAgentEffects, AQ:254-257).
UPDATE agent_pending_effects SET status = ?4, updated_at = ?5
	WHERE effect_id = ?1 AND user_id = ?2 AND thread_id = ?3;

-- name: ReleaseRef :exec
-- One ref of a thread is released (finish, agent-ref R; legacy
-- ReleaseAgentThreadRefs, AQ:176-181, row by row).
UPDATE agent_refs SET last_accessed_at = ?4, expires_at = ?5 WHERE user_id = ?1 AND thread_id = ?2 AND ref_id = ?3;

-- name: LeftRuns :many
-- The runs a dead process left, in creation order (Runs.Left).
SELECT user_id, thread_id, run_id, status FROM agent_runs
	WHERE status IN ('running', 'cancel_requested') ORDER BY created_at, run_id;

-- name: GetCheckpoint :one
-- The checkpoint under a key (Checkpoints.Get; legacy GetCheckpoint, AQ:1-3).
SELECT data FROM agent_checkpoints WHERE id = ?1;

-- name: PutCheckpoint :exec
-- The checkpoint under a key, replacing any (Checkpoints.Put, agent-checkpoint I; legacy
-- UpsertCheckpoint, AQ:5-11).
INSERT INTO agent_checkpoints (id, data, updated_at) VALUES (?1, ?2, ?3)
	ON CONFLICT (id) DO UPDATE SET data = excluded.data, updated_at = excluded.updated_at;

-- name: GetEffect :one
-- An effect of a user's thread (getEffect; legacy
-- GetPendingAgentEffectForUpdate, AQ:210-213).
SELECT effect_id, initiating_run_id, executing_run_id, tool_name, effect_class, policy_version,
	membership_snapshot, payload, target, idempotency_key, status, receipt, created_at, committed_at, updated_at
	FROM agent_pending_effects WHERE effect_id = ?1 AND user_id = ?2 AND thread_id = ?3;

-- name: EffectByKey :one
-- The effect an idempotency key names, if any (Effects.Prepare: C prepare or P
-- prepare-dup; legacy CreatePendingAgentEffect's conflict target, AQ:194-208).
SELECT effect_id, status FROM agent_pending_effects WHERE idempotency_key = ?1 AND user_id = ?2;

-- name: InsertEffect :exec
-- The insert of a pending effect (Effects.Prepare, (none) x C prepare; legacy
-- CreatePendingAgentEffect, AQ:194-206).
INSERT INTO agent_pending_effects (effect_id, user_id, thread_id, initiating_run_id, tool_name, effect_class,
		policy_version, membership_snapshot, payload, target, idempotency_key, status, created_at, updated_at)
	VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10, ?11, ?12, ?13, ?13);

-- name: TouchEffect :exec
-- The same Prepare again moves only updated_at (Effects.Prepare, P
-- prepare-dup; legacy CreatePendingAgentEffect's conflict branch, AQ:207).
UPDATE agent_pending_effects SET updated_at = ?2 WHERE effect_id = ?1;

-- name: RejectEffect :exec
-- A pending effect is rejected with its receipt (Effects.Reject, J; legacy
-- UpdatePendingAgentEffect with status rejected, AQ:215-224, ER:131-136).
UPDATE agent_pending_effects SET status = 'rejected', receipt = ?4, updated_at = ?5
	WHERE effect_id = ?1 AND user_id = ?2 AND thread_id = ?3;

-- name: BindExecutingRun :execrows
-- The executing run is bound to a pending effect (Effects.Commit; legacy
-- BindPendingAgentEffectExecutingRun, AQ:226-242, ER:169-176).
UPDATE agent_pending_effects SET executing_run_id = sqlc.arg(run_id), updated_at = sqlc.arg(updated_at)
	WHERE agent_pending_effects.effect_id = sqlc.arg(effect_id) AND agent_pending_effects.user_id = sqlc.arg(user_id)
	  AND agent_pending_effects.thread_id = sqlc.arg(thread_id) AND agent_pending_effects.status = 'pending'
	  AND agent_pending_effects.executing_run_id IS NULL
	  AND EXISTS (SELECT 1 FROM agent_runs r WHERE r.run_id = sqlc.arg(run_id)
	    AND r.user_id = agent_pending_effects.user_id AND r.thread_id = agent_pending_effects.thread_id);

-- name: CommitEffect :exec
-- The receipt of a committed effect (Effects.Commit, K; legacy
-- UpdatePendingAgentEffect with status committed, AQ:215-224, ER:294-297).
UPDATE agent_pending_effects SET status = 'committed', receipt = ?4,
		committed_at = COALESCE(committed_at, ?5), updated_at = ?5
	WHERE effect_id = ?1 AND user_id = ?2 AND thread_id = ?3;

-- name: GetRef :one
-- A visible ref of a user's thread: unexpired at now, or its thread is active
-- or awaiting confirmation (getRef; legacy GetAgentRef, AQ:127-141).
SELECT r.ref_id, r.sequence, r.plan, r.asset_ids, r.summary, r.truncated, r.created_at, r.last_accessed_at
	FROM agent_refs r
	WHERE r.user_id = sqlc.arg(user_id) AND r.thread_id = sqlc.arg(thread_id) AND r.ref_id = sqlc.arg(ref_id)
	  AND (r.expires_at > sqlc.arg(now) OR EXISTS (SELECT 1 FROM agent_threads t
	    WHERE t.user_id = r.user_id AND t.thread_id = r.thread_id AND t.status IN ('active', 'awaiting_confirmation')));

-- name: ListRefs :many
-- The visible refs of a user's thread in creation order, two rows of one
-- sequence by ref id (Refs.List; legacy ListAgentRefs, AQ:143-157; DESIGN 6.4,
-- amendment 553).
SELECT r.ref_id, r.sequence, r.plan, r.asset_ids, r.summary, r.truncated, r.created_at, r.last_accessed_at
	FROM agent_refs r
	WHERE r.user_id = sqlc.arg(user_id) AND r.thread_id = sqlc.arg(thread_id)
	  AND (r.expires_at > sqlc.arg(now) OR EXISTS (SELECT 1 FROM agent_threads t
	    WHERE t.user_id = r.user_id AND t.thread_id = r.thread_id AND t.status IN ('active', 'awaiting_confirmation')))
	ORDER BY r.sequence, r.ref_id;

-- name: ThreadRefExpiries :many
-- Every row of a thread's refs with its expiry, which a create's purge steps
-- (Refs.Create, agent-ref P purge-expired, amendment 518) and a finish's
-- release or delete steps (finish, agent-ref R and D).
SELECT ref_id, expires_at FROM agent_refs WHERE user_id = ?1 AND thread_id = ?2 ORDER BY sequence;

-- name: DeleteRef :exec
-- One ref of a thread goes (Refs.Create: P purge-expired and T trim; legacy
-- TrimAgentThreadRefs, AQ:159-170; finish: D delete-scope, legacy
-- DeleteAgentThreadRefs, AQ:172-174, row by row).
DELETE FROM agent_refs WHERE user_id = ?1 AND thread_id = ?2 AND ref_id = ?3;

-- name: NextRefSequence :one
-- The sequence an unseeded create takes: one more than the largest of the
-- thread's rows after the purge, the old lazy reload of the counter
-- (Refs.Create; ref/store.go:112-114, :308; amendments 518, 553).
-- column next_sequence: int64
SELECT COALESCE(MAX(sequence), 0) + 1 AS next_sequence FROM agent_refs WHERE user_id = ?1 AND thread_id = ?2;

-- name: RefExpiry :one
-- The expiry of one row of a thread, visible or not: the state a create steps
-- through C when its ref id names a row (Refs.Create, amendment 553).
SELECT expires_at FROM agent_refs WHERE user_id = ?1 AND thread_id = ?2 AND ref_id = ?3;

-- name: InsertRef :exec
-- The write of a created ref (Refs.Create, C; legacy UpsertAgentRef,
-- AQ:113-125): a new row, or on a same-id collision of a seeded sequence the
-- old upsert, which keeps created_at and sequence (amendment 553).
INSERT INTO agent_refs (user_id, thread_id, ref_id, sequence, plan, asset_ids, summary, truncated,
		created_at, last_accessed_at, expires_at)
	VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?9, ?10)
	ON CONFLICT (user_id, thread_id, ref_id) DO UPDATE SET plan = excluded.plan, asset_ids = excluded.asset_ids,
		summary = excluded.summary, truncated = excluded.truncated, last_accessed_at = excluded.last_accessed_at,
		expires_at = excluded.expires_at;

-- name: RefsPastCap :many
-- The thread's refs past the cap, least recently used first out (Refs.Create,
-- T trim; legacy TrimAgentThreadRefs, AQ:159-170).
SELECT ref_id, expires_at FROM agent_refs WHERE user_id = sqlc.arg(user_id) AND thread_id = sqlc.arg(thread_id)
	ORDER BY last_accessed_at DESC, sequence DESC LIMIT -1 OFFSET sqlc.arg(keep);

-- name: SweepRefs :execrows
-- The janitor's delete of expired refs of threads that are neither active nor
-- awaiting confirmation (Refs.Sweep, S; legacy DeleteExpiredAgentRefs,
-- AQ:183-192). The only parameter is outside the NOT EXISTS.
DELETE FROM agent_refs WHERE expires_at <= ?1 AND NOT EXISTS (
	SELECT 1 FROM agent_threads t WHERE t.user_id = agent_refs.user_id AND t.thread_id = agent_refs.thread_id
	  AND t.status IN ('active', 'awaiting_confirmation'));

-- name: GetPin :one
-- A pin of a user (getPin; legacy GetAgentPin, agent_pins.sql:19-21).
SELECT pin_id, title, widget, mode, plan, summary, asset_ids, truncated, layout_x, layout_y, layout_w, layout_h,
	created_at, updated_at, last_successful_refresh_at
	FROM agent_pins WHERE pin_id = ?1 AND user_id = ?2;

-- name: ListPins :many
-- A user's pins in creation order (Pins.List; legacy ListAgentPins, agent_pins.sql:14-17).
SELECT pin_id, title, widget, mode, plan, summary, asset_ids, truncated, layout_x, layout_y, layout_w, layout_h,
	created_at, updated_at, last_successful_refresh_at
	FROM agent_pins WHERE user_id = ?1 ORDER BY created_at ASC, pin_id;

-- name: InsertPin :exec
-- The insert of a pin copied from a ref (Pins.Create; legacy CreateAgentPin, agent_pins.sql:1-12).
INSERT INTO agent_pins (pin_id, user_id, title, widget, mode, plan, summary, asset_ids, truncated,
		layout_x, layout_y, layout_w, layout_h, created_at, updated_at)
	VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10, ?11, ?12, ?13, ?14, ?14);

-- name: UpdatePinLayout :exec
-- A pin's grid cell (Pins.UpdateLayout; legacy UpdateAgentPinLayout, agent_pins.sql:29-33).
UPDATE agent_pins SET layout_x = ?4, layout_y = ?5, layout_w = ?6, layout_h = ?7, updated_at = ?3
	WHERE pin_id = ?1 AND user_id = ?2;

-- name: UpdatePinTitle :exec
-- A pin's title (Pins.UpdateTitle; legacy UpdateAgentPinTitle, agent_pins.sql:35-38).
UPDATE agent_pins SET title = ?4, updated_at = ?3 WHERE pin_id = ?1 AND user_id = ?2;

-- name: UpdatePinWidget :exec
-- A pin's view (Pins.UpdateWidget; legacy UpdateAgentPinWidget, agent_pins.sql:40-43).
UPDATE agent_pins SET widget = ?4, updated_at = ?3 WHERE pin_id = ?1 AND user_id = ?2;

-- name: TouchPinRefresh :exec
-- The last live replay of a pin that worked (Pins.Refreshed; legacy
-- TouchAgentPinLiveRefresh, agent_pins.sql:23-27).
UPDATE agent_pins SET last_successful_refresh_at = ?4, updated_at = ?3 WHERE pin_id = ?1 AND user_id = ?2;

-- name: DeletePin :exec
-- A pin goes (Pins.Delete; legacy DeleteAgentPin, agent_pins.sql:45-46).
DELETE FROM agent_pins WHERE pin_id = ?1 AND user_id = ?2;
