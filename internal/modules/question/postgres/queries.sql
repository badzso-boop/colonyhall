-- name: InsertQuestion :one
INSERT INTO question (
    id, number, workspace_id, asked_by, to_actor_id, to_human,
    channel_id, thread_root_id, text, options, default_option,
    deadline, state, created_at, allow_expire,
    plan_id, work_item_id, routed
) VALUES (
    $1, $2, $3, $4, $5, $6,
    $7, $8, $9, $10, $11,
    $12, $13, $14, $15,
    $16, $17, $18
) RETURNING *;

-- name: NextQuestionNumber :one
SELECT COALESCE(MAX(number), 0) + 1 AS next_number
FROM question
WHERE workspace_id = $1;

-- name: CountOpenByThreadAsker :one
SELECT COUNT(*)
FROM question
WHERE thread_root_id = $1 AND asked_by = $2 AND state IN ('open', 'escalated');

-- name: GetQuestionByID :one
SELECT * FROM question WHERE id = $1;

-- name: GetQuestionByNumber :one
SELECT * FROM question WHERE workspace_id = $1 AND number = $2;

-- name: ListQuestions :many
SELECT * FROM question
WHERE workspace_id = $1
  AND (sqlc.narg('state')::varchar IS NULL OR state = sqlc.narg('state'))
ORDER BY created_at DESC;

-- name: ListPlanQuestions :many
SELECT * FROM question
WHERE workspace_id = $1 AND plan_id = $2
ORDER BY created_at DESC;

-- name: ListPlanAnswersSince :many
SELECT * FROM question
WHERE workspace_id = $1 AND plan_id IS NOT NULL AND state = 'answered'
  AND from_plan AND flagged_at IS NULL AND answered_at >= @since
ORDER BY answered_at DESC;

-- name: AnswerQuestion :one
UPDATE question
SET state = 'answered',
    answer = $2,
    answered_by = $3,
    answered_at = $4
WHERE id = $1 AND state IN ('open', 'escalated', 'merged')
RETURNING *;

-- name: WithdrawQuestion :one
UPDATE question
SET state = 'withdrawn',
    withdrawn_at = $2
WHERE id = $1 AND state IN ('open', 'escalated')
RETURNING *;

-- name: EscalateQuestion :one
UPDATE question
SET state = 'escalated',
    escalated_at = $2
WHERE id = $1 AND state = 'open'
RETURNING *;

-- name: ExpireQuestion :one
UPDATE question
SET state = 'expired',
    expired_at = $2
WHERE id = $1 AND state IN ('open', 'escalated')
RETURNING *;

-- name: ReopenQuestion :one
UPDATE question
SET state = 'open',
    answer = NULL,
    answered_by = NULL,
    answered_at = NULL
WHERE id = $1
RETURNING *;

-- name: ListDueQuestions :many
-- An agent's question escalates after escalate_before, one routed to a
-- plan's orchestrator after plan_escalate_before (docs/27 7.4/6).
SELECT * FROM question
WHERE state = 'open'
  AND (to_human = false OR allow_expire = true)
  AND (
    (to_human = false AND created_at <= CASE WHEN plan_id IS NULL
        THEN sqlc.arg('escalate_before')::timestamptz
        ELSE sqlc.arg('plan_escalate_before')::timestamptz END)
    OR (deadline IS NOT NULL AND deadline <= sqlc.arg('deadline_before')::timestamptz)
  )
ORDER BY created_at ASC
LIMIT sqlc.arg('max_rows');

-- name: SetQuestionRefs :exec
UPDATE question SET refs = $2, from_plan = $3 WHERE id = $1;

-- name: EscalateQuestionToHumans :one
UPDATE question
SET state = 'escalated',
    to_human = true,
    escalation_note = $2,
    options = $3,
    default_option = $4,
    escalated_at = $5
WHERE id = $1 AND state = 'open'
RETURNING *;

-- name: MergeQuestion :one
UPDATE question
SET state = 'merged',
    merged_into = $2,
    merged_at = $3
WHERE id = $1 AND state IN ('open', 'escalated')
RETURNING *;

-- name: ListQuestionsMergedInto :many
SELECT * FROM question
WHERE merged_into = $1 AND state = 'merged'
ORDER BY created_at ASC;

-- name: FlagQuestion :one
UPDATE question
SET flagged_by = $2,
    flagged_at = $3,
    flag_note = $4
WHERE id = $1 AND state = 'answered' AND from_plan AND flagged_at IS NULL
RETURNING *;
