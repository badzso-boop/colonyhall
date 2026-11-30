-- +goose Up
-- Per-member archive of a conversation (a DM or a channel): one person hides
-- it from their own list and cannot write in it any more, while the other
-- members keep it live. Unrelated to the admin's global channel archive
-- (channel.archived_at). An admin closes an agent-to-agent DM for both
-- agents at once (they have no UI to do it themselves).
--
-- Append-only: every archive and unarchive is a new row, never an update;
-- an actor's state in a conversation is its latest row (highest seq).
CREATE TABLE conversation_archive (
    id           uuid PRIMARY KEY,
    seq          bigint GENERATED ALWAYS AS IDENTITY,
    workspace_id uuid NOT NULL,
    channel_id   uuid NOT NULL,
    actor_id     uuid NOT NULL,
    archived     boolean NOT NULL,
    changed_by   uuid NOT NULL,
    changed_at   timestamptz NOT NULL,
    CONSTRAINT conversation_archive_channel_ws_fkey FOREIGN KEY (channel_id, workspace_id) REFERENCES channel (id, workspace_id),
    CONSTRAINT conversation_archive_actor_ws_fkey FOREIGN KEY (actor_id, workspace_id) REFERENCES actor (id, workspace_id),
    CONSTRAINT conversation_archive_by_ws_fkey FOREIGN KEY (changed_by, workspace_id) REFERENCES actor (id, workspace_id)
);

CREATE INDEX conversation_archive_actor_idx ON conversation_archive (actor_id, channel_id, seq DESC);
CREATE INDEX conversation_archive_channel_idx ON conversation_archive (channel_id, actor_id, seq DESC);

ALTER TABLE conversation_archive ENABLE ROW LEVEL SECURITY;
ALTER TABLE conversation_archive FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON conversation_archive USING (workspace_id = colony_ws() OR colony_system())
    WITH CHECK (workspace_id = colony_ws() OR colony_system());

-- +goose Down
DROP TABLE IF EXISTS conversation_archive;
