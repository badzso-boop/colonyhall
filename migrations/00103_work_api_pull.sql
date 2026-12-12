-- +goose Up
-- The Focus plan, part 12c (docs/27-fokusz-agent-hierarchia-terv.md 10.2,
-- 17/8): the API panel edits the project's Bruno collection. The server
-- commits the edit on its own branch from the plan branch and opens a pull
-- request to the plan branch, which the integration loop merges after green
-- checks (Norbi's decision, 2026-12-12). One such pull request per plan at
-- a time. Behind COLONY_FEATURE_FOCUS; columns only, so the migration runs
-- whether the switch is on or off.

-- api_branch: the server's branch of the open edit (colony-api/pNN-<slug>-<n>);
-- api_pr_number/url: its pull request to the plan branch (0: none open);
-- api_pr_reported: the head whose failed checks were already reported.
ALTER TABLE work_plan_run ADD COLUMN api_branch text NOT NULL DEFAULT '' CHECK (length(api_branch) <= 200);
ALTER TABLE work_plan_run ADD COLUMN api_pr_number integer NOT NULL DEFAULT 0 CHECK (api_pr_number >= 0);
ALTER TABLE work_plan_run ADD COLUMN api_pr_url text NOT NULL DEFAULT '' CHECK (length(api_pr_url) <= 500);
ALTER TABLE work_plan_run ADD COLUMN api_pr_reported text NOT NULL DEFAULT '' CHECK (length(api_pr_reported) <= 64);
CREATE INDEX work_plan_run_api_pr_idx ON work_plan_run (updated_at) WHERE api_pr_number > 0;

-- +goose Down
DROP INDEX IF EXISTS work_plan_run_api_pr_idx;
ALTER TABLE work_plan_run DROP COLUMN IF EXISTS api_pr_reported;
ALTER TABLE work_plan_run DROP COLUMN IF EXISTS api_pr_url;
ALTER TABLE work_plan_run DROP COLUMN IF EXISTS api_pr_number;
ALTER TABLE work_plan_run DROP COLUMN IF EXISTS api_branch;
