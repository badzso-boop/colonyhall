-- +goose Up
-- The Focus plan, part 12b (docs/27-fokusz-agent-hierarchia-terv.md 10.4,
-- 4.1, F4): a human's acceptance of a plan. The human goes through the E
-- points and accepts the plan or sends it back; an accepted plan closes once
-- its final pull request is merged. Behind COLONY_FEATURE_FOCUS; a column
-- pair and a table are added, so the migration runs whether the switch is
-- on or off.

-- accepted_at/accepted_by: the plan's acceptance; the plan closes once the
-- final pull request is merged (or at once when there is none to watch),
-- at closed_at. An accepted run without closed_at is watched by the
-- server's loop.
ALTER TABLE work_plan_run ADD COLUMN accepted_at timestamptz;
ALTER TABLE work_plan_run ADD COLUMN accepted_by uuid;
ALTER TABLE work_plan_run ADD COLUMN closed_at timestamptz;
ALTER TABLE work_plan_run ADD CONSTRAINT work_plan_run_accepted_by_ws_fkey
    FOREIGN KEY (accepted_by, workspace_id) REFERENCES actor (id, workspace_id);
ALTER TABLE work_plan_run ADD CONSTRAINT work_plan_run_accepted_check
    CHECK ((accepted_at IS NULL) = (accepted_by IS NULL) AND (closed_at IS NULL OR accepted_at IS NOT NULL));
CREATE INDEX work_plan_run_accepted_idx ON work_plan_run (accepted_at) WHERE accepted_at IS NOT NULL AND closed_at IS NULL;

-- One acceptance decision (10.4): accepted, or sent back with the E points
-- that failed. points: per E point whether it works and the human's note.
-- Append-only: a second acceptance after a send-back is a new row.
CREATE TABLE work_acceptance (
    id           uuid PRIMARY KEY,
    workspace_id uuid NOT NULL,
    plan_id      uuid NOT NULL,
    decided_by   uuid NOT NULL,
    accept       boolean NOT NULL,
    note         text NOT NULL DEFAULT '' CHECK (length(note) <= 4000),
    points       jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(points) = 'array'),
    created_at   timestamptz NOT NULL,
    CONSTRAINT work_acceptance_plan_ws_fkey FOREIGN KEY (plan_id, workspace_id) REFERENCES focus_plan (id, workspace_id),
    CONSTRAINT work_acceptance_actor_ws_fkey FOREIGN KEY (decided_by, workspace_id) REFERENCES actor (id, workspace_id)
);
CREATE INDEX work_acceptance_plan_idx ON work_acceptance (workspace_id, plan_id, created_at, id);
CREATE TRIGGER work_acceptance_append_only BEFORE UPDATE OR DELETE ON work_acceptance
    FOR EACH ROW EXECUTE FUNCTION colony_append_only();
ALTER TABLE work_acceptance ENABLE ROW LEVEL SECURITY;
ALTER TABLE work_acceptance FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON work_acceptance USING (workspace_id = colony_ws() OR colony_system())
    WITH CHECK (workspace_id = colony_ws() OR colony_system());

-- +goose Down
DROP TABLE IF EXISTS work_acceptance;
DROP INDEX IF EXISTS work_plan_run_accepted_idx;
ALTER TABLE work_plan_run DROP CONSTRAINT IF EXISTS work_plan_run_accepted_check;
ALTER TABLE work_plan_run DROP CONSTRAINT IF EXISTS work_plan_run_accepted_by_ws_fkey;
ALTER TABLE work_plan_run DROP COLUMN IF EXISTS closed_at;
ALTER TABLE work_plan_run DROP COLUMN IF EXISTS accepted_by;
ALTER TABLE work_plan_run DROP COLUMN IF EXISTS accepted_at;
