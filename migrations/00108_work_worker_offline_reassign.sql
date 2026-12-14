-- +goose Up
-- The Focus plan, 4.3 and 7.2 (deferred item): when a worker's guard has
-- been offline for worker_offline_reassign_min, its item that has not been
-- started goes to another worker; a started one signals the orchestrator
-- (signal kind worker_offline). 0: never. Behind COLONY_FEATURE_FOCUS.
ALTER TABLE work_workspace_budget
    ADD COLUMN worker_offline_reassign_min int NOT NULL DEFAULT 10
        CHECK (worker_offline_reassign_min = 0 OR worker_offline_reassign_min BETWEEN 5 AND 1440);

ALTER TABLE work_signal DROP CONSTRAINT work_signal_kind_check;
ALTER TABLE work_signal ADD CONSTRAINT work_signal_kind_check CHECK (kind IN ('stall', 'failed_runs', 'rules_changed',
    'missing_step', 'scope', 'chatter', 'budget', 'paused', 'flag', 'worker_offline'));

-- +goose Down
ALTER TABLE work_signal DISABLE TRIGGER work_signal_append_only;
DELETE FROM work_signal WHERE kind = 'worker_offline';
ALTER TABLE work_signal ENABLE TRIGGER work_signal_append_only;
ALTER TABLE work_signal DROP CONSTRAINT work_signal_kind_check;
ALTER TABLE work_signal ADD CONSTRAINT work_signal_kind_check CHECK (kind IN ('stall', 'failed_runs', 'rules_changed',
    'missing_step', 'scope', 'chatter', 'budget', 'paused', 'flag'));
ALTER TABLE work_workspace_budget DROP COLUMN IF EXISTS worker_offline_reassign_min;
