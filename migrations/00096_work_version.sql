-- +goose Up
-- Optimistic locking of work items and plan runs (docs/02, "Munkák és
-- karmester"): every write names the version it read and bumps it, so two
-- writers that read the same row (a person editing the item, the scheduler,
-- an event handler counting runs, the integration loop) cannot overwrite
-- each other's change.
-- Expand only: the columns have a default, old rows start at 0.

ALTER TABLE work_item ADD COLUMN version bigint NOT NULL DEFAULT 0 CHECK (version >= 0);
ALTER TABLE work_plan_run ADD COLUMN version bigint NOT NULL DEFAULT 0 CHECK (version >= 0);

-- +goose Down
ALTER TABLE work_plan_run DROP COLUMN IF EXISTS version;
ALTER TABLE work_item DROP COLUMN IF EXISTS version;
