-- +goose Up
-- The Focus plan, part 9 (docs/27-fokusz-agent-hierarchia-terv.md 9.2-9.4,
-- F3): integration is code, not an agent. The server opens a pull request
-- from the worker's branch to the plan branch, waits for its checks and
-- merges the reviewed commit; after the last item it opens the final pull
-- request to the default branch, which only a human merges. Behind
-- COLONY_FEATURE_FOCUS; only columns are added.

-- pr_number: the item's pull request to the plan branch (0: none yet; the
-- link is pr_url).
ALTER TABLE work_item ADD COLUMN pr_number int NOT NULL DEFAULT 0 CHECK (pr_number >= 0);

-- The plan's final pull request to the default branch (0 / '': none yet).
ALTER TABLE work_plan_run ADD COLUMN final_pr_number int NOT NULL DEFAULT 0 CHECK (final_pr_number >= 0);
ALTER TABLE work_plan_run ADD COLUMN final_pr_url text NOT NULL DEFAULT '' CHECK (length(final_pr_url) <= 500);

-- The integration loop looks for the items waiting for it, in every workspace.
CREATE INDEX work_item_state_idx ON work_item (state, updated_at) WHERE state = 'integration';

-- +goose Down
DROP INDEX IF EXISTS work_item_state_idx;
ALTER TABLE work_plan_run DROP COLUMN IF EXISTS final_pr_url;
ALTER TABLE work_plan_run DROP COLUMN IF EXISTS final_pr_number;
ALTER TABLE work_item DROP COLUMN IF EXISTS pr_number;
