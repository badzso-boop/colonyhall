-- +goose Up
-- The Focus plan, 13.10 (a deferred item): how the server merges an item's
-- pull request into the plan branch, per project: a merge commit (the
-- default, as before) or a squash. Behind COLONY_FEATURE_FOCUS; a column
-- only, so the migration runs whether the switch is on or off.
ALTER TABLE project ADD COLUMN merge_style text NOT NULL DEFAULT 'merge' CHECK (merge_style IN ('merge', 'squash'));

-- +goose Down
ALTER TABLE project DROP COLUMN IF EXISTS merge_style;
