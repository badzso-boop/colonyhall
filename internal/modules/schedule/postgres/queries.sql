-- name: CreateSchedule :exec
INSERT INTO schedule (id, workspace_id, created_by, channel_id, thread_root_id, body, cron, timezone, catch_up, state, next_run_at, created_at)
VALUES ($1, $2, $3, $4, sqlc.narg(thread_root_id), $5, $6, $7, $8, $9, $10, $11);

-- name: ScheduleByID :one
SELECT * FROM schedule WHERE id = $1;

-- name: ListSchedules :many
SELECT * FROM schedule WHERE workspace_id = $1 ORDER BY next_run_at, id;

-- name: DueSchedules :many
-- Round 51: a suspended workspace's schedules wait (skip lists them).
SELECT * FROM schedule WHERE state = 'active' AND next_run_at <= sqlc.arg(now)
    AND NOT (workspace_id = ANY(sqlc.arg(skip)::uuid[]))
ORDER BY next_run_at, id LIMIT sqlc.arg(lim);

-- name: ClaimSchedule :execrows
UPDATE schedule SET next_run_at = sqlc.arg(next), state = sqlc.arg(state), last_run_at = sqlc.arg(at), run_count = run_count + 1
WHERE id = sqlc.arg(id) AND state = 'active' AND next_run_at = sqlc.arg(due_at);

-- name: RecordRun :exec
UPDATE schedule SET last_message_id = sqlc.narg(message_id), last_error = sqlc.arg(run_error) WHERE id = sqlc.arg(id);

-- name: RecordManualScheduleRun :exec
UPDATE schedule
SET last_run_at = sqlc.arg(at), last_message_id = sqlc.narg(message_id), last_error = sqlc.arg(run_error), run_count = run_count + 1
WHERE id = sqlc.arg(id);

-- name: UpdateSchedule :exec
UPDATE schedule
SET channel_id = sqlc.arg(channel_id), thread_root_id = sqlc.narg(thread_root_id),
    body = sqlc.arg(body), cron = sqlc.arg(cron), timezone = sqlc.arg(timezone),
    catch_up = sqlc.arg(catch_up), next_run_at = sqlc.arg(next_run_at)
WHERE id = sqlc.arg(id);

-- name: ResumeSchedule :exec
UPDATE schedule SET state = 'active', next_run_at = sqlc.arg(next_run_at) WHERE id = sqlc.arg(id);

-- name: SetScheduleFailureState :exec
UPDATE schedule SET consecutive_failures = sqlc.arg(consecutive_failures), failure_notified = sqlc.arg(failure_notified) WHERE id = sqlc.arg(id);

-- name: SetScheduleState :exec
UPDATE schedule SET state = $2 WHERE id = $1;

-- name: CreateScheduleRun :exec
INSERT INTO schedule_run (id, workspace_id, schedule_id, due_at, started_at, finished_at, state, late, manual, error, message_id)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, sqlc.narg(message_id));

-- name: FinishScheduleRun :exec
UPDATE schedule_run
SET state = sqlc.arg(state), finished_at = sqlc.arg(finished_at), message_id = sqlc.narg(message_id), error = sqlc.arg(run_error)
WHERE id = sqlc.arg(id);

-- name: ListScheduleRuns :many
SELECT * FROM schedule_run
WHERE schedule_id = sqlc.arg(schedule_id)
ORDER BY started_at DESC, id DESC
LIMIT sqlc.arg(lim);

-- name: DeleteScheduleRunsBefore :execrows
DELETE FROM schedule_run WHERE started_at < sqlc.arg(cutoff);
