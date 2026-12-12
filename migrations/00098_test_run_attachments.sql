-- +goose Up
-- Test-run attachments (Focus plan, docs/27 §10.5, Q-59 option A): a failed
-- case's screenshot, video or trace lives in the file store as an
-- "artifact": no channel, an expiry (14 days by default), readable through
-- the test run only. Expand only: channel_id becomes nullable for
-- artifacts, every existing row is an upload.
ALTER TABLE file ALTER COLUMN channel_id DROP NOT NULL;
ALTER TABLE file
    ADD COLUMN kind text NOT NULL DEFAULT 'upload' CHECK (kind IN ('upload', 'artifact')),
    ADD COLUMN expires_at timestamptz,
    ADD CONSTRAINT file_upload_has_channel CHECK (kind = 'artifact' OR channel_id IS NOT NULL);
CREATE INDEX file_artifact_expiry ON file (expires_at) WHERE kind = 'artifact' AND deleted_at IS NULL;

-- Which artifacts a run's runner uploaded for the run: a case may only
-- point at these, and the run's readers may only download these.
CREATE TABLE test_run_attachment (
    workspace_id uuid NOT NULL REFERENCES workspace(id),
    run_id       uuid NOT NULL REFERENCES test_run(id),
    file_id      uuid NOT NULL REFERENCES file(id),
    created_at   timestamptz NOT NULL,
    PRIMARY KEY (run_id, file_id)
);
CREATE INDEX test_run_attachment_file ON test_run_attachment (file_id);
ALTER TABLE test_run_attachment ENABLE ROW LEVEL SECURITY;
ALTER TABLE test_run_attachment FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON test_run_attachment USING (workspace_id = colony_ws() OR colony_system())
    WITH CHECK (workspace_id = colony_ws() OR colony_system());
CREATE TRIGGER test_run_attachment_append_only BEFORE UPDATE OR DELETE ON test_run_attachment
    FOR EACH ROW EXECUTE FUNCTION colony_append_only();

-- +goose Down
DROP TABLE IF EXISTS test_run_attachment;
DROP INDEX IF EXISTS file_artifact_expiry;
ALTER TABLE file DROP CONSTRAINT IF EXISTS file_upload_has_channel;
-- Artifacts have no channel; the NOT NULL comes back only without them.
ALTER TABLE file DROP COLUMN IF EXISTS expires_at;
ALTER TABLE file DROP COLUMN IF EXISTS kind;
