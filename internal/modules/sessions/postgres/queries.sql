-- name: CreateSession :exec
INSERT INTO agent_session (
    id, workspace_id, thread_root_id, owner_agent_id, name, unnamed,
    plan_id, work_item_id, project_id, status, previous_status,
    blocker_waiting_for, blocker_ref, goal, current_version, stale,
    handover_from_id, handover_to_id, handover_pending, created_at, updated_at
) VALUES (
    $1, $2, $3, $4, $5, $6,
    $7, $8, $9, $10, $11,
    $12, $13, $14, $15, $16,
    $17, $18, $19, $20, $21
);

-- name: UpdateSessionSummary :execrows
UPDATE agent_session SET
    name = $3,
    unnamed = $4,
    plan_id = $5,
    work_item_id = $6,
    project_id = $7,
    status = $8,
    previous_status = $9,
    blocker_waiting_for = $10,
    blocker_ref = $11,
    goal = $12,
    current_version = $13,
    stale = $14,
    handover_from_id = $15,
    handover_to_id = $16,
    handover_pending = $17,
    updated_at = $18
WHERE workspace_id = $1 AND id = $2;

-- name: GetSessionByID :one
SELECT * FROM agent_session
WHERE workspace_id = $1 AND id = $2;

-- name: GetOpenByThreadAndAgent :one
SELECT * FROM agent_session
WHERE workspace_id = $1 AND thread_root_id = $2 AND owner_agent_id = $3
  AND status NOT IN ('done', 'abandoned')
LIMIT 1;

-- name: GetLatestByThreadAndAgent :one
SELECT * FROM agent_session
WHERE workspace_id = $1 AND thread_root_id = $2 AND owner_agent_id = $3
ORDER BY updated_at DESC, created_at DESC
LIMIT 1;

-- name: GetOpenByName :one
SELECT * FROM agent_session
WHERE workspace_id = $1 AND name = $2
  AND status NOT IN ('done', 'abandoned')
LIMIT 1;

-- name: ListSessions :many
SELECT * FROM agent_session
WHERE workspace_id = $1
  AND (sqlc.narg('include_closed')::boolean IS TRUE OR sqlc.narg('status')::text IS NOT NULL OR status NOT IN ('done', 'abandoned'))
  AND (sqlc.narg('status')::text IS NULL OR status = sqlc.narg('status'))
  AND (sqlc.narg('agent_id')::uuid IS NULL OR owner_agent_id = sqlc.narg('agent_id'))
  AND (sqlc.narg('project_id')::uuid IS NULL OR project_id = sqlc.narg('project_id'))
  AND (sqlc.narg('plan_id')::uuid IS NULL OR plan_id = sqlc.narg('plan_id'))
ORDER BY
  CASE WHEN status = 'blocked' AND blocker_waiting_for LIKE '@%' THEN 0 ELSE 1 END,
  updated_at DESC,
  id DESC
LIMIT $2;

-- name: ListOpenByBlockerRef :many
SELECT * FROM agent_session
WHERE workspace_id = $1 AND blocker_ref = $2
  AND status NOT IN ('done', 'abandoned');

-- name: ListByThread :many
SELECT * FROM agent_session
WHERE workspace_id = $1 AND thread_root_id = $2
ORDER BY updated_at DESC, id DESC;

-- name: InsertStateVersion :exec
INSERT INTO agent_session_state_version (
    id, workspace_id, session_id, version, goal, status,
    progress, blocker, next, links, notes, run_id,
    updated_by_id, updated_by_handle, created_at
) VALUES (
    $1, $2, $3, $4, $5, $6,
    $7, $8, $9, $10, $11, $12,
    $13, $14, $15
);

-- name: GetLatestState :one
SELECT * FROM agent_session_state_version
WHERE workspace_id = $1 AND session_id = $2
ORDER BY version DESC
LIMIT 1;

-- name: ListStateVersions :many
SELECT * FROM agent_session_state_version
WHERE workspace_id = $1 AND session_id = $2
ORDER BY version ASC;

-- name: InsertLogEntry :exec
INSERT INTO agent_session_log_entry (
    id, workspace_id, session_id, seq, kind, decision,
    rationale, alternatives, refs, by_actor_id, by_label,
    promote, created_at
) VALUES (
    $1, $2, $3, $4, $5, $6,
    $7, $8, $9, $10, $11,
    $12, $13
);

-- name: ListLogEntries :many
SELECT
    e.*,
    p.state AS promo_state,
    p.promoted_decision_id AS promo_decision_id
FROM agent_session_log_entry e
LEFT JOIN agent_session_log_promotion p ON p.entry_id = e.id
WHERE e.workspace_id = $1 AND e.session_id = $2
  AND (sqlc.narg('since')::timestamptz IS NULL OR e.created_at >= sqlc.narg('since'))
ORDER BY e.seq ASC;

-- name: GetLogEntryByID :one
SELECT
    e.*,
    p.state AS promo_state,
    p.promoted_decision_id AS promo_decision_id
FROM agent_session_log_entry e
LEFT JOIN agent_session_log_promotion p ON p.entry_id = e.id
WHERE e.workspace_id = $1 AND e.id = $2;

-- name: CountLogEntries :one
SELECT count(*)::integer FROM agent_session_log_entry
WHERE workspace_id = $1 AND session_id = $2;

-- name: NextLogSeq :one
SELECT coalesce(max(seq), 0)::integer + 1 FROM agent_session_log_entry
WHERE workspace_id = $1 AND session_id = $2;

-- name: UpsertLogPromotion :exec
INSERT INTO agent_session_log_promotion (
    entry_id, workspace_id, state, promoted_decision_id, decided_by_id, decided_at
) VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (entry_id) DO UPDATE SET
    state = EXCLUDED.state,
    promoted_decision_id = EXCLUDED.promoted_decision_id,
    decided_by_id = EXCLUDED.decided_by_id,
    decided_at = EXCLUDED.decided_at;

-- name: InsertNameHistory :exec
INSERT INTO agent_session_name_history (
    id, workspace_id, session_id, old_name, new_name, changed_by_id, created_at
) VALUES ($1, $2, $3, $4, $5, $6, $7);

-- name: ListNameHistory :many
SELECT * FROM agent_session_name_history
WHERE workspace_id = $1 AND session_id = $2
ORDER BY created_at ASC;
