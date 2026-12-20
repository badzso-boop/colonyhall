-- +goose Up
-- Issue #104: OAuth 2.0 sign-in for remote MCP connectors (PKCE, metadata
-- discovery, dynamic client registration, token storage and refresh).

ALTER TABLE workspace_secret DROP CONSTRAINT workspace_secret_kind_check;
ALTER TABLE workspace_secret ADD CONSTRAINT workspace_secret_kind_check
    CHECK (kind IN ('connector_token', 'connector_header', 'connector_basic',
                    'connector_oauth_client', 'connector_oauth_token',
                    'ai_api_key', 'repo_deploy_key', 'repo_token'));

ALTER TABLE connector DROP CONSTRAINT connector_auth_check;
ALTER TABLE connector ADD CONSTRAINT connector_auth_check
    CHECK (auth IN ('none', 'bearer', 'header', 'basic', 'oauth'));

ALTER TABLE connector DROP CONSTRAINT connector_state_check;
ALTER TABLE connector ADD CONSTRAINT connector_state_check
    CHECK (state IN ('new', 'ok', 'error', 'needs_login'));

ALTER TABLE connector ADD COLUMN oauth_client_id text NOT NULL DEFAULT '';
ALTER TABLE connector ADD COLUMN oauth_client_secret_id uuid REFERENCES workspace_secret(id);
ALTER TABLE connector ADD COLUMN oauth_token_secret_id uuid REFERENCES workspace_secret(id);
ALTER TABLE connector ADD COLUMN oauth_scopes text NOT NULL DEFAULT '';
ALTER TABLE connector ADD COLUMN oauth_issuer text NOT NULL DEFAULT '';
ALTER TABLE connector ADD COLUMN oauth_token_endpoint text NOT NULL DEFAULT '';
ALTER TABLE connector ADD COLUMN oauth_notified boolean NOT NULL DEFAULT false;

-- Short-lived PKCE state for an in-flight OAuth authorization (10 minutes).
-- The state value is stored only as its SHA-256 hash; the PKCE verifier is
-- sealed with secretbox using the workspace and row as associated data.
CREATE TABLE workshop_oauth_pending (
    id                  uuid PRIMARY KEY,
    workspace_id        uuid NOT NULL REFERENCES workspace(id),
    connector_id        uuid NOT NULL REFERENCES connector(id),
    actor_id            uuid NOT NULL REFERENCES actor(id),
    state_hash          bytea NOT NULL UNIQUE,
    verifier_key_id     text NOT NULL,
    verifier_nonce      bytea NOT NULL,
    verifier_ciphertext bytea NOT NULL,
    token_endpoint      text NOT NULL,
    scopes              text NOT NULL DEFAULT '',
    issuer              text NOT NULL DEFAULT '',
    redirect_uri        text NOT NULL,
    expires_at          timestamptz NOT NULL,
    created_at          timestamptz NOT NULL
);
CREATE INDEX workshop_oauth_pending_expires_idx ON workshop_oauth_pending (expires_at);
ALTER TABLE workshop_oauth_pending ENABLE ROW LEVEL SECURITY;
ALTER TABLE workshop_oauth_pending FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON workshop_oauth_pending USING (workspace_id = colony_ws() OR colony_system())
    WITH CHECK (workspace_id = colony_ws() OR colony_system());

ALTER TABLE activity_item DROP CONSTRAINT activity_item_kind_check;
ALTER TABLE activity_item ADD CONSTRAINT activity_item_kind_check
    CHECK (kind IN ('mention', 'thread_reply', 'reaction', 'approval', 'question', 'important', 'reminder', 'operator_access', 'connector_login'));

-- +goose Down
DELETE FROM activity_item WHERE kind = 'connector_login';
ALTER TABLE activity_item DROP CONSTRAINT activity_item_kind_check;
ALTER TABLE activity_item ADD CONSTRAINT activity_item_kind_check
    CHECK (kind IN ('mention', 'thread_reply', 'reaction', 'approval', 'question', 'important', 'reminder', 'operator_access'));

DROP TABLE IF EXISTS workshop_oauth_pending;

ALTER TABLE connector DROP COLUMN oauth_notified;
ALTER TABLE connector DROP COLUMN oauth_token_endpoint;
ALTER TABLE connector DROP COLUMN oauth_issuer;
ALTER TABLE connector DROP COLUMN oauth_scopes;
ALTER TABLE connector DROP COLUMN oauth_token_secret_id;
ALTER TABLE connector DROP COLUMN oauth_client_secret_id;
ALTER TABLE connector DROP COLUMN oauth_client_id;

UPDATE connector SET state = 'error' WHERE state = 'needs_login';
ALTER TABLE connector DROP CONSTRAINT connector_state_check;
ALTER TABLE connector ADD CONSTRAINT connector_state_check
    CHECK (state IN ('new', 'ok', 'error'));

UPDATE connector SET auth = 'none' WHERE auth = 'oauth';
ALTER TABLE connector DROP CONSTRAINT connector_auth_check;
ALTER TABLE connector ADD CONSTRAINT connector_auth_check
    CHECK (auth IN ('none', 'bearer', 'header', 'basic'));

DELETE FROM workspace_secret WHERE kind IN ('connector_oauth_client', 'connector_oauth_token');
ALTER TABLE workspace_secret DROP CONSTRAINT workspace_secret_kind_check;
ALTER TABLE workspace_secret ADD CONSTRAINT workspace_secret_kind_check
    CHECK (kind IN ('connector_token', 'connector_header', 'connector_basic',
                    'ai_api_key', 'repo_deploy_key', 'repo_token'));
