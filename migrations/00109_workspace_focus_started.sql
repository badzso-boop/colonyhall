-- +goose Up
-- The Focus metrics count from when the workspace first ran with Focus on
-- (docs/27 13.14): the server sets focus_started_at at start-up with
-- COLONY_FEATURE_FOCUS=1 where it is still empty. Sessions and runs from
-- before (e.g. the sessions 00078 made from old agent notes) are left out
-- of the session metrics. Empty: the workspace's created_at.
ALTER TABLE workspace ADD COLUMN focus_started_at timestamptz;

-- +goose Down
ALTER TABLE workspace DROP COLUMN IF EXISTS focus_started_at;
