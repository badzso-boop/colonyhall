-- name: InsertWorkRun :exec
INSERT INTO work_plan_run (plan_id, workspace_id, orchestrator_id, worker_ids, parallelism, budget_runs, runs_used, budget_warned,
    target_environment, approve_breakdown, breakdown_state, breakdown_note, approved_by, breakdown_proposed_at,
    breakdown_approved_by, breakdown_approved_at, created_at, updated_at, reviewer_ids, documenter_id, supervisor_id)
VALUES (@plan_id, @workspace_id, @orchestrator_id, @worker_ids, @parallelism, sqlc.narg(budget_runs), @runs_used, @budget_warned,
    @target_environment, @approve_breakdown, @breakdown_state, @breakdown_note, @approved_by, sqlc.narg(breakdown_proposed_at),
    sqlc.narg(breakdown_approved_by), sqlc.narg(breakdown_approved_at), @created_at, @updated_at, @reviewer_ids, sqlc.narg(documenter_id), sqlc.narg(supervisor_id));

-- name: UpdateWorkRun :execrows
UPDATE work_plan_run SET runs_used = @runs_used, budget_warned = @budget_warned, breakdown_state = @breakdown_state,
    breakdown_note = @breakdown_note, breakdown_proposed_at = sqlc.narg(breakdown_proposed_at),
    breakdown_approved_by = sqlc.narg(breakdown_approved_by), breakdown_approved_at = sqlc.narg(breakdown_approved_at),
    final_pr_number = @final_pr_number, final_pr_url = @final_pr_url, digest_at = sqlc.narg(digest_at), updated_at = @updated_at
WHERE workspace_id = @workspace_id AND plan_id = @plan_id;

-- name: GetWorkRun :one
SELECT * FROM work_plan_run WHERE workspace_id = @workspace_id AND plan_id = @plan_id;

-- name: WorkRunsWithAgent :many
SELECT * FROM work_plan_run
WHERE workspace_id = @workspace_id
  AND (orchestrator_id = @agent_id OR @agent_id::uuid = ANY (worker_ids) OR @agent_id::uuid = ANY (reviewer_ids)
       OR documenter_id = @agent_id OR supervisor_id = @agent_id)
ORDER BY created_at;

-- name: InsertWorkItem :exec
INSERT INTO work_item (id, workspace_id, plan_id, number, title, description, project_id, assignee_id, state, size, wave,
    skip_test, test_kind, environment, refs, areas, rule_sections, depends_on, rules_version, branch, pr_url, commit_sha,
    rounds, open_questions, human_touch, blocked_reason, summary, checklist, findings, test_run_id, thread_root_id,
    created_by, created_at, updated_at, assigned_at, started_at, reviewer_id, review_commit, pr_number, kind, doc_impact, failed_runs)
VALUES (@id, @workspace_id, @plan_id, @number, @title, @description, sqlc.narg(project_id), sqlc.narg(assignee_id), @state, @size, @wave,
    @skip_test, @test_kind, @environment, @refs, @areas, @rule_sections, @depends_on, sqlc.narg(rules_version), @branch, @pr_url, @commit_sha,
    @rounds, @open_questions, @human_touch, @blocked_reason, @summary, @checklist, @findings, sqlc.narg(test_run_id), sqlc.narg(thread_root_id),
    @created_by, @created_at, @updated_at, sqlc.narg(assigned_at), sqlc.narg(started_at), sqlc.narg(reviewer_id), @review_commit, @pr_number, @kind, @doc_impact, @failed_runs);

-- name: UpdateWorkItem :execrows
UPDATE work_item SET title = @title, description = @description, project_id = sqlc.narg(project_id), assignee_id = sqlc.narg(assignee_id),
    state = @state, size = @size, wave = @wave, skip_test = @skip_test, test_kind = @test_kind, environment = @environment,
    refs = @refs, areas = @areas, rule_sections = @rule_sections, depends_on = @depends_on, rules_version = sqlc.narg(rules_version),
    branch = @branch, pr_url = @pr_url, commit_sha = @commit_sha, rounds = @rounds, open_questions = @open_questions,
    human_touch = @human_touch, blocked_reason = @blocked_reason, summary = @summary, checklist = @checklist, findings = @findings,
    test_run_id = sqlc.narg(test_run_id), thread_root_id = sqlc.narg(thread_root_id), updated_at = @updated_at,
    assigned_at = sqlc.narg(assigned_at), started_at = sqlc.narg(started_at), reviewer_id = sqlc.narg(reviewer_id),
    review_commit = @review_commit, pr_number = @pr_number, doc_impact = @doc_impact, failed_runs = @failed_runs
WHERE workspace_id = @workspace_id AND id = @id;

-- name: GetWorkItem :one
SELECT * FROM work_item WHERE workspace_id = @workspace_id AND id = @id;

-- name: GetWorkItemByNumber :one
SELECT * FROM work_item WHERE workspace_id = @workspace_id AND plan_id = @plan_id AND number = @number;

-- name: GetWorkItemByThread :one
SELECT * FROM work_item WHERE workspace_id = @workspace_id AND thread_root_id = @thread_root_id LIMIT 1;

-- name: ListWorkItems :many
SELECT * FROM work_item WHERE workspace_id = @workspace_id AND plan_id = @plan_id ORDER BY number;

-- name: ActiveWorkItems :many
SELECT * FROM work_item
WHERE workspace_id = @workspace_id AND state NOT IN ('new', 'integrated', 'cancelled')
ORDER BY created_at, number;

-- name: WorkItemsOf :many
SELECT * FROM work_item
WHERE workspace_id = @workspace_id AND assignee_id = @assignee_id AND state NOT IN ('new', 'integrated', 'cancelled')
ORDER BY created_at, number;

-- name: NextWorkItemNumber :one
SELECT (COALESCE(MAX(number), 0) + 1)::int AS next_number FROM work_item WHERE workspace_id = @workspace_id AND plan_id = @plan_id;

-- name: InsertWorkItemEvent :exec
INSERT INTO work_item_event (id, workspace_id, item_id, kind, from_state, to_state, actor_id, note, details, created_at)
VALUES (@id, @workspace_id, @item_id, @kind, @from_state, @to_state, @actor_id, @note, @details, @created_at);

-- name: ListWorkItemEvents :many
SELECT * FROM work_item_event WHERE workspace_id = @workspace_id AND item_id = @item_id ORDER BY created_at, id;

-- name: WorkItemsInIntegration :many
-- Every workspace's items waiting for integration (the server's loop, system mode).
SELECT * FROM work_item WHERE state = 'integration' ORDER BY updated_at, id LIMIT @max_rows;

-- name: WatchedWorkItems :many
-- Every workspace's items the supervisor watches (the server's loop, system mode).
SELECT * FROM work_item WHERE state IN ('assigned', 'in_progress', 'fix', 'review', 'test')
ORDER BY updated_at, id LIMIT @max_rows;

-- name: InsertWorkSignal :execrows
INSERT INTO work_signal (id, workspace_id, plan_id, item_id, kind, dedupe_key, target, note, actor_id, created_at)
VALUES (@id, @workspace_id, @plan_id, sqlc.narg(item_id), @kind, @dedupe_key, @target, @note, @actor_id, @created_at)
ON CONFLICT (workspace_id, plan_id, dedupe_key) DO NOTHING;

-- name: ListWorkSignals :many
SELECT * FROM work_signal WHERE workspace_id = @workspace_id AND plan_id = @plan_id ORDER BY created_at, id;

-- name: WorkDigestDue :many
-- Every workspace's runs with signals for a human since their last notice (system mode).
SELECT r.* FROM work_plan_run r
WHERE (r.digest_at IS NULL OR r.digest_at < @before)
  AND EXISTS (SELECT 1 FROM work_signal s
              WHERE s.workspace_id = r.workspace_id AND s.plan_id = r.plan_id AND s.target = 'human'
                AND (r.digest_at IS NULL OR s.created_at > r.digest_at))
ORDER BY r.plan_id LIMIT @max_rows;
