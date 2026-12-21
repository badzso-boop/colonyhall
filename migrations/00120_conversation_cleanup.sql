-- +goose Up
-- Issue 131: an admin deletes a channel with a mark (never a hard delete;
-- messages are append-only); a person closes a DM for themselves. A closed DM
-- stays hidden while the channel's msg_count is still the closed_msg_count
-- noted at closing, so a new message brings it back without a write on send.
ALTER TABLE channel
    ADD COLUMN deleted_at TIMESTAMPTZ,
    ADD COLUMN deleted_by UUID REFERENCES actor(id);
ALTER TABLE channel_member ADD COLUMN closed_msg_count BIGINT;

-- +goose Down
ALTER TABLE channel_member DROP COLUMN IF EXISTS closed_msg_count;
ALTER TABLE channel DROP COLUMN IF EXISTS deleted_by, DROP COLUMN IF EXISTS deleted_at;
