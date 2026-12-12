-- +goose Up
-- The Focus plan, 13.13 and 13.15 (deferred items): the supervisor's
-- thresholds and the orchestrator's answer timeout, per workspace, next to
-- the budget pacing defaults (the Focus settings). The defaults are the
-- earlier constants. Behind COLONY_FEATURE_FOCUS; columns only.
ALTER TABLE work_workspace_budget
    ADD COLUMN stall_after_s_min    int NOT NULL DEFAULT 180  CHECK (stall_after_s_min BETWEEN 10 AND 10080),
    ADD COLUMN stall_after_m_min    int NOT NULL DEFAULT 1440 CHECK (stall_after_m_min BETWEEN 10 AND 10080),
    ADD COLUMN failed_runs_signal   int NOT NULL DEFAULT 2    CHECK (failed_runs_signal BETWEEN 1 AND 20),
    ADD COLUMN chatter_limit        int NOT NULL DEFAULT 20   CHECK (chatter_limit BETWEEN 5 AND 500),
    ADD COLUMN chatter_window_min   int NOT NULL DEFAULT 10   CHECK (chatter_window_min BETWEEN 1 AND 240),
    ADD COLUMN question_timeout_min int NOT NULL DEFAULT 15   CHECK (question_timeout_min BETWEEN 5 AND 240);

-- +goose Down
ALTER TABLE work_workspace_budget
    DROP COLUMN IF EXISTS stall_after_s_min,
    DROP COLUMN IF EXISTS stall_after_m_min,
    DROP COLUMN IF EXISTS failed_runs_signal,
    DROP COLUMN IF EXISTS chatter_limit,
    DROP COLUMN IF EXISTS chatter_window_min,
    DROP COLUMN IF EXISTS question_timeout_min;
