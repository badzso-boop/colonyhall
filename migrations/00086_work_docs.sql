-- +goose Up
-- The Focus plan, part 17 (docs/27-fokusz-agent-hierarchia-terv.md 9.5,
-- F3): the documenter. The "Mehet" may name the plan's documenter; the
-- orchestrator adds documentation items (kind 'docs') that depend on the
-- code items they document; a worker's submit carries a documentation
-- impact line. Behind COLONY_FEATURE_FOCUS; only columns are added.

ALTER TABLE work_plan_run ADD COLUMN documenter_id uuid;
ALTER TABLE work_plan_run ADD CONSTRAINT work_plan_run_documenter_ws_fkey
    FOREIGN KEY (documenter_id, workspace_id) REFERENCES actor (id, workspace_id);

ALTER TABLE work_item ADD COLUMN kind text NOT NULL DEFAULT 'code' CHECK (kind IN ('code', 'docs'));
ALTER TABLE work_item ADD COLUMN doc_impact text NOT NULL DEFAULT '' CHECK (length(doc_impact) <= 2000);

-- +goose Down
ALTER TABLE work_item DROP COLUMN IF EXISTS doc_impact;
ALTER TABLE work_item DROP COLUMN IF EXISTS kind;
ALTER TABLE work_plan_run DROP CONSTRAINT IF EXISTS work_plan_run_documenter_ws_fkey;
ALTER TABLE work_plan_run DROP COLUMN IF EXISTS documenter_id;
