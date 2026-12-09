-- +goose Up
-- Focus part 4: agent roles (actor.agent_role), admin-editable role rule
-- templates (agent_role_rules, append-only + RLS), and the per-user Focus
-- view toggle in sidebar_preference (default off).

ALTER TABLE actor ADD COLUMN agent_role text NOT NULL DEFAULT 'general';

CREATE TABLE agent_role_rules (
    workspace_id uuid NOT NULL REFERENCES workspace(id) ON DELETE CASCADE,
    role         text NOT NULL,
    version      int NOT NULL,
    text         text NOT NULL,
    created_by   uuid NOT NULL REFERENCES actor(id),
    created_at   timestamptz NOT NULL,
    PRIMARY KEY (workspace_id, role, version)
);
CREATE TRIGGER agent_role_rules_append_only BEFORE UPDATE OR DELETE ON agent_role_rules
    FOR EACH ROW EXECUTE FUNCTION colony_append_only();
ALTER TABLE agent_role_rules ENABLE ROW LEVEL SECURITY;
ALTER TABLE agent_role_rules FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON agent_role_rules USING (workspace_id = colony_ws() OR colony_system())
    WITH CHECK (workspace_id = colony_ws() OR colony_system());

ALTER TABLE sidebar_preference ADD COLUMN focus_enabled boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE sidebar_preference DROP COLUMN IF EXISTS focus_enabled;
DROP TRIGGER IF EXISTS agent_role_rules_append_only ON agent_role_rules;
DROP TABLE IF EXISTS agent_role_rules;
ALTER TABLE actor DROP COLUMN IF EXISTS agent_role;
