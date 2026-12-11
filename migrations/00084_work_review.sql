-- +goose Up
-- The Focus plan, part 8 (docs/27-fokusz-agent-hierarchia-terv.md 9.1, 4.2,
-- F3): the code reviewer role. The "Mehet" may name the plan's reviewers;
-- a submitted work item goes to one of them, and the review is bound to the
-- commit it looked at. Behind COLONY_FEATURE_FOCUS; only columns are added,
-- so the migration runs whether the switch is on or off.

-- The plan's reviewer agents (none: a human reviews, as in F2).
ALTER TABLE work_plan_run ADD COLUMN reviewer_ids uuid[] NOT NULL DEFAULT '{}'
    CHECK (cardinality(reviewer_ids) <= 20);

-- reviewer_id: the reviewer the item went to (a re-review goes to the same
-- one). review_commit: the commit of the item's last review; the pass is
-- bound to it (integration takes only that commit, 9.2), and a re-review
-- looks at the diff from it to the new commit (9.1).
ALTER TABLE work_item ADD COLUMN reviewer_id uuid;
ALTER TABLE work_item ADD COLUMN review_commit text NOT NULL DEFAULT ''
    CHECK (review_commit ~ '^([0-9a-f]{7,64})?$');
ALTER TABLE work_item ADD CONSTRAINT work_item_reviewer_ws_fkey
    FOREIGN KEY (reviewer_id, workspace_id) REFERENCES actor (id, workspace_id);

-- +goose Down
ALTER TABLE work_item DROP CONSTRAINT IF EXISTS work_item_reviewer_ws_fkey;
ALTER TABLE work_item DROP COLUMN IF EXISTS review_commit;
ALTER TABLE work_item DROP COLUMN IF EXISTS reviewer_id;
ALTER TABLE work_plan_run DROP COLUMN IF EXISTS reviewer_ids;
