-- +goose Up
-- Focus 02 (docs/27 §19): agent sessions, structured state versions,
-- append-only decision log, name history, and expand-contract backfill from agent_note.

CREATE TABLE agent_session (
    id                  uuid PRIMARY KEY,
    workspace_id        uuid NOT NULL REFERENCES workspace(id),
    thread_root_id      uuid NOT NULL REFERENCES message(id),
    owner_agent_id      uuid NOT NULL REFERENCES actor(id),
    name                text NOT NULL,
    unnamed             boolean NOT NULL DEFAULT false,
    plan_id             uuid,
    work_item_id        uuid,
    project_id          uuid,
    status              text NOT NULL CHECK (status IN ('planning', 'active', 'waiting', 'blocked', 'paused', 'done', 'abandoned')),
    previous_status     text NOT NULL DEFAULT '',
    blocker_waiting_for text NOT NULL DEFAULT '',
    blocker_ref         text NOT NULL DEFAULT '',
    goal                text NOT NULL DEFAULT '',
    current_version     integer NOT NULL DEFAULT 0,
    stale               boolean NOT NULL DEFAULT false,
    handover_from_id    uuid,
    handover_to_id      uuid,
    handover_pending    boolean NOT NULL DEFAULT false,
    created_at          timestamptz NOT NULL,
    updated_at          timestamptz NOT NULL
);

CREATE UNIQUE INDEX agent_session_open_name_idx
    ON agent_session (workspace_id, name)
    WHERE status NOT IN ('done', 'abandoned');

CREATE UNIQUE INDEX agent_session_open_owner_thread_idx
    ON agent_session (workspace_id, thread_root_id, owner_agent_id)
    WHERE status NOT IN ('done', 'abandoned');

CREATE INDEX agent_session_list_idx
    ON agent_session (workspace_id, updated_at DESC, id DESC);

CREATE INDEX agent_session_blocker_idx
    ON agent_session (workspace_id, blocker_ref)
    WHERE blocker_ref <> '' AND status NOT IN ('done', 'abandoned');

ALTER TABLE agent_session ENABLE ROW LEVEL SECURITY;
ALTER TABLE agent_session FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON agent_session USING (workspace_id = colony_ws() OR colony_system())
    WITH CHECK (workspace_id = colony_ws() OR colony_system());

CREATE TABLE agent_session_state_version (
    id                uuid PRIMARY KEY,
    workspace_id      uuid NOT NULL REFERENCES workspace(id),
    session_id        uuid NOT NULL REFERENCES agent_session(id),
    version           integer NOT NULL,
    goal              text NOT NULL DEFAULT '',
    status            text NOT NULL CHECK (status IN ('planning', 'active', 'waiting', 'blocked', 'paused', 'done', 'abandoned')),
    progress          jsonb NOT NULL DEFAULT '[]'::jsonb,
    blocker           jsonb,
    next              jsonb NOT NULL DEFAULT '[]'::jsonb,
    links             jsonb NOT NULL DEFAULT '[]'::jsonb,
    notes             text NOT NULL DEFAULT '',
    run_id            text NOT NULL DEFAULT '',
    updated_by_id     uuid NOT NULL REFERENCES actor(id),
    updated_by_handle text NOT NULL DEFAULT '',
    created_at        timestamptz NOT NULL,
    UNIQUE (session_id, version)
);

CREATE INDEX agent_session_state_lookup_idx
    ON agent_session_state_version (workspace_id, session_id, version DESC);

ALTER TABLE agent_session_state_version ENABLE ROW LEVEL SECURITY;
ALTER TABLE agent_session_state_version FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON agent_session_state_version USING (workspace_id = colony_ws() OR colony_system())
    WITH CHECK (workspace_id = colony_ws() OR colony_system());

CREATE TRIGGER agent_session_state_version_append_only BEFORE UPDATE OR DELETE ON agent_session_state_version
    FOR EACH ROW EXECUTE FUNCTION colony_append_only();

CREATE TABLE agent_session_log_entry (
    id           uuid PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES workspace(id),
    session_id   uuid NOT NULL REFERENCES agent_session(id),
    seq          integer NOT NULL,
    kind         text NOT NULL CHECK (kind IN ('decision', 'goal_changed', 'scope_cut', 'rule_exception', 'handover', 'status_change')),
    decision     text NOT NULL,
    rationale    text NOT NULL DEFAULT '',
    alternatives text NOT NULL DEFAULT '',
    refs         jsonb NOT NULL DEFAULT '[]'::jsonb,
    by_actor_id  uuid REFERENCES actor(id),
    by_label     text NOT NULL,
    promote      boolean NOT NULL DEFAULT false,
    created_at   timestamptz NOT NULL,
    UNIQUE (session_id, seq)
);

CREATE INDEX agent_session_log_lookup_idx
    ON agent_session_log_entry (workspace_id, session_id, seq ASC);

ALTER TABLE agent_session_log_entry ENABLE ROW LEVEL SECURITY;
ALTER TABLE agent_session_log_entry FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON agent_session_log_entry USING (workspace_id = colony_ws() OR colony_system())
    WITH CHECK (workspace_id = colony_ws() OR colony_system());

CREATE TRIGGER agent_session_log_entry_append_only BEFORE UPDATE OR DELETE ON agent_session_log_entry
    FOR EACH ROW EXECUTE FUNCTION colony_append_only();

CREATE TABLE agent_session_log_promotion (
    entry_id             uuid PRIMARY KEY REFERENCES agent_session_log_entry(id),
    workspace_id         uuid NOT NULL REFERENCES workspace(id),
    state                text NOT NULL CHECK (state IN ('pending', 'approved', 'rejected')),
    promoted_decision_id uuid REFERENCES decision(id),
    decided_by_id        uuid REFERENCES actor(id),
    decided_at           timestamptz
);

ALTER TABLE agent_session_log_promotion ENABLE ROW LEVEL SECURITY;
ALTER TABLE agent_session_log_promotion FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON agent_session_log_promotion USING (workspace_id = colony_ws() OR colony_system())
    WITH CHECK (workspace_id = colony_ws() OR colony_system());

CREATE TABLE agent_session_name_history (
    id            uuid PRIMARY KEY,
    workspace_id  uuid NOT NULL REFERENCES workspace(id),
    session_id    uuid NOT NULL REFERENCES agent_session(id),
    old_name      text NOT NULL,
    new_name      text NOT NULL,
    changed_by_id uuid NOT NULL REFERENCES actor(id),
    created_at    timestamptz NOT NULL
);

CREATE INDEX agent_session_name_history_idx
    ON agent_session_name_history (workspace_id, session_id, created_at ASC);

ALTER TABLE agent_session_name_history ENABLE ROW LEVEL SECURITY;
ALTER TABLE agent_session_name_history FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON agent_session_name_history USING (workspace_id = colony_ws() OR colony_system())
    WITH CHECK (workspace_id = colony_ws() OR colony_system());

CREATE TRIGGER agent_session_name_history_append_only BEFORE UPDATE OR DELETE ON agent_session_name_history
    FOR EACH ROW EXECUTE FUNCTION colony_append_only();

-- §19.10: flag end-of-run replies that omit the unified format.
ALTER TABLE agent_run ADD COLUMN non_conforming_reply boolean NOT NULL DEFAULT false;

-- §19.12: migrate existing latest agent_note per (workspace, agent, thread) to agent_session.
-- +goose StatementBegin
DO $$
BEGIN
    SET LOCAL colony.system = 'on';

    WITH latest_notes AS (
        SELECT DISTINCT ON (workspace_id, agent_id, thread_root_id)
            id, workspace_id, agent_id, thread_root_id, text, created_at
        FROM agent_note
        ORDER BY workspace_id, agent_id, thread_root_id, created_at DESC, id DESC
    ),
    numbered AS (
        SELECT
            ln.*,
            to_char(ln.created_at AT TIME ZONE 'UTC', 'YYYY-MM-DD') AS day_str,
            ROW_NUMBER() OVER (
                PARTITION BY ln.workspace_id, to_char(ln.created_at AT TIME ZONE 'UTC', 'YYYY-MM-DD')
                ORDER BY ln.created_at, ln.id
            ) AS rn
        FROM latest_notes ln
    ),
    ins_sessions AS (
        INSERT INTO agent_session (
            id, workspace_id, thread_root_id, owner_agent_id,
            name, unnamed, status, goal, current_version, stale,
            created_at, updated_at
        )
        SELECT
            n.id,
            n.workspace_id,
            n.thread_root_id,
            n.agent_id,
            CASE
                WHEN n.rn = 1 THEN 'untitled-' || n.day_str
                ELSE 'untitled-' || n.day_str || '-' || substr(replace(n.id::text, '-', ''), 1, 6)
            END,
            true,
            'active',
            '',
            1,
            false,
            n.created_at,
            n.created_at
        FROM numbered n
        RETURNING id, workspace_id, owner_agent_id, created_at
    )
    INSERT INTO agent_session_state_version (
        id, workspace_id, session_id, version, goal, status,
        progress, next, links, notes, updated_by_id, updated_by_handle, created_at
    )
    SELECT
        s.id,
        s.workspace_id,
        s.id,
        1,
        '',
        'active',
        '[]'::jsonb,
        '[]'::jsonb,
        '[]'::jsonb,
        n.text,
        s.owner_agent_id,
        coalesce(a.handle, ''),
        s.created_at
    FROM ins_sessions s
    JOIN numbered n ON n.id = s.id
    LEFT JOIN actor a ON a.id = s.owner_agent_id;
END $$;
-- +goose StatementEnd

-- +goose Down
ALTER TABLE agent_run DROP COLUMN IF EXISTS non_conforming_reply;
DROP TRIGGER IF EXISTS agent_session_name_history_append_only ON agent_session_name_history;
DROP TABLE IF EXISTS agent_session_name_history;
DROP TABLE IF EXISTS agent_session_log_promotion;
DROP TRIGGER IF EXISTS agent_session_log_entry_append_only ON agent_session_log_entry;
DROP TABLE IF EXISTS agent_session_log_entry;
DROP TRIGGER IF EXISTS agent_session_state_version_append_only ON agent_session_state_version;
DROP TABLE IF EXISTS agent_session_state_version;
DROP TABLE IF EXISTS agent_session;
