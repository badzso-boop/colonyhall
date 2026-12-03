-- +goose Up
-- A person's sidebar preferences (which pages they switched off), kept on
-- the server so every device they sign in from shows the same sidebar.
-- One row per person; a preference, not a record, so it is updated in place.
CREATE TABLE sidebar_preference (
    workspace_id uuid NOT NULL REFERENCES workspace(id) ON DELETE CASCADE,
    owner_id     uuid NOT NULL REFERENCES actor(id) ON DELETE CASCADE,
    hidden_pages text[] NOT NULL DEFAULT '{}',
    updated_at   timestamptz NOT NULL,
    PRIMARY KEY (workspace_id, owner_id)
);
ALTER TABLE sidebar_preference ENABLE ROW LEVEL SECURITY;
ALTER TABLE sidebar_preference FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON sidebar_preference USING (workspace_id = colony_ws() OR colony_system())
    WITH CHECK (workspace_id = colony_ws() OR colony_system());

-- +goose Down
DROP TABLE IF EXISTS sidebar_preference;
