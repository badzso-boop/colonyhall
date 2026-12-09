-- +goose Up
-- The Focus plan, part 1 (docs/27-fokusz-agent-hierarchia-terv.md 6, 13.2):
-- projects as server objects, so agents can fetch a project's rules and the
-- later Focus parts (plans, work items, test runs, deploys) can point at one.
-- Behind COLONY_FEATURE_FOCUS; the tables are only added, so the migration
-- runs whether the switch is on or off.

-- A project: its name (a slug, unique in the workspace), what it is, its
-- commands and the channel its cards go to. Archived, never deleted.
CREATE TABLE project (
    id            uuid PRIMARY KEY,
    workspace_id  uuid NOT NULL,
    name          text NOT NULL CHECK (name ~ '^[a-z0-9][a-z0-9-]{0,62}$'),
    description   text NOT NULL DEFAULT '' CHECK (length(description) <= 500),
    types         text[] NOT NULL DEFAULT '{}',
    commands      jsonb NOT NULL DEFAULT '{}',
    test_commands jsonb NOT NULL DEFAULT '[]',
    channel_id    uuid,
    created_by    uuid NOT NULL,
    created_at    timestamptz NOT NULL,
    updated_at    timestamptz NOT NULL,
    archived_at   timestamptz,
    CONSTRAINT project_id_workspace_key UNIQUE (id, workspace_id),
    CONSTRAINT project_channel_ws_fkey FOREIGN KEY (channel_id, workspace_id) REFERENCES channel (id, workspace_id),
    CONSTRAINT project_created_by_ws_fkey FOREIGN KEY (created_by, workspace_id) REFERENCES actor (id, workspace_id)
);
CREATE UNIQUE INDEX project_name_idx ON project (workspace_id, name);

-- The project's repositories (replaced as a whole when the project is edited).
CREATE TABLE project_repo (
    id             uuid PRIMARY KEY,
    workspace_id   uuid NOT NULL,
    project_id     uuid NOT NULL,
    url            text NOT NULL CHECK (length(url) BETWEEN 1 AND 500),
    default_branch text NOT NULL DEFAULT 'main' CHECK (length(default_branch) BETWEEN 1 AND 200),
    provider       text NOT NULL CHECK (provider IN ('github', 'gitea', 'other')),
    position       int NOT NULL DEFAULT 0,
    CONSTRAINT project_repo_project_ws_fkey FOREIGN KEY (project_id, workspace_id) REFERENCES project (id, workspace_id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX project_repo_url_idx ON project_repo (project_id, url);

-- Where a machine keeps a checkout of the project (reported by the guard,
-- inside its guard.yaml roots). One row per machine and path.
CREATE TABLE project_location (
    id           uuid PRIMARY KEY,
    workspace_id uuid NOT NULL,
    project_id   uuid NOT NULL,
    host_id      uuid NOT NULL REFERENCES host (id) ON DELETE CASCADE,
    path         text NOT NULL CHECK (length(path) BETWEEN 1 AND 1000),
    reported_at  timestamptz NOT NULL,
    CONSTRAINT project_location_project_ws_fkey FOREIGN KEY (project_id, workspace_id) REFERENCES project (id, workspace_id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX project_location_host_path_idx ON project_location (project_id, host_id, path);

-- The project's rules: a sectioned Markdown document, one row per saved
-- version. Append-only: saving makes a new version, work items point at a
-- version number, nothing is ever overwritten.
CREATE TABLE project_rules_version (
    id           uuid PRIMARY KEY,
    workspace_id uuid NOT NULL,
    project_id   uuid NOT NULL,
    version      int NOT NULL CHECK (version > 0),
    sections     jsonb NOT NULL,
    note         text NOT NULL DEFAULT '' CHECK (length(note) <= 300),
    author_id    uuid NOT NULL,
    created_at   timestamptz NOT NULL,
    CONSTRAINT project_rules_version_project_ws_fkey FOREIGN KEY (project_id, workspace_id) REFERENCES project (id, workspace_id),
    CONSTRAINT project_rules_version_author_ws_fkey FOREIGN KEY (author_id, workspace_id) REFERENCES actor (id, workspace_id)
);
CREATE UNIQUE INDEX project_rules_version_idx ON project_rules_version (project_id, version);
CREATE TRIGGER project_rules_version_append_only BEFORE UPDATE OR DELETE ON project_rules_version
    FOR EACH ROW EXECUTE FUNCTION colony_append_only();

-- Where the project may be deployed (docs/27 10.3). Used from part 13 on;
-- here only kept. Secrets: their names only, the values stay on the machine
-- (13.6).
CREATE TABLE project_environment (
    id           uuid PRIMARY KEY,
    workspace_id uuid NOT NULL,
    project_id   uuid NOT NULL,
    name         text NOT NULL CHECK (name ~ '^[a-z0-9][a-z0-9-]{0,62}$'),
    kind         text NOT NULL CHECK (kind IN ('preview', 'compose-remote', 'script', 'static')),
    production   boolean NOT NULL DEFAULT false,
    host_id      uuid REFERENCES host (id) ON DELETE SET NULL,
    ref          text NOT NULL DEFAULT '' CHECK (length(ref) <= 500),
    url          text NOT NULL DEFAULT '' CHECK (length(url) <= 500),
    approval     text NOT NULL DEFAULT 'always' CHECK (approval IN ('none', 'first', 'always', 'human_only')),
    lease        text NOT NULL DEFAULT '' CHECK (length(lease) <= 100),
    ttl_minutes  int NOT NULL DEFAULT 0 CHECK (ttl_minutes >= 0),
    secret_names text[] NOT NULL DEFAULT '{}',
    created_at   timestamptz NOT NULL,
    updated_at   timestamptz NOT NULL,
    CONSTRAINT project_environment_project_ws_fkey FOREIGN KEY (project_id, workspace_id) REFERENCES project (id, workspace_id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX project_environment_name_idx ON project_environment (project_id, name);

-- The project's test suites (docs/27 10.2): kind and path in the repository.
-- Used from part 12 on; here only kept.
CREATE TABLE project_test_suite (
    id           uuid PRIMARY KEY,
    workspace_id uuid NOT NULL,
    project_id   uuid NOT NULL,
    kind         text NOT NULL CHECK (kind IN ('unit', 'api', 'web', 'cli', 'e2e', 'other')),
    path         text NOT NULL CHECK (length(path) BETWEEN 1 AND 500),
    command      text NOT NULL DEFAULT '' CHECK (length(command) <= 500),
    created_at   timestamptz NOT NULL,
    CONSTRAINT project_test_suite_project_ws_fkey FOREIGN KEY (project_id, workspace_id) REFERENCES project (id, workspace_id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX project_test_suite_path_idx ON project_test_suite (project_id, kind, path);

ALTER TABLE project ENABLE ROW LEVEL SECURITY;
ALTER TABLE project FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON project USING (workspace_id = colony_ws() OR colony_system())
    WITH CHECK (workspace_id = colony_ws() OR colony_system());
ALTER TABLE project_repo ENABLE ROW LEVEL SECURITY;
ALTER TABLE project_repo FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON project_repo USING (workspace_id = colony_ws() OR colony_system())
    WITH CHECK (workspace_id = colony_ws() OR colony_system());
ALTER TABLE project_location ENABLE ROW LEVEL SECURITY;
ALTER TABLE project_location FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON project_location USING (workspace_id = colony_ws() OR colony_system())
    WITH CHECK (workspace_id = colony_ws() OR colony_system());
ALTER TABLE project_rules_version ENABLE ROW LEVEL SECURITY;
ALTER TABLE project_rules_version FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON project_rules_version USING (workspace_id = colony_ws() OR colony_system())
    WITH CHECK (workspace_id = colony_ws() OR colony_system());
ALTER TABLE project_environment ENABLE ROW LEVEL SECURITY;
ALTER TABLE project_environment FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON project_environment USING (workspace_id = colony_ws() OR colony_system())
    WITH CHECK (workspace_id = colony_ws() OR colony_system());
ALTER TABLE project_test_suite ENABLE ROW LEVEL SECURITY;
ALTER TABLE project_test_suite FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON project_test_suite USING (workspace_id = colony_ws() OR colony_system())
    WITH CHECK (workspace_id = colony_ws() OR colony_system());

-- +goose Down
DROP TABLE IF EXISTS project_test_suite;
DROP TABLE IF EXISTS project_environment;
DROP TABLE IF EXISTS project_rules_version;
DROP TABLE IF EXISTS project_location;
DROP TABLE IF EXISTS project_repo;
DROP TABLE IF EXISTS project;
