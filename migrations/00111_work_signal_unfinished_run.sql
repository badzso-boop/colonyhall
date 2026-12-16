-- +goose Up
-- The Focus plan, 11 (live test, 2026-12-16): when a worker's run in its
-- item's thread ends with the item still in its hands (assigned,
-- in_progress or fix), no open question and no running terminal, the
-- server wakes the worker once to go on (signal kind unfinished_run,
-- target worker). Behind COLONY_FEATURE_FOCUS.
ALTER TABLE work_signal DROP CONSTRAINT work_signal_kind_check;
ALTER TABLE work_signal ADD CONSTRAINT work_signal_kind_check CHECK (kind IN ('stall', 'failed_runs', 'rules_changed',
    'missing_step', 'scope', 'chatter', 'budget', 'paused', 'flag', 'worker_offline', 'unfinished_run'));
ALTER TABLE work_signal DROP CONSTRAINT work_signal_target_check;
ALTER TABLE work_signal ADD CONSTRAINT work_signal_target_check CHECK (target IN ('orchestrator', 'human', 'reviewer', 'worker'));

-- +goose Down
ALTER TABLE work_signal DISABLE TRIGGER work_signal_append_only;
DELETE FROM work_signal WHERE kind = 'unfinished_run' OR target = 'worker';
ALTER TABLE work_signal ENABLE TRIGGER work_signal_append_only;
ALTER TABLE work_signal DROP CONSTRAINT work_signal_target_check;
ALTER TABLE work_signal ADD CONSTRAINT work_signal_target_check CHECK (target IN ('orchestrator', 'human', 'reviewer'));
ALTER TABLE work_signal DROP CONSTRAINT work_signal_kind_check;
ALTER TABLE work_signal ADD CONSTRAINT work_signal_kind_check CHECK (kind IN ('stall', 'failed_runs', 'rules_changed',
    'missing_step', 'scope', 'chatter', 'budget', 'paused', 'flag', 'worker_offline'));
