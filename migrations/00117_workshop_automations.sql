-- +goose Up
-- Round #108: user-created automations built on the Workshop routine engine.
CREATE TABLE automation (
    id                   uuid PRIMARY KEY,
    workspace_id         uuid NOT NULL REFERENCES workspace(id),
    created_by           uuid NOT NULL REFERENCES actor(id),
    drafted_by           uuid REFERENCES actor(id),
    title                text NOT NULL,
    state                text NOT NULL CHECK (state IN ('draft', 'active', 'paused', 'done', 'deleted')),
    trigger              jsonb NOT NULL,
    action               jsonb NOT NULL,
    output               jsonb NOT NULL,
    run_count            integer NOT NULL DEFAULT 0,
    last_run_at          timestamptz,
    last_message_id      uuid,
    last_error           text NOT NULL DEFAULT '',
    consecutive_failures integer NOT NULL DEFAULT 0,
    failure_notified     boolean NOT NULL DEFAULT false,
    created_at           timestamptz NOT NULL,
    updated_at           timestamptz NOT NULL,
    deleted_at           timestamptz
);
CREATE INDEX automation_ws_idx ON automation (workspace_id, created_at DESC) WHERE deleted_at IS NULL;
ALTER TABLE automation ENABLE ROW LEVEL SECURITY;
ALTER TABLE automation FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON automation USING (workspace_id = colony_ws() OR colony_system())
    WITH CHECK (workspace_id = colony_ws() OR colony_system());

-- Generalize routine_state and routine_run so each row belongs either to an
-- extension routine or to an automation (exactly one set).
ALTER TABLE routine_state
    ALTER COLUMN extension_id DROP NOT NULL,
    ADD COLUMN automation_id uuid REFERENCES automation(id) ON DELETE CASCADE,
    ADD CONSTRAINT routine_state_owner_check CHECK ((extension_id IS NOT NULL) <> (automation_id IS NOT NULL));
CREATE UNIQUE INDEX routine_state_automation_idx ON routine_state (automation_id) WHERE automation_id IS NOT NULL;

ALTER TABLE routine_run
    ALTER COLUMN extension_id DROP NOT NULL,
    ADD COLUMN automation_id uuid REFERENCES automation(id) ON DELETE CASCADE,
    ADD CONSTRAINT routine_run_owner_check CHECK ((extension_id IS NOT NULL) <> (automation_id IS NOT NULL));
CREATE INDEX routine_run_automation_idx ON routine_run (workspace_id, automation_id, created_at DESC, id DESC) WHERE automation_id IS NOT NULL;

ALTER TABLE routine_run DROP CONSTRAINT IF EXISTS routine_run_trigger_check;
ALTER TABLE routine_run ADD CONSTRAINT routine_run_trigger_check
    CHECK (trigger IN ('cron', 'at', 'message', 'webhook', 'action', 'manual'));

-- +goose Down
DELETE FROM routine_run WHERE automation_id IS NOT NULL;
DELETE FROM routine_state WHERE automation_id IS NOT NULL;
ALTER TABLE routine_run DROP CONSTRAINT IF EXISTS routine_run_trigger_check;
ALTER TABLE routine_run ADD CONSTRAINT routine_run_trigger_check
    CHECK (trigger IN ('cron', 'message', 'webhook', 'action'));
DROP INDEX IF EXISTS routine_run_automation_idx;
ALTER TABLE routine_run
    DROP CONSTRAINT IF EXISTS routine_run_owner_check,
    DROP COLUMN IF EXISTS automation_id,
    ALTER COLUMN extension_id SET NOT NULL;
DROP INDEX IF EXISTS routine_state_automation_idx;
ALTER TABLE routine_state
    DROP CONSTRAINT IF EXISTS routine_state_owner_check,
    DROP COLUMN IF EXISTS automation_id,
    ALTER COLUMN extension_id SET NOT NULL;
DROP TABLE IF EXISTS automation;
