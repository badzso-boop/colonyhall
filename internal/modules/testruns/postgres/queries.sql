-- name: InsertTestRun :exec
INSERT INTO test_run (
    id, workspace_id, project_id, plan_id, work_item_id, source, host_id, requested_by, runner_id,
    ref, commit_sha, level, command, format, status, exit_code, url,
    total, passed, failed, skipped, flaky, duration_ms, created_at, started_at, finished_at
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17,
    $18, $19, $20, $21, $22, $23, $24, $25, $26
);

-- name: UpdateTestRun :execrows
UPDATE test_run SET
    status = $3, exit_code = $4, runner_id = $5,
    total = $6, passed = $7, failed = $8, skipped = $9, flaky = $10,
    duration_ms = $11, started_at = $12, finished_at = $13
WHERE workspace_id = $1 AND id = $2;

-- name: GetTestRun :one
SELECT * FROM test_run WHERE workspace_id = $1 AND id = $2;

-- name: GetTestRunForUpdate :one
SELECT * FROM test_run WHERE workspace_id = $1 AND id = $2 FOR UPDATE;

-- name: ListTestRuns :many
SELECT * FROM test_run
WHERE workspace_id = sqlc.arg(workspace_id)
  AND (sqlc.narg(project_id)::uuid IS NULL OR project_id = sqlc.narg(project_id))
  AND (sqlc.narg(plan_id)::uuid IS NULL OR plan_id = sqlc.narg(plan_id))
  AND (sqlc.narg(work_item_id)::uuid IS NULL OR work_item_id = sqlc.narg(work_item_id))
  AND (sqlc.narg(host_id)::uuid IS NULL OR host_id = sqlc.narg(host_id))
  AND (sqlc.arg(commit_sha)::text = '' OR commit_sha = sqlc.arg(commit_sha))
  AND (sqlc.arg(status)::text = '' OR status = sqlc.arg(status))
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg('limit');

-- name: QueuedTestRunsForHost :many
SELECT * FROM test_run
WHERE workspace_id = $1 AND host_id = $2 AND status = 'queued'
ORDER BY created_at, id;

-- name: InsertTestCaseResult :exec
INSERT INTO test_case_result (
    id, workspace_id, run_id, seq, file, name, status, duration_ms, message, location, retried, attachments, created_at
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13
);

-- name: ListTestCaseResults :many
SELECT * FROM test_case_result
WHERE workspace_id = $1 AND run_id = $2
ORDER BY seq;

-- name: CountTestCaseResults :one
SELECT count(*)::int AS total,
       count(*) FILTER (WHERE status = 'passed')::int AS passed,
       count(*) FILTER (WHERE status = 'failed')::int AS failed,
       count(*) FILTER (WHERE status = 'skipped')::int AS skipped
FROM test_case_result
WHERE workspace_id = $1 AND run_id = $2;

-- name: FlakyTestCases :many
-- A case is flaky when it both failed and passed on the same commit,
-- project and level across runs (docs/27 §10.5).
SELECT c.file, c.name
FROM test_case_result c
JOIN test_run r ON r.id = c.run_id AND r.workspace_id = c.workspace_id
WHERE r.workspace_id = sqlc.arg(workspace_id)
  AND r.project_id IS NOT DISTINCT FROM sqlc.narg(project_id)::uuid
  AND r.level = sqlc.arg(level)
  AND r.commit_sha = sqlc.arg(commit_sha)
GROUP BY c.file, c.name
HAVING bool_or(c.status = 'failed') AND bool_or(c.status = 'passed')
ORDER BY c.file, c.name;

-- name: InsertTestRunAttachment :exec
INSERT INTO test_run_attachment (workspace_id, run_id, file_id, created_at)
VALUES ($1, $2, $3, $4);

-- name: TestRunAttachmentFileIDs :many
SELECT file_id FROM test_run_attachment
WHERE workspace_id = $1 AND run_id = $2
ORDER BY created_at, file_id;
