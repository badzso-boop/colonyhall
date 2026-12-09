-- +goose Up
-- Test runs and their per-test results (Focus plan, docs/27 §10.5, §13.2).
-- A run comes from a guard (an agent's run or `colony test`), from CI
-- (status and link only) or from a person's "run again" request, which a
-- guard claims. project_id, plan_id and work_item_id point at the Focus
-- objects; their foreign keys come with those tables' own migrations.
--
-- Both tables are append-only (migrations/RULES.md DB-04): of a run only
-- its state columns change, a case result never changes.
CREATE TABLE test_run (
    id           uuid PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES workspace(id),
    project_id   uuid,
    plan_id      uuid,
    work_item_id uuid,
    source       text NOT NULL CHECK (source IN ('guard', 'ci', 'human')),
    host_id      uuid REFERENCES host(id),
    requested_by uuid NOT NULL REFERENCES actor(id),
    runner_id    uuid REFERENCES actor(id),
    ref          text NOT NULL DEFAULT '',
    commit_sha   text NOT NULL DEFAULT '',
    level        text NOT NULL CHECK (level IN ('unit', 'integration', 'e2e')),
    command      text NOT NULL DEFAULT '',
    format       text NOT NULL DEFAULT '',
    status       text NOT NULL CHECK (status IN ('queued', 'running', 'passed', 'failed', 'error', 'cancelled')),
    exit_code    integer,
    url          text NOT NULL DEFAULT '',
    total        integer NOT NULL DEFAULT 0,
    passed       integer NOT NULL DEFAULT 0,
    failed       integer NOT NULL DEFAULT 0,
    skipped      integer NOT NULL DEFAULT 0,
    flaky        integer NOT NULL DEFAULT 0,
    duration_ms  bigint NOT NULL DEFAULT 0,
    created_at   timestamptz NOT NULL,
    started_at   timestamptz,
    finished_at  timestamptz
);
CREATE INDEX test_run_ws_created ON test_run (workspace_id, created_at DESC);
CREATE INDEX test_run_commit ON test_run (workspace_id, project_id, level, commit_sha) WHERE commit_sha <> '';
CREATE INDEX test_run_queued ON test_run (workspace_id, host_id, created_at) WHERE status = 'queued';
ALTER TABLE test_run ENABLE ROW LEVEL SECURITY;
ALTER TABLE test_run FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON test_run USING (workspace_id = colony_ws() OR colony_system())
    WITH CHECK (workspace_id = colony_ws() OR colony_system());
CREATE TRIGGER test_run_append_only BEFORE UPDATE OR DELETE ON test_run
    FOR EACH ROW EXECUTE FUNCTION colony_append_only('status', 'exit_code', 'runner_id', 'total', 'passed',
        'failed', 'skipped', 'flaky', 'duration_ms', 'started_at', 'finished_at');

CREATE TABLE test_case_result (
    id           uuid PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES workspace(id),
    run_id       uuid NOT NULL REFERENCES test_run(id),
    seq          integer NOT NULL,
    file         text NOT NULL DEFAULT '',
    name         text NOT NULL,
    status       text NOT NULL CHECK (status IN ('passed', 'failed', 'skipped')),
    duration_ms  bigint NOT NULL DEFAULT 0,
    message      text NOT NULL DEFAULT '',
    location     text NOT NULL DEFAULT '',
    retried      boolean NOT NULL DEFAULT false,
    attachments  jsonb NOT NULL DEFAULT '[]',
    created_at   timestamptz NOT NULL,
    UNIQUE (run_id, file, name),
    UNIQUE (run_id, seq)
);
ALTER TABLE test_case_result ENABLE ROW LEVEL SECURITY;
ALTER TABLE test_case_result FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON test_case_result USING (workspace_id = colony_ws() OR colony_system())
    WITH CHECK (workspace_id = colony_ws() OR colony_system());
CREATE TRIGGER test_case_result_append_only BEFORE UPDATE OR DELETE ON test_case_result
    FOR EACH ROW EXECUTE FUNCTION colony_append_only();

-- +goose Down
DROP TABLE IF EXISTS test_case_result;
DROP TABLE IF EXISTS test_run;
