-- +goose Up
-- Round #111: agent-drafted automations and change/delete proposals awaiting human approval.
ALTER TABLE automation
    ADD COLUMN draft_op             text NOT NULL DEFAULT '' CHECK (draft_op IN ('', 'create', 'update', 'delete')),
    ADD COLUMN target_automation_id uuid REFERENCES automation(id) ON DELETE SET NULL,
    ADD COLUMN approval_id          uuid REFERENCES approval_request(id) ON DELETE SET NULL,
    ADD COLUMN expires_at           timestamptz;
CREATE INDEX automation_approval_idx ON automation (workspace_id, approval_id) WHERE approval_id IS NOT NULL;
CREATE INDEX automation_draft_expiry_idx ON automation (expires_at) WHERE state = 'draft' AND expires_at IS NOT NULL;

-- +goose Down
DROP INDEX IF EXISTS automation_draft_expiry_idx;
DROP INDEX IF EXISTS automation_approval_idx;
ALTER TABLE automation
    DROP COLUMN IF EXISTS expires_at,
    DROP COLUMN IF EXISTS approval_id,
    DROP COLUMN IF EXISTS target_automation_id,
    DROP COLUMN IF EXISTS draft_op;
