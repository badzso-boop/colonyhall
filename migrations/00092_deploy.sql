-- +goose Up
-- The Focus plan, part 13 (docs/27-fokusz-agent-hierarchia-terv.md §10.3, §13.1-13.2, §13.6, §17.10, F6):
-- Agent-requested and human-triggered deploys executed by the target machine's guard,
-- with per-environment approval modes, mandatory lease checks, TTL expiry, and append-only run logs.
-- Behind COLONY_FEATURE_FOCUS (tables still migrate cleanly when off).

CREATE TABLE deploy_request (
    id               uuid PRIMARY KEY,
    workspace_id     uuid NOT NULL,
    project_id       uuid NOT NULL,
    environment_id   uuid NOT NULL,
    environment_name text NOT NULL CHECK (length(environment_name) BETWEEN 1 AND 63),
    kind             text NOT NULL CHECK (kind IN ('preview', 'compose-remote', 'script', 'static')),
    production       boolean NOT NULL DEFAULT false,
    host_id          uuid,
    command_path     text NOT NULL DEFAULT '',
    url              text NOT NULL DEFAULT '',
    lease_name       text NOT NULL DEFAULT '',
    ttl_minutes      int NOT NULL DEFAULT 0 CHECK (ttl_minutes >= 0),
    secret_names     text[] NOT NULL DEFAULT '{}',
    plan_id          uuid,
    work_item_id     uuid,
    git_ref          text NOT NULL CHECK (length(git_ref) BETWEEN 1 AND 255),
    commit_sha       text NOT NULL DEFAULT '',
    requested_by     uuid NOT NULL,
    state            text NOT NULL CHECK (state IN ('awaiting_approval', 'rejected', 'queued', 'running', 'succeeded', 'failed', 'error', 'stopped', 'cancelled')),
    approval_mode    text NOT NULL CHECK (approval_mode IN ('none', 'first', 'always', 'human_only')),
    approved_by      uuid,
    approved_at      timestamptz,
    decision_reason  text NOT NULL DEFAULT '',
    run_id           text NOT NULL DEFAULT '',
    lease_id         uuid,
    expires_at       timestamptz,
    exit_code        int,
    error_message    text NOT NULL DEFAULT '',
    started_at       timestamptz,
    finished_at      timestamptz,
    stopped_at       timestamptz,
    teardown_pending boolean NOT NULL DEFAULT false,
    created_at       timestamptz NOT NULL,
    updated_at       timestamptz NOT NULL,
    CONSTRAINT deploy_request_id_ws_unique UNIQUE (id, workspace_id),
    CONSTRAINT deploy_request_project_ws_fkey FOREIGN KEY (project_id, workspace_id) REFERENCES project (id, workspace_id),
    CONSTRAINT deploy_request_requested_by_ws_fkey FOREIGN KEY (requested_by, workspace_id) REFERENCES actor (id, workspace_id),
    CONSTRAINT deploy_request_approved_by_ws_fkey FOREIGN KEY (approved_by, workspace_id) REFERENCES actor (id, workspace_id)
);

CREATE INDEX deploy_request_ws_created_idx ON deploy_request (workspace_id, created_at DESC, id DESC);
CREATE INDEX deploy_request_project_idx ON deploy_request (workspace_id, project_id, created_at DESC);
CREATE INDEX deploy_request_host_queued_idx ON deploy_request (host_id, state, created_at) WHERE state = 'queued';
CREATE INDEX deploy_request_expires_idx ON deploy_request (expires_at) WHERE expires_at IS NOT NULL AND state IN ('running', 'succeeded');

ALTER TABLE deploy_request ENABLE ROW LEVEL SECURITY;
ALTER TABLE deploy_request FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON deploy_request USING (workspace_id = colony_ws() OR colony_system())
    WITH CHECK (workspace_id = colony_ws() OR colony_system());

CREATE TABLE deploy_run_log (
    id           uuid PRIMARY KEY,
    workspace_id uuid NOT NULL,
    deploy_id    uuid NOT NULL,
    seq          int NOT NULL CHECK (seq > 0),
    stream       text NOT NULL CHECK (stream IN ('stdout', 'stderr', 'system')),
    line         text NOT NULL,
    created_at   timestamptz NOT NULL,
    CONSTRAINT deploy_run_log_deploy_ws_fkey FOREIGN KEY (deploy_id, workspace_id) REFERENCES deploy_request (id, workspace_id),
    CONSTRAINT deploy_run_log_seq_unique UNIQUE (workspace_id, deploy_id, seq)
);

CREATE INDEX deploy_run_log_deploy_seq_idx ON deploy_run_log (workspace_id, deploy_id, seq);

CREATE TRIGGER deploy_run_log_append_only BEFORE UPDATE OR DELETE ON deploy_run_log
    FOR EACH ROW EXECUTE FUNCTION colony_append_only();

ALTER TABLE deploy_run_log ENABLE ROW LEVEL SECURITY;
ALTER TABLE deploy_run_log FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON deploy_run_log USING (workspace_id = colony_ws() OR colony_system())
    WITH CHECK (workspace_id = colony_ws() OR colony_system());

-- +goose Down
DROP TABLE IF EXISTS deploy_run_log;
DROP TABLE IF EXISTS deploy_request;
