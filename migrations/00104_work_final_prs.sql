-- +goose Up
-- The Focus plan, 17/5 (Norbi's decision, 2026-12-12): a plan that changes
-- several projects gets a final pull request in each project's repository
-- (from its plan branch to its default branch); the plan closes once all
-- of them are merged. Behind COLONY_FEATURE_FOCUS; a column only, so the
-- migration runs whether the switch is on or off. final_pr_number/url stay:
-- they are the main project's (the first) final pull request.

-- final_prs: [{project_id, repo_url, base, number, url}], the main project's first.
ALTER TABLE work_plan_run ADD COLUMN final_prs jsonb NOT NULL DEFAULT '[]'::jsonb
    CHECK (jsonb_typeof(final_prs) = 'array' AND jsonb_array_length(final_prs) <= 50);

-- +goose Down
ALTER TABLE work_plan_run DROP COLUMN IF EXISTS final_prs;
