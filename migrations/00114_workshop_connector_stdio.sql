-- +goose Up
-- Issue #106: local (stdio) MCP servers managed by the guard on a host.

ALTER TABLE workspace_secret DROP CONSTRAINT workspace_secret_kind_check;
ALTER TABLE workspace_secret ADD CONSTRAINT workspace_secret_kind_check
    CHECK (kind IN ('connector_token', 'connector_header', 'connector_basic',
                    'connector_oauth_client', 'connector_oauth_token', 'connector_env',
                    'ai_api_key', 'repo_deploy_key', 'repo_token'));

ALTER TABLE connector DROP CONSTRAINT connector_kind_check;
ALTER TABLE connector ADD CONSTRAINT connector_kind_check
    CHECK (kind IN ('mcp', 'http', 'stdio'));

ALTER TABLE connector DROP CONSTRAINT connector_base_url_check;
ALTER TABLE connector ADD CONSTRAINT connector_base_url_check
    CHECK (kind = 'stdio' OR length(base_url) BETWEEN 1 AND 500);

ALTER TABLE connector ADD COLUMN host_id uuid REFERENCES host(id);
ALTER TABLE connector ADD COLUMN command text NOT NULL DEFAULT '';
ALTER TABLE connector ADD COLUMN args jsonb NOT NULL DEFAULT '[]'::jsonb;
ALTER TABLE connector ADD COLUMN env jsonb NOT NULL DEFAULT '{}'::jsonb;
ALTER TABLE connector ADD COLUMN secret_env jsonb NOT NULL DEFAULT '{}'::jsonb;
ALTER TABLE connector ADD COLUMN sandbox boolean NOT NULL DEFAULT true;
ALTER TABLE connector ADD COLUMN network jsonb NOT NULL DEFAULT '[]'::jsonb;

ALTER TABLE connector ADD CONSTRAINT connector_stdio_check
    CHECK (kind <> 'stdio' OR (host_id IS NOT NULL AND length(command) BETWEEN 1 AND 500));

CREATE INDEX connector_host_idx ON connector (workspace_id, host_id) WHERE kind = 'stdio' AND deleted_at IS NULL;

-- +goose Down
DROP INDEX IF EXISTS connector_host_idx;
ALTER TABLE connector DROP CONSTRAINT IF EXISTS connector_stdio_check;

DELETE FROM connector WHERE kind = 'stdio';
ALTER TABLE connector DROP COLUMN network;
ALTER TABLE connector DROP COLUMN sandbox;
ALTER TABLE connector DROP COLUMN secret_env;
ALTER TABLE connector DROP COLUMN env;
ALTER TABLE connector DROP COLUMN args;
ALTER TABLE connector DROP COLUMN command;
ALTER TABLE connector DROP COLUMN host_id;

ALTER TABLE connector DROP CONSTRAINT connector_base_url_check;
ALTER TABLE connector ADD CONSTRAINT connector_base_url_check
    CHECK (length(base_url) BETWEEN 1 AND 500);

ALTER TABLE connector DROP CONSTRAINT connector_kind_check;
ALTER TABLE connector ADD CONSTRAINT connector_kind_check
    CHECK (kind IN ('mcp', 'http'));

DELETE FROM workspace_secret WHERE kind = 'connector_env';
ALTER TABLE workspace_secret DROP CONSTRAINT workspace_secret_kind_check;
ALTER TABLE workspace_secret ADD CONSTRAINT workspace_secret_kind_check
    CHECK (kind IN ('connector_token', 'connector_header', 'connector_basic',
                    'connector_oauth_client', 'connector_oauth_token',
                    'ai_api_key', 'repo_deploy_key', 'repo_token'));
