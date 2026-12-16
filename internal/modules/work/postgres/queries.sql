-- name: InsertWorkRun :exec
INSERT INTO work_plan_run (plan_id, workspace_id, orchestrator_id, worker_ids, parallelism, budget_runs, runs_used, budget_warned,
    target_environment, approve_breakdown, breakdown_state, breakdown_note, approved_by, breakdown_proposed_at,
    breakdown_approved_by, breakdown_approved_at, created_at, updated_at, reviewer_ids, documenter_id, supervisor_id, tester_ids)
VALUES (@plan_id, @workspace_id, @orchestrator_id, @worker_ids, @parallelism, sqlc.narg(budget_runs), @runs_used, @budget_warned,
    @target_environment, @approve_breakdown, @breakdown_state, @breakdown_note, @approved_by, sqlc.narg(breakdown_proposed_at),
    sqlc.narg(breakdown_approved_by), sqlc.narg(breakdown_approved_at), @created_at, @updated_at, @reviewer_ids, sqlc.narg(documenter_id), sqlc.narg(supervisor_id), @tester_ids);

-- name: UpdateWorkRun :execrows
-- An optimistic lock, as UpdateWorkItem.
UPDATE work_plan_run SET runs_used = @runs_used, budget_warned = @budget_warned, breakdown_state = @breakdown_state,
    breakdown_note = @breakdown_note, breakdown_proposed_at = sqlc.narg(breakdown_proposed_at),
    breakdown_approved_by = sqlc.narg(breakdown_approved_by), breakdown_approved_at = sqlc.narg(breakdown_approved_at),
    final_pr_number = @final_pr_number, final_pr_url = @final_pr_url, digest_at = sqlc.narg(digest_at), updated_at = @updated_at,
    accepted_at = sqlc.narg(accepted_at), accepted_by = sqlc.narg(accepted_by), closed_at = sqlc.narg(closed_at),
    api_branch = @api_branch, api_pr_number = @api_pr_number, api_pr_url = @api_pr_url, api_pr_reported = @api_pr_reported,
    final_prs = @final_prs, tester_ids = @tester_ids::uuid[], version = version + 1
WHERE workspace_id = @workspace_id AND plan_id = @plan_id AND version = @version;

-- name: GetWorkRun :one
SELECT * FROM work_plan_run WHERE workspace_id = @workspace_id AND plan_id = @plan_id;

-- name: WorkRunsWithAgent :many
SELECT * FROM work_plan_run
WHERE workspace_id = @workspace_id
  AND (orchestrator_id = @agent_id OR @agent_id::uuid = ANY (worker_ids) OR @agent_id::uuid = ANY (reviewer_ids)
       OR @agent_id::uuid = ANY (tester_ids) OR documenter_id = @agent_id OR supervisor_id = @agent_id)
ORDER BY created_at;

-- name: InsertWorkItem :exec
INSERT INTO work_item (id, workspace_id, plan_id, number, title, description, project_id, assignee_id, state, size, wave,
    skip_test, test_kind, environment, refs, areas, rule_sections, depends_on, rules_version, branch, pr_url, commit_sha,
    rounds, open_questions, human_touch, blocked_reason, summary, checklist, findings, test_run_id, thread_root_id,
    created_by, created_at, updated_at, assigned_at, started_at, reviewer_id, review_commit, pr_number,
    kind, doc_impact, budget_wait_reason, budget_wait_until, failed_runs, tester_id, session_name)
VALUES (@id, @workspace_id, @plan_id, @number, @title, @description, sqlc.narg(project_id), sqlc.narg(assignee_id), @state, @size, @wave,
    @skip_test, @test_kind, @environment, @refs, @areas, @rule_sections, @depends_on, sqlc.narg(rules_version), @branch, @pr_url, @commit_sha,
    @rounds, @open_questions, @human_touch, @blocked_reason, @summary, @checklist, @findings, sqlc.narg(test_run_id), sqlc.narg(thread_root_id),
    @created_by, @created_at, @updated_at, sqlc.narg(assigned_at), sqlc.narg(started_at), sqlc.narg(reviewer_id), @review_commit, @pr_number,
    @kind, @doc_impact, @budget_wait_reason, sqlc.narg(budget_wait_until), @failed_runs, sqlc.narg(tester_id), @session_name);

-- name: UpdateWorkItem :execrows
-- An optimistic lock: the update applies only to the version its caller
-- read, and bumps it. from_state, when given, also requires the state the
-- caller read (a state change).
UPDATE work_item SET title = @title, description = @description, project_id = sqlc.narg(project_id), assignee_id = sqlc.narg(assignee_id),
    state = @state, size = @size, wave = @wave, skip_test = @skip_test, test_kind = @test_kind, environment = @environment,
    refs = @refs, areas = @areas, rule_sections = @rule_sections, depends_on = @depends_on, rules_version = sqlc.narg(rules_version),
    branch = @branch, pr_url = @pr_url, commit_sha = @commit_sha, rounds = @rounds, open_questions = @open_questions,
    human_touch = @human_touch, blocked_reason = @blocked_reason, summary = @summary, checklist = @checklist, findings = @findings,
    test_run_id = sqlc.narg(test_run_id), thread_root_id = sqlc.narg(thread_root_id), updated_at = @updated_at,
    assigned_at = sqlc.narg(assigned_at), started_at = sqlc.narg(started_at), reviewer_id = sqlc.narg(reviewer_id),
    review_commit = @review_commit, pr_number = @pr_number, doc_impact = @doc_impact,
    budget_wait_reason = @budget_wait_reason, budget_wait_until = sqlc.narg(budget_wait_until), failed_runs = @failed_runs,
    tester_id = sqlc.narg(tester_id), session_name = @session_name, version = version + 1
WHERE workspace_id = @workspace_id AND id = @id AND version = @version
    AND (sqlc.narg(from_state)::text IS NULL OR state = sqlc.narg(from_state));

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

-- name: AcceptedWorkRuns :many
-- Every workspace's accepted runs not closed yet (10.4): the final pull
-- request is not merged yet (the server's loop, system mode).
SELECT * FROM work_plan_run WHERE accepted_at IS NOT NULL AND closed_at IS NULL
ORDER BY accepted_at, plan_id LIMIT @max_rows;

-- name: APIPullWorkRuns :many
-- Every workspace's runs with an open API-panel pull request (the server's
-- loop, system mode).
SELECT * FROM work_plan_run WHERE api_pr_number > 0 ORDER BY updated_at, plan_id LIMIT @max_rows;

-- name: FinalRetryWorkRuns :many
-- Every workspace's runs with a final pull request that could not be opened
-- yet (number 0 in final_prs, 17/5; the server's loop, system mode).
SELECT * FROM work_plan_run WHERE final_prs @> '[{"number": 0}]'::jsonb ORDER BY updated_at, plan_id LIMIT @max_rows;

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

-- name: GetWorkspaceBudget :one
SELECT * FROM work_workspace_budget WHERE workspace_id = @workspace_id;

-- name: UpsertWorkspaceBudget :exec
INSERT INTO work_workspace_budget (workspace_id, timezone, daily_share_cap, five_hour_start_limit, weekly_reserve, updated_by, updated_at,
    stall_after_s_min, stall_after_m_min, failed_runs_signal, chatter_limit, chatter_window_min, question_timeout_min,
    worker_offline_reassign_min)
VALUES (@workspace_id, @timezone, @daily_share_cap, @five_hour_start_limit, @weekly_reserve, sqlc.narg(updated_by), @updated_at,
    @stall_after_s_min, @stall_after_m_min, @failed_runs_signal, @chatter_limit, @chatter_window_min, @question_timeout_min,
    @worker_offline_reassign_min)
ON CONFLICT (workspace_id) DO UPDATE SET
    stall_after_s_min = EXCLUDED.stall_after_s_min,
    stall_after_m_min = EXCLUDED.stall_after_m_min,
    failed_runs_signal = EXCLUDED.failed_runs_signal,
    chatter_limit = EXCLUDED.chatter_limit,
    chatter_window_min = EXCLUDED.chatter_window_min,
    question_timeout_min = EXCLUDED.question_timeout_min,
    worker_offline_reassign_min = EXCLUDED.worker_offline_reassign_min,
    timezone = EXCLUDED.timezone,
    daily_share_cap = EXCLUDED.daily_share_cap,
    five_hour_start_limit = EXCLUDED.five_hour_start_limit,
    weekly_reserve = EXCLUDED.weekly_reserve,
    updated_by = EXCLUDED.updated_by,
    updated_at = EXCLUDED.updated_at;

-- name: ListAccountBudgets :many
SELECT * FROM work_account_budget WHERE workspace_id = @workspace_id ORDER BY label, account_key;

-- name: ListAllAccountBudgets :many
-- System mode: reads every workspace's account budgets for the background tick.
SELECT * FROM work_account_budget ORDER BY workspace_id, account_key;

-- name: GetAccountBudget :one
SELECT * FROM work_account_budget WHERE workspace_id = @workspace_id AND account_key = @account_key;

-- name: UpsertAccountBudget :exec
INSERT INTO work_account_budget (
    id, workspace_id, account_key, client, label, host_id,
    five_hour_pct, five_hour_resets_at, seven_day_pct, seven_day_resets_at,
    warn_pct, reserve_pct, paused,
    snapshot_day, snapshot_seven_day_pct, daily_allowance_pct, daily_used_pct, daily_overrun_pct,
    consecutive_cap_days, last_cap_day, midweek_signal_day, cap_streak_signal_day, updated_at
) VALUES (
    @id, @workspace_id, @account_key, @client, @label, sqlc.narg(host_id),
    @five_hour_pct, sqlc.narg(five_hour_resets_at), @seven_day_pct, sqlc.narg(seven_day_resets_at),
    @warn_pct, @reserve_pct, @paused,
    @snapshot_day, @snapshot_seven_day_pct, @daily_allowance_pct, @daily_used_pct, @daily_overrun_pct,
    @consecutive_cap_days, @last_cap_day, @midweek_signal_day, @cap_streak_signal_day, @updated_at
) ON CONFLICT (workspace_id, account_key) DO UPDATE SET
    client = EXCLUDED.client,
    label = EXCLUDED.label,
    host_id = COALESCE(EXCLUDED.host_id, work_account_budget.host_id),
    five_hour_pct = EXCLUDED.five_hour_pct,
    five_hour_resets_at = EXCLUDED.five_hour_resets_at,
    seven_day_pct = EXCLUDED.seven_day_pct,
    seven_day_resets_at = EXCLUDED.seven_day_resets_at,
    warn_pct = EXCLUDED.warn_pct,
    reserve_pct = EXCLUDED.reserve_pct,
    paused = EXCLUDED.paused,
    snapshot_day = EXCLUDED.snapshot_day,
    snapshot_seven_day_pct = EXCLUDED.snapshot_seven_day_pct,
    daily_allowance_pct = EXCLUDED.daily_allowance_pct,
    daily_used_pct = EXCLUDED.daily_used_pct,
    daily_overrun_pct = EXCLUDED.daily_overrun_pct,
    consecutive_cap_days = EXCLUDED.consecutive_cap_days,
    last_cap_day = EXCLUDED.last_cap_day,
    midweek_signal_day = EXCLUDED.midweek_signal_day,
    cap_streak_signal_day = EXCLUDED.cap_streak_signal_day,
    updated_at = EXCLUDED.updated_at;

-- name: ListAgentAccounts :many
SELECT * FROM work_agent_account WHERE workspace_id = @workspace_id ORDER BY agent_id;

-- name: UpsertAgentAccount :exec
INSERT INTO work_agent_account (agent_id, workspace_id, account_key, updated_by, updated_at)
VALUES (@agent_id, @workspace_id, @account_key, sqlc.narg(updated_by), @updated_at)
ON CONFLICT (agent_id) DO UPDATE SET
    account_key = EXCLUDED.account_key,
    updated_by = EXCLUDED.updated_by,
    updated_at = EXCLUDED.updated_at;

-- name: DeleteAgentAccount :exec
DELETE FROM work_agent_account WHERE workspace_id = @workspace_id AND agent_id = @agent_id;

-- name: InsertBudgetOverride :exec
INSERT INTO work_budget_override (id, workspace_id, plan_id, account_key, kind, day, extra_pct, day_shares, allow_weekend, until, reason, created_by, created_at)
VALUES (@id, @workspace_id, sqlc.narg(plan_id), @account_key, @kind, @day, @extra_pct, @day_shares, @allow_weekend, sqlc.narg(until), @reason, @created_by, @created_at);

-- name: ListBudgetOverrides :many
SELECT * FROM work_budget_override WHERE workspace_id = @workspace_id ORDER BY created_at DESC, id DESC LIMIT @max_rows;

-- name: ListBudgetOverridesByPlan :many
SELECT * FROM work_budget_override WHERE workspace_id = @workspace_id AND (plan_id = @plan_id OR plan_id IS NULL) ORDER BY created_at DESC, id DESC LIMIT @max_rows;

-- name: ListBudgetDaily :many
SELECT * FROM work_budget_daily WHERE workspace_id = @workspace_id AND day >= @since_day ORDER BY day DESC, account_key, plan_key LIMIT @max_rows;

-- name: UpsertBudgetDaily :exec
INSERT INTO work_budget_daily (id, workspace_id, day, account_key, plan_key, plan_id, used_pct, overrun_pct, waited_items, override_count, updated_at)
VALUES (@id, @workspace_id, @day, @account_key, @plan_key, sqlc.narg(plan_id), @used_pct, @overrun_pct, @waited_items, @override_count, @updated_at)
ON CONFLICT (workspace_id, day, account_key, plan_key) DO UPDATE SET
    used_pct = work_budget_daily.used_pct + EXCLUDED.used_pct,
    overrun_pct = work_budget_daily.overrun_pct + EXCLUDED.overrun_pct,
    waited_items = work_budget_daily.waited_items + EXCLUDED.waited_items,
    override_count = work_budget_daily.override_count + EXCLUDED.override_count,
    updated_at = EXCLUDED.updated_at;

-- name: ListActiveRunsForSchedule :many
SELECT wpr.*
FROM work_plan_run wpr
JOIN focus_plan fp ON fp.id = wpr.plan_id AND fp.workspace_id = wpr.workspace_id
WHERE wpr.workspace_id = @workspace_id
  AND wpr.breakdown_state = 'approved'
  AND fp.state = 'in_progress'
ORDER BY wpr.created_at;

-- name: ListAllActiveRunWorkspaces :many
-- System mode: finds workspaces that have approved in-progress plans so BudgetLoop can tick them.
SELECT DISTINCT wpr.workspace_id
FROM work_plan_run wpr
JOIN focus_plan fp ON fp.id = wpr.plan_id AND fp.workspace_id = wpr.workspace_id
WHERE wpr.breakdown_state = 'approved'
  AND fp.state = 'in_progress';

-- name: ListWorkRuns :many
SELECT * FROM work_plan_run WHERE workspace_id = @workspace_id ORDER BY created_at DESC;

-- name: ListWorkspaceWorkItems :many
SELECT * FROM work_item WHERE workspace_id = @workspace_id ORDER BY plan_id, number;

-- name: ListWorkPlanEvents :many
SELECT e.*
FROM work_item_event e
JOIN work_item i ON i.id = e.item_id AND i.workspace_id = e.workspace_id
WHERE e.workspace_id = @workspace_id AND i.plan_id = @plan_id
ORDER BY e.created_at, e.id;

-- name: InsertABBaseline :exec
INSERT INTO work_ab_baseline (id, workspace_id, title, size, thread_root_id, human_messages, human_cards, interruptions, runs_count, lead_seconds, repair_prs_14d, cost_usd, note, created_by, created_at)
VALUES (@id, @workspace_id, @title, @size, sqlc.narg(thread_root_id), @human_messages, @human_cards, @interruptions, @runs_count, @lead_seconds, @repair_prs_14d, @cost_usd, @note, @created_by, @created_at);

-- name: ListABBaselines :many
SELECT * FROM work_ab_baseline WHERE workspace_id = @workspace_id ORDER BY created_at DESC, id DESC;

-- name: InsertWorkTestReport :exec
INSERT INTO work_test_report (id, workspace_id, plan_id, work_item_id, tester_id, pass, commit_sha, environment, note,
    steps, file_ids, created_at)
VALUES (@id, @workspace_id, @plan_id, sqlc.narg(work_item_id), @tester_id, @pass, @commit_sha, @environment, @note,
    @steps, @file_ids, @created_at);

-- name: ListWorkTestReports :many
-- A plan's test reports, oldest first: its items' and the plan branch's.
SELECT * FROM work_test_report WHERE workspace_id = @workspace_id AND plan_id = @plan_id ORDER BY created_at, id;

-- name: InsertWorkAcceptance :exec
INSERT INTO work_acceptance (id, workspace_id, plan_id, decided_by, accept, note, points, created_at)
VALUES (@id, @workspace_id, @plan_id, @decided_by, @accept, @note, @points, @created_at);

-- name: ListWorkAcceptances :many
-- A plan's acceptance decisions, oldest first.
SELECT * FROM work_acceptance WHERE workspace_id = @workspace_id AND plan_id = @plan_id ORDER BY created_at, id;
