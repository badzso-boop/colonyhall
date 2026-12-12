-- +goose Up
-- The Focus plan, part 12a (docs/27-fokusz-agent-hierarchia-terv.md 10.1,
-- 4.1, F4): the tester role and the plan's way to acceptance. The "Mehet"
-- may name the plan's testers; an item that passed review and has a test
-- step goes to one of them, and the tester's report is kept. Once every
-- item is integrated, the plan branch gets an integration test and the plan
-- waits for a human's acceptance. Behind COLONY_FEATURE_FOCUS; columns and
-- a table are added and the state checks widened, so the migration runs
-- whether the switch is on or off.

-- The plan states after "Folyamatban" (4.1): the tester tests the plan
-- branch (integration_test), the human accepts it (acceptance), and the plan
-- is done (closed). A closed plan cannot be paused.
ALTER TABLE focus_plan DROP CONSTRAINT focus_plan_state_check;
ALTER TABLE focus_plan ADD CONSTRAINT focus_plan_state_check
    CHECK (state IN ('draft', 'ready', 'breakdown', 'in_progress', 'integration_test', 'acceptance', 'closed',
                     'paused', 'cancelled'));
ALTER TABLE focus_plan DROP CONSTRAINT focus_plan_paused_from_check;
ALTER TABLE focus_plan ADD CONSTRAINT focus_plan_paused_from_check
    CHECK (paused_from IN ('draft', 'ready', 'breakdown', 'in_progress', 'integration_test', 'acceptance'));

-- The plan's tester agents (none: a human tests, as before part 12).
ALTER TABLE work_plan_run ADD COLUMN tester_ids uuid[] NOT NULL DEFAULT '{}'
    CHECK (cardinality(tester_ids) <= 20);

-- tester_id: the tester the item went to (a re-test goes to the same one).
ALTER TABLE work_item ADD COLUMN tester_id uuid;
ALTER TABLE work_item ADD CONSTRAINT work_item_tester_ws_fkey
    FOREIGN KEY (tester_id, workspace_id) REFERENCES actor (id, workspace_id);

-- A tester's report (10.1): of one item (work_item_id) or of the whole plan
-- branch (work_item_id NULL, the integration test). steps: what was tried,
-- per E point, with the expected and actual result; file_ids: screenshots,
-- logs, request/response dumps uploaded before. Append-only: a re-test is a
-- new report.
CREATE TABLE work_test_report (
    id           uuid PRIMARY KEY,
    workspace_id uuid NOT NULL,
    plan_id      uuid NOT NULL,
    work_item_id uuid,
    tester_id    uuid NOT NULL,
    pass         boolean NOT NULL,
    commit_sha   text NOT NULL DEFAULT '' CHECK (commit_sha ~ '^([0-9a-f]{7,64})?$'),
    environment  text NOT NULL DEFAULT '' CHECK (length(environment) <= 100),
    note         text NOT NULL DEFAULT '' CHECK (length(note) <= 4000),
    steps        jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(steps) = 'array'),
    file_ids     uuid[] NOT NULL DEFAULT '{}' CHECK (cardinality(file_ids) <= 50),
    created_at   timestamptz NOT NULL,
    CONSTRAINT work_test_report_plan_ws_fkey FOREIGN KEY (plan_id, workspace_id) REFERENCES focus_plan (id, workspace_id),
    CONSTRAINT work_test_report_item_ws_fkey FOREIGN KEY (work_item_id, workspace_id) REFERENCES work_item (id, workspace_id),
    CONSTRAINT work_test_report_tester_ws_fkey FOREIGN KEY (tester_id, workspace_id) REFERENCES actor (id, workspace_id)
);
CREATE INDEX work_test_report_plan_idx ON work_test_report (workspace_id, plan_id, created_at, id);
CREATE INDEX work_test_report_item_idx ON work_test_report (work_item_id, created_at, id);
CREATE TRIGGER work_test_report_append_only BEFORE UPDATE OR DELETE ON work_test_report
    FOR EACH ROW EXECUTE FUNCTION colony_append_only();

ALTER TABLE work_test_report ENABLE ROW LEVEL SECURITY;
ALTER TABLE work_test_report FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON work_test_report USING (workspace_id = colony_ws() OR colony_system())
    WITH CHECK (workspace_id = colony_ws() OR colony_system());

-- +goose Down
DROP TABLE IF EXISTS work_test_report;
ALTER TABLE work_item DROP CONSTRAINT IF EXISTS work_item_tester_ws_fkey;
ALTER TABLE work_item DROP COLUMN IF EXISTS tester_id;
ALTER TABLE work_plan_run DROP COLUMN IF EXISTS tester_ids;
ALTER TABLE focus_plan DROP CONSTRAINT focus_plan_paused_from_check;
ALTER TABLE focus_plan ADD CONSTRAINT focus_plan_paused_from_check
    CHECK (paused_from IN ('draft', 'ready', 'breakdown', 'in_progress'));
ALTER TABLE focus_plan DROP CONSTRAINT focus_plan_state_check;
ALTER TABLE focus_plan ADD CONSTRAINT focus_plan_state_check
    CHECK (state IN ('draft', 'ready', 'breakdown', 'in_progress', 'paused', 'cancelled'));
