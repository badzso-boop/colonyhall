-- name: InsertDeployRequest :exec
INSERT INTO deploy_request (
    id, workspace_id, project_id, environment_id, environment_name, kind, production, host_id,
    command_path, url, lease_name, ttl_minutes, secret_names, plan_id, work_item_id,
    git_ref, commit_sha, requested_by, state, approval_mode, approved_by, approved_at,
    decision_reason, run_id, lease_id, expires_at, exit_code, error_message,
    started_at, finished_at, stopped_at, teardown_pending, created_at, updated_at
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8,
    $9, $10, $11, $12, $13, $14, $15,
    $16, $17, $18, $19, $20, $21, $22,
    $23, $24, $25, $26, $27, $28,
    $29, $30, $31, $32, $33, $34
);

-- name: UpdateDeployRequest :execrows
UPDATE deploy_request SET
    commit_sha = $3,
    state = $4,
    approved_by = $5,
    approved_at = $6,
    decision_reason = $7,
    run_id = $8,
    lease_id = $9,
    expires_at = $10,
    exit_code = $11,
    error_message = $12,
    started_at = $13,
    finished_at = $14,
    stopped_at = $15,
    teardown_pending = $16,
    updated_at = $17
WHERE workspace_id = $1 AND id = $2;

-- name: GetDeployRequest :one
SELECT * FROM deploy_request WHERE workspace_id = $1 AND id = $2;

-- name: GetDeployRequestForUpdate :one
SELECT * FROM deploy_request WHERE workspace_id = $1 AND id = $2 FOR UPDATE;

-- name: ListDeployRequests :many
SELECT * FROM deploy_request
WHERE workspace_id = sqlc.arg(workspace_id)
  AND (sqlc.narg(project_id)::uuid IS NULL OR project_id = sqlc.narg(project_id))
  AND (sqlc.narg(environment_id)::uuid IS NULL OR environment_id = sqlc.narg(environment_id))
  AND (sqlc.narg(plan_id)::uuid IS NULL OR plan_id = sqlc.narg(plan_id))
  AND (sqlc.arg(state)::text = '' OR state = sqlc.arg(state))
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg('limit');

-- name: ExistsApprovedPlanEnvDeploy :one
SELECT EXISTS (
    SELECT 1 FROM deploy_request
    WHERE workspace_id = sqlc.arg(workspace_id)
      AND environment_id = sqlc.arg(environment_id)
      AND plan_id IS NOT DISTINCT FROM sqlc.narg(plan_id)::uuid
      AND approved_at IS NOT NULL
)::boolean;

-- name: ExistsActiveDeployForEnv :one
SELECT EXISTS (
    SELECT 1 FROM deploy_request
    WHERE workspace_id = $1 AND environment_id = $2
      AND state IN ('queued', 'running')
)::boolean;

-- name: QueuedDeploysForHost :many
SELECT * FROM deploy_request
WHERE workspace_id = $1 AND host_id = $2
  AND (state = 'queued' OR teardown_pending = true)
ORDER BY created_at, id;

-- name: DueExpireDeploys :many
SELECT * FROM deploy_request
WHERE expires_at IS NOT NULL AND expires_at <= $1
  AND state IN ('running', 'succeeded')
ORDER BY expires_at, id;

-- name: ListAwaitingApprovalDeploys :many
SELECT * FROM deploy_request
WHERE workspace_id = $1 AND state = 'awaiting_approval'
ORDER BY created_at DESC, id DESC;

-- name: InsertDeployRunLog :exec
INSERT INTO deploy_run_log (
    id, workspace_id, deploy_id, seq, stream, line, created_at
) VALUES (
    $1, $2, $3, $4, $5, $6, $7
);

-- name: NextDeployLogSeq :one
SELECT (COALESCE(MAX(seq), 0) + 1)::int FROM deploy_run_log
WHERE workspace_id = $1 AND deploy_id = $2;

-- name: ListDeployRunLogs :many
SELECT * FROM deploy_run_log
WHERE workspace_id = $1 AND deploy_id = $2
ORDER BY seq;
