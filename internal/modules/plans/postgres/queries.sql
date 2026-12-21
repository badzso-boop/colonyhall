-- name: NextPlanNumber :one
SELECT (COALESCE(MAX(number), 0) + 1)::int AS next_number FROM focus_plan WHERE workspace_id = @workspace_id;

-- name: InsertPlan :exec
INSERT INTO focus_plan (id, workspace_id, number, title, slug, state, paused_from, project_id, architect_id, channel_id,
    thread_root_id, file_path, plan_branch, created_by, created_at, updated_at, ready_proposed_at, ready_at, ready_by)
VALUES (@id, @workspace_id, @number, @title, @slug, @state, sqlc.narg(paused_from), sqlc.narg(project_id), sqlc.narg(architect_id),
    @channel_id, @thread_root_id, @file_path, @plan_branch, @created_by, @created_at, @updated_at,
    sqlc.narg(ready_proposed_at), sqlc.narg(ready_at), sqlc.narg(ready_by));

-- name: UpdatePlanState :execrows
UPDATE focus_plan SET state = @state, paused_from = sqlc.narg(paused_from), plan_branch = @plan_branch,
    ready_proposed_at = sqlc.narg(ready_proposed_at), ready_at = sqlc.narg(ready_at), ready_by = sqlc.narg(ready_by), updated_at = @updated_at
WHERE workspace_id = @workspace_id AND id = @id;

-- name: UpdatePlanProject :execrows
UPDATE focus_plan SET project_id = sqlc.narg(project_id), updated_at = @updated_at
WHERE workspace_id = @workspace_id AND id = @id;

-- name: GetPlan :one
SELECT * FROM focus_plan WHERE workspace_id = @workspace_id AND id = @id;

-- name: GetPlanByNumber :one
SELECT * FROM focus_plan WHERE workspace_id = @workspace_id AND number = @number;

-- name: PlanThreadTaken :one
SELECT EXISTS (SELECT 1 FROM focus_plan WHERE workspace_id = @workspace_id AND thread_root_id = @thread_root_id)::bool AS taken;

-- name: ListPlans :many
SELECT * FROM focus_plan
WHERE workspace_id = @workspace_id AND (@state::text = '' OR state = @state::text)
ORDER BY number DESC
LIMIT @lim;

-- name: InsertPlanRevision :exec
INSERT INTO focus_plan_revision (id, workspace_id, plan_id, revision, commit_sha, content, valid, problems, submitted_by, created_at)
VALUES (@id, @workspace_id, @plan_id, @revision, @commit_sha, @content, @valid, @problems, @submitted_by, @created_at);

-- name: LatestPlanRevision :one
SELECT * FROM focus_plan_revision WHERE workspace_id = @workspace_id AND plan_id = @plan_id
ORDER BY revision DESC LIMIT 1;

-- name: LatestValidPlanRevision :one
SELECT * FROM focus_plan_revision WHERE workspace_id = @workspace_id AND plan_id = @plan_id AND valid
ORDER BY revision DESC LIMIT 1;

-- name: GetPlanRevision :one
SELECT * FROM focus_plan_revision WHERE workspace_id = @workspace_id AND plan_id = @plan_id AND revision = @revision;

-- name: ListPlanRevisions :many
SELECT id, workspace_id, plan_id, revision, commit_sha, valid, problems, submitted_by, created_at
FROM focus_plan_revision WHERE workspace_id = @workspace_id AND plan_id = @plan_id
ORDER BY revision DESC LIMIT @lim;

-- name: InsertPlanDeleteRequest :exec
INSERT INTO focus_plan_delete_request (id, workspace_id, plan_id, block_ids, reason, request_message_id, requested_by, state, created_at)
VALUES (@id, @workspace_id, @plan_id, @block_ids, @reason, @request_message_id, @requested_by, @state, @created_at);

-- name: DecidePlanDeleteRequest :execrows
UPDATE focus_plan_delete_request SET state = @state, decided_by = @decided_by, decided_at = @decided_at
WHERE workspace_id = @workspace_id AND id = @id AND state = 'pending';

-- name: GetPlanDeleteRequest :one
SELECT * FROM focus_plan_delete_request WHERE workspace_id = @workspace_id AND id = @id;

-- name: ListPlanDeleteRequests :many
SELECT * FROM focus_plan_delete_request WHERE workspace_id = @workspace_id AND plan_id = @plan_id
ORDER BY created_at, id;

-- name: ListPendingPlanDeleteRequests :many
SELECT * FROM focus_plan_delete_request WHERE workspace_id = @workspace_id AND state = 'pending'
ORDER BY created_at, id;
