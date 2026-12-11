-- +goose Up
-- The Focus plan, part 3 (docs/27-fokusz-agent-hierarchia-terv.md 4.1, 5,
-- F1a): plans. The plan itself is a file in the project's repository
-- (docs/plans/pNN-<slug>.md); the server keeps its metadata, every version
-- of the file it was given (with the result of the append-only check) and
-- the delete requests a human decides on. Behind COLONY_FEATURE_FOCUS; the
-- tables are only added, so the migration runs whether the switch is on or off.

-- A plan: its number (P-NN, unique in the workspace), title, state, the
-- project and the architect, and the thread its conversation runs in. Only
-- the state columns change; the history is in the event log.
CREATE TABLE focus_plan (
    id                 uuid PRIMARY KEY,
    workspace_id       uuid NOT NULL,
    number             int NOT NULL CHECK (number > 0),
    title              text NOT NULL CHECK (length(title) BETWEEN 1 AND 200),
    slug               text NOT NULL CHECK (slug ~ '^[a-z0-9][a-z0-9-]{0,59}$'),
    state              text NOT NULL CHECK (state IN ('draft', 'ready', 'paused', 'cancelled')),
    paused_from        text CHECK (paused_from IN ('draft', 'ready')),
    project_id         uuid,
    architect_id       uuid,
    channel_id         uuid NOT NULL,
    thread_root_id     uuid NOT NULL,
    file_path          text NOT NULL CHECK (length(file_path) BETWEEN 1 AND 300),
    plan_branch        text NOT NULL CHECK (length(plan_branch) BETWEEN 1 AND 200),
    created_by         uuid NOT NULL,
    created_at         timestamptz NOT NULL,
    updated_at         timestamptz NOT NULL,
    ready_proposed_at  timestamptz,
    ready_at           timestamptz,
    ready_by           uuid,
    CONSTRAINT focus_plan_id_workspace_key UNIQUE (id, workspace_id),
    CONSTRAINT focus_plan_workspace_number_key UNIQUE (workspace_id, number),
    CONSTRAINT focus_plan_project_ws_fkey FOREIGN KEY (project_id, workspace_id) REFERENCES project (id, workspace_id),
    CONSTRAINT focus_plan_architect_ws_fkey FOREIGN KEY (architect_id, workspace_id) REFERENCES actor (id, workspace_id),
    CONSTRAINT focus_plan_channel_ws_fkey FOREIGN KEY (channel_id, workspace_id) REFERENCES channel (id, workspace_id),
    CONSTRAINT focus_plan_thread_ws_fkey FOREIGN KEY (thread_root_id, workspace_id) REFERENCES message (id, workspace_id),
    CONSTRAINT focus_plan_created_by_ws_fkey FOREIGN KEY (created_by, workspace_id) REFERENCES actor (id, workspace_id),
    CONSTRAINT focus_plan_ready_by_ws_fkey FOREIGN KEY (ready_by, workspace_id) REFERENCES actor (id, workspace_id)
);
CREATE INDEX focus_plan_state_idx ON focus_plan (workspace_id, state, number DESC);

-- Every version of the plan file the server was given, numbered from 1.
-- valid: the file passed the structure and append-only checks against the
-- last valid revision; the orchestrator and the UI read the last valid one.
-- Append-only.
CREATE TABLE focus_plan_revision (
    id           uuid PRIMARY KEY,
    workspace_id uuid NOT NULL,
    plan_id      uuid NOT NULL,
    revision     int NOT NULL CHECK (revision > 0),
    commit_sha   text NOT NULL DEFAULT '' CHECK (commit_sha ~ '^([0-9a-f]{7,64})?$'),
    content      text NOT NULL CHECK (length(content) <= 4000000),
    valid        boolean NOT NULL,
    problems     jsonb NOT NULL DEFAULT '[]',
    submitted_by uuid NOT NULL,
    created_at   timestamptz NOT NULL,
    CONSTRAINT focus_plan_revision_plan_ws_fkey FOREIGN KEY (plan_id, workspace_id) REFERENCES focus_plan (id, workspace_id),
    CONSTRAINT focus_plan_revision_submitted_by_ws_fkey FOREIGN KEY (submitted_by, workspace_id) REFERENCES actor (id, workspace_id)
);
CREATE UNIQUE INDEX focus_plan_revision_number_idx ON focus_plan_revision (plan_id, revision);
CREATE TRIGGER focus_plan_revision_append_only BEFORE UPDATE OR DELETE ON focus_plan_revision
    FOR EACH ROW EXECUTE FUNCTION colony_append_only();

-- A request to delete blocks (5.4): the architect asks, citing the human
-- message that asked for it; only a human decides, once. Its id is the
-- deleted=<id> mark the blocks get in the file. Only the decision columns
-- change.
CREATE TABLE focus_plan_delete_request (
    id                 uuid PRIMARY KEY,
    workspace_id       uuid NOT NULL,
    plan_id            uuid NOT NULL,
    block_ids          text[] NOT NULL CHECK (cardinality(block_ids) BETWEEN 1 AND 100),
    reason             text NOT NULL CHECK (length(reason) BETWEEN 1 AND 1000),
    request_message_id uuid NOT NULL,
    requested_by       uuid NOT NULL,
    state              text NOT NULL CHECK (state IN ('pending', 'approved', 'rejected')),
    decided_by         uuid,
    decided_at         timestamptz,
    created_at         timestamptz NOT NULL,
    CONSTRAINT focus_plan_delete_request_plan_ws_fkey FOREIGN KEY (plan_id, workspace_id) REFERENCES focus_plan (id, workspace_id),
    CONSTRAINT focus_plan_delete_request_message_ws_fkey FOREIGN KEY (request_message_id, workspace_id) REFERENCES message (id, workspace_id),
    CONSTRAINT focus_plan_delete_request_requested_by_ws_fkey FOREIGN KEY (requested_by, workspace_id) REFERENCES actor (id, workspace_id),
    CONSTRAINT focus_plan_delete_request_decided_by_ws_fkey FOREIGN KEY (decided_by, workspace_id) REFERENCES actor (id, workspace_id)
);
CREATE INDEX focus_plan_delete_request_plan_idx ON focus_plan_delete_request (plan_id, created_at);

ALTER TABLE focus_plan ENABLE ROW LEVEL SECURITY;
ALTER TABLE focus_plan FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON focus_plan USING (workspace_id = colony_ws() OR colony_system())
    WITH CHECK (workspace_id = colony_ws() OR colony_system());
ALTER TABLE focus_plan_revision ENABLE ROW LEVEL SECURITY;
ALTER TABLE focus_plan_revision FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON focus_plan_revision USING (workspace_id = colony_ws() OR colony_system())
    WITH CHECK (workspace_id = colony_ws() OR colony_system());
ALTER TABLE focus_plan_delete_request ENABLE ROW LEVEL SECURITY;
ALTER TABLE focus_plan_delete_request FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON focus_plan_delete_request USING (workspace_id = colony_ws() OR colony_system())
    WITH CHECK (workspace_id = colony_ws() OR colony_system());

-- +goose Down
DROP TABLE IF EXISTS focus_plan_delete_request;
DROP TABLE IF EXISTS focus_plan_revision;
DROP TABLE IF EXISTS focus_plan;
