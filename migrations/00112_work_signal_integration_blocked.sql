-- +goose Up
-- The Focus plan, 9.2 (live test, 2026-12-16): when the server cannot
-- integrate an item whose review and test passed (the plan and the item
-- have no project, the project has no repository, or the server has no
-- write token for the repository's provider), it tells the human who said
-- "Mehet" once, in the supervisor's combined notice (signal kind
-- integration_blocked, target human). Behind COLONY_FEATURE_FOCUS.
ALTER TABLE work_signal DROP CONSTRAINT work_signal_kind_check;
ALTER TABLE work_signal ADD CONSTRAINT work_signal_kind_check CHECK (kind IN ('stall', 'failed_runs', 'rules_changed',
    'missing_step', 'scope', 'chatter', 'budget', 'paused', 'flag', 'worker_offline', 'unfinished_run', 'integration_blocked'));

-- +goose Down
ALTER TABLE work_signal DISABLE TRIGGER work_signal_append_only;
DELETE FROM work_signal WHERE kind = 'integration_blocked';
ALTER TABLE work_signal ENABLE TRIGGER work_signal_append_only;
ALTER TABLE work_signal DROP CONSTRAINT work_signal_kind_check;
ALTER TABLE work_signal ADD CONSTRAINT work_signal_kind_check CHECK (kind IN ('stall', 'failed_runs', 'rules_changed',
    'missing_step', 'scope', 'chatter', 'budget', 'paused', 'flag', 'worker_offline', 'unfinished_run'));
