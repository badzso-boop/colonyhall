-- +goose Up
-- The Focus plan, 19.3 and 13.7 (a deferred item): the session name of a
-- work item, given by the orchestrator at the breakdown (or derived from
-- the title); the coder's session in the item's thread inherits it.
-- Behind COLONY_FEATURE_FOCUS; a column only.
ALTER TABLE work_item ADD COLUMN session_name text NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE work_item DROP COLUMN IF EXISTS session_name;
