-- +goose Up
-- Issue #107: custom MCP server projects uploaded or cloned on the guard.

ALTER TABLE connector ADD COLUMN custom_project boolean NOT NULL DEFAULT false;
ALTER TABLE connector ADD COLUMN active_version integer NOT NULL DEFAULT 0;

ALTER TABLE connector DROP CONSTRAINT IF EXISTS connector_stdio_check;
ALTER TABLE connector ADD CONSTRAINT connector_stdio_check
    CHECK (kind <> 'stdio' OR (host_id IS NOT NULL AND (custom_project OR length(command) BETWEEN 1 AND 500)));

CREATE TABLE connector_version (
    id               uuid PRIMARY KEY,
    workspace_id     uuid NOT NULL REFERENCES workspace(id),
    connector_id     uuid NOT NULL REFERENCES connector(id) ON DELETE CASCADE,
    version          integer NOT NULL CHECK (version > 0),
    source_kind      text NOT NULL CHECK (source_kind IN ('archive', 'git')),
    archive_sha256   text NOT NULL DEFAULT '',
    archive_format   text NOT NULL DEFAULT '' CHECK (archive_format IN ('', 'zip', 'tar.gz')),
    archive_size     bigint NOT NULL DEFAULT 0 CHECK (archive_size >= 0),
    git_url          text NOT NULL DEFAULT '',
    git_ref          text NOT NULL DEFAULT '',
    runtime          text NOT NULL CHECK (runtime IN ('node', 'python')),
    install_command  text NOT NULL DEFAULT '',
    build_command    text NOT NULL DEFAULT '',
    start_command    text NOT NULL CHECK (length(start_command) BETWEEN 1 AND 500),
    start_args       jsonb NOT NULL DEFAULT '[]'::jsonb,
    risk_accepted_by uuid REFERENCES actor(id),
    risk_accepted_at timestamptz,
    created_by       uuid NOT NULL REFERENCES actor(id),
    created_at       timestamptz NOT NULL,
    UNIQUE (connector_id, version)
);
CREATE INDEX connector_version_ws_idx ON connector_version (workspace_id, connector_id, version DESC);
CREATE INDEX connector_version_sha_idx ON connector_version (archive_sha256) WHERE archive_sha256 <> '';

ALTER TABLE connector_version ENABLE ROW LEVEL SECURITY;
ALTER TABLE connector_version FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON connector_version USING (workspace_id = colony_ws() OR colony_system())
    WITH CHECK (workspace_id = colony_ws() OR colony_system());

-- +goose Down
DROP TABLE IF EXISTS connector_version;

ALTER TABLE connector DROP CONSTRAINT IF EXISTS connector_stdio_check;
DELETE FROM connector WHERE custom_project = true;
ALTER TABLE connector DROP COLUMN IF EXISTS active_version;
ALTER TABLE connector DROP COLUMN IF EXISTS custom_project;
ALTER TABLE connector ADD CONSTRAINT connector_stdio_check
    CHECK (kind <> 'stdio' OR (host_id IS NOT NULL AND length(command) BETWEEN 1 AND 500));
