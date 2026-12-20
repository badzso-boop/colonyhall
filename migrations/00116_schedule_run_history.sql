-- +goose Up
-- Round #110: run history for schedules and automations, consecutive-failure tracking,
-- and failure alert activity items.
CREATE TABLE schedule_run (
    id           uuid PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES workspace(id),
    schedule_id  uuid NOT NULL REFERENCES schedule(id) ON DELETE CASCADE,
    due_at       timestamptz NOT NULL,
    started_at   timestamptz NOT NULL,
    finished_at  timestamptz,
    state        text NOT NULL CHECK (state IN ('running', 'done', 'failed', 'skipped')),
    late         boolean NOT NULL DEFAULT false,
    manual       boolean NOT NULL DEFAULT false,
    error        text NOT NULL DEFAULT '',
    message_id   uuid
);
CREATE INDEX schedule_run_schedule_idx ON schedule_run (workspace_id, schedule_id, started_at DESC, id DESC);
CREATE INDEX schedule_run_retention_idx ON schedule_run (started_at);
ALTER TABLE schedule_run ENABLE ROW LEVEL SECURITY;
ALTER TABLE schedule_run FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON schedule_run USING (workspace_id = colony_ws() OR colony_system())
    WITH CHECK (workspace_id = colony_ws() OR colony_system());

ALTER TABLE schedule
    ADD COLUMN consecutive_failures integer NOT NULL DEFAULT 0,
    ADD COLUMN failure_notified     boolean NOT NULL DEFAULT false;

ALTER TABLE routine_run
    ADD COLUMN due_at     timestamptz,
    ADD COLUMN message_id uuid,
    ADD COLUMN skipped    boolean NOT NULL DEFAULT false,
    ADD COLUMN manual     boolean NOT NULL DEFAULT false;
ALTER TABLE routine_run DROP CONSTRAINT IF EXISTS routine_run_state_check;
ALTER TABLE routine_run ADD CONSTRAINT routine_run_state_check
    CHECK (state IN ('pending', 'running', 'awaiting_approval', 'done', 'failed', 'skipped'));
CREATE INDEX routine_run_retention_idx ON routine_run (created_at);

ALTER TABLE activity_item DROP CONSTRAINT IF EXISTS activity_item_kind_check;
ALTER TABLE activity_item ADD CONSTRAINT activity_item_kind_check
    CHECK (kind IN ('mention', 'thread_reply', 'reaction', 'approval', 'question', 'important', 'reminder', 'operator_access', 'connector_login', 'schedule_failed'));

-- +goose Down
DELETE FROM activity_item WHERE kind = 'schedule_failed';
ALTER TABLE activity_item DROP CONSTRAINT IF EXISTS activity_item_kind_check;
ALTER TABLE activity_item ADD CONSTRAINT activity_item_kind_check
    CHECK (kind IN ('mention', 'thread_reply', 'reaction', 'approval', 'question', 'important', 'reminder', 'operator_access', 'connector_login'));
DROP INDEX IF EXISTS routine_run_retention_idx;
ALTER TABLE routine_run DROP CONSTRAINT IF EXISTS routine_run_state_check;
ALTER TABLE routine_run ADD CONSTRAINT routine_run_state_check
    CHECK (state IN ('pending', 'running', 'done', 'failed'));
ALTER TABLE routine_run
    DROP COLUMN IF EXISTS manual,
    DROP COLUMN IF EXISTS skipped,
    DROP COLUMN IF EXISTS message_id,
    DROP COLUMN IF EXISTS due_at;
ALTER TABLE schedule
    DROP COLUMN IF EXISTS failure_notified,
    DROP COLUMN IF EXISTS consecutive_failures;
DROP TABLE IF EXISTS schedule_run;
