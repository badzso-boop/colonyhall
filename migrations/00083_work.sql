-- +goose Up
-- The Focus plan, part 5 (docs/27-fokusz-agent-hierarchia-terv.md 4.2,
-- 7.1-7.3, 8, F2): work items. A human's "Mehet" names the orchestrator and
-- the workers of a plan; the orchestrator breaks the plan into work items
-- (P-12/3); the server checks the breakdown, schedules the items to the
-- workers and keeps every state change. Behind COLONY_FEATURE_FOCUS; the
-- tables are only added, so the migration runs whether the switch is on or off.

-- The plan states the work module drives (4.1).
ALTER TABLE focus_plan DROP CONSTRAINT focus_plan_state_check;
ALTER TABLE focus_plan ADD CONSTRAINT focus_plan_state_check
    CHECK (state IN ('draft', 'ready', 'breakdown', 'in_progress', 'paused', 'cancelled'));
ALTER TABLE focus_plan DROP CONSTRAINT focus_plan_paused_from_check;
ALTER TABLE focus_plan ADD CONSTRAINT focus_plan_paused_from_check
    CHECK (paused_from IN ('draft', 'ready', 'breakdown', 'in_progress'));

-- The "Mehet" of a plan (4.1, 7.3): who orchestrates, who works, how many
-- items run at once, the plan's run budget, and whether a human approves
-- the breakdown. approved_by is the human who said "Mehet": the plan-scoped
-- grant between the plan's agents stands on that approval (14). One row
-- per plan; the breakdown and budget columns change.
CREATE TABLE work_plan_run (
    plan_id               uuid PRIMARY KEY,
    workspace_id          uuid NOT NULL,
    orchestrator_id       uuid NOT NULL,
    worker_ids            uuid[] NOT NULL CHECK (cardinality(worker_ids) BETWEEN 1 AND 20),
    parallelism           int NOT NULL CHECK (parallelism BETWEEN 1 AND 20),
    budget_runs           int CHECK (budget_runs > 0),
    runs_used             int NOT NULL DEFAULT 0 CHECK (runs_used >= 0),
    budget_warned         boolean NOT NULL DEFAULT false,
    target_environment    text NOT NULL DEFAULT '' CHECK (length(target_environment) <= 100),
    approve_breakdown     boolean NOT NULL,
    breakdown_state       text NOT NULL CHECK (breakdown_state IN ('open', 'proposed', 'approved')),
    breakdown_note        text NOT NULL DEFAULT '' CHECK (length(breakdown_note) <= 4000),
    approved_by           uuid NOT NULL,
    breakdown_proposed_at timestamptz,
    breakdown_approved_by uuid,
    breakdown_approved_at timestamptz,
    created_at            timestamptz NOT NULL,
    updated_at            timestamptz NOT NULL,
    CONSTRAINT work_plan_run_plan_ws_fkey FOREIGN KEY (plan_id, workspace_id) REFERENCES focus_plan (id, workspace_id),
    CONSTRAINT work_plan_run_orchestrator_ws_fkey FOREIGN KEY (orchestrator_id, workspace_id) REFERENCES actor (id, workspace_id),
    CONSTRAINT work_plan_run_approved_by_ws_fkey FOREIGN KEY (approved_by, workspace_id) REFERENCES actor (id, workspace_id),
    CONSTRAINT work_plan_run_breakdown_by_ws_fkey FOREIGN KEY (breakdown_approved_by, workspace_id) REFERENCES actor (id, workspace_id)
);
CREATE INDEX work_plan_run_ws_idx ON work_plan_run (workspace_id);

-- A work item (P-12/3): a piece of a plan smaller than a day with one
-- assignee (7.1). refs are the plan blocks and K/E ids it cites, areas the
-- path patterns it touches (no two items with overlapping areas run at
-- once, across plans), depends_on the items of the same plan it waits for.
-- thread_root_id is the item's own thread: the worker's session runs there.
-- The history of the state columns is in work_item_event.
CREATE TABLE work_item (
    id              uuid PRIMARY KEY,
    workspace_id    uuid NOT NULL,
    plan_id         uuid NOT NULL,
    number          int NOT NULL CHECK (number > 0),
    title           text NOT NULL CHECK (length(title) BETWEEN 1 AND 200),
    description     text NOT NULL CHECK (length(description) <= 8000),
    project_id      uuid,
    assignee_id     uuid,
    state           text NOT NULL CHECK (state IN ('new', 'assigned', 'in_progress', 'blocked', 'review', 'fix',
                                                   'test', 'integration', 'integrated', 'cancelled')),
    size            text NOT NULL CHECK (size IN ('S', 'M')),
    wave            int NOT NULL DEFAULT 1 CHECK (wave > 0),
    skip_test       boolean NOT NULL DEFAULT false,
    test_kind       text NOT NULL DEFAULT '' CHECK (length(test_kind) <= 50),
    environment     text NOT NULL DEFAULT '' CHECK (length(environment) <= 100),
    refs            text[] NOT NULL DEFAULT '{}' CHECK (cardinality(refs) <= 50),
    areas           text[] NOT NULL DEFAULT '{}' CHECK (cardinality(areas) <= 30),
    rule_sections   text[] NOT NULL DEFAULT '{}' CHECK (cardinality(rule_sections) <= 30),
    depends_on      uuid[] NOT NULL DEFAULT '{}' CHECK (cardinality(depends_on) <= 30),
    rules_version   int,
    branch          text NOT NULL DEFAULT '' CHECK (length(branch) <= 200),
    pr_url          text NOT NULL DEFAULT '' CHECK (length(pr_url) <= 500),
    commit_sha      text NOT NULL DEFAULT '' CHECK (commit_sha ~ '^([0-9a-f]{7,64})?$'),
    rounds          int NOT NULL DEFAULT 0 CHECK (rounds >= 0),
    open_questions  int NOT NULL DEFAULT 0 CHECK (open_questions >= 0),
    human_touch     boolean NOT NULL DEFAULT false,
    blocked_reason  text NOT NULL DEFAULT '' CHECK (length(blocked_reason) <= 2000),
    summary         text NOT NULL DEFAULT '' CHECK (length(summary) <= 8000),
    checklist       jsonb NOT NULL DEFAULT '[]',
    findings        jsonb NOT NULL DEFAULT '[]',
    test_run_id     uuid,
    thread_root_id  uuid,
    created_by      uuid NOT NULL,
    created_at      timestamptz NOT NULL,
    updated_at      timestamptz NOT NULL,
    assigned_at     timestamptz,
    started_at      timestamptz,
    CONSTRAINT work_item_id_workspace_key UNIQUE (id, workspace_id),
    CONSTRAINT work_item_plan_number_key UNIQUE (plan_id, number),
    CONSTRAINT work_item_plan_ws_fkey FOREIGN KEY (plan_id, workspace_id) REFERENCES focus_plan (id, workspace_id),
    CONSTRAINT work_item_project_ws_fkey FOREIGN KEY (project_id, workspace_id) REFERENCES project (id, workspace_id),
    CONSTRAINT work_item_assignee_ws_fkey FOREIGN KEY (assignee_id, workspace_id) REFERENCES actor (id, workspace_id),
    CONSTRAINT work_item_thread_ws_fkey FOREIGN KEY (thread_root_id, workspace_id) REFERENCES message (id, workspace_id),
    CONSTRAINT work_item_created_by_ws_fkey FOREIGN KEY (created_by, workspace_id) REFERENCES actor (id, workspace_id)
);
CREATE INDEX work_item_plan_idx ON work_item (workspace_id, plan_id, number);
CREATE INDEX work_item_assignee_idx ON work_item (workspace_id, assignee_id, state);
CREATE INDEX work_item_thread_idx ON work_item (workspace_id, thread_root_id);

-- Every state change of a work item, and every note on it (a review's
-- findings, a block reason, a human's intervention). Append-only.
CREATE TABLE work_item_event (
    id           uuid PRIMARY KEY,
    workspace_id uuid NOT NULL,
    item_id      uuid NOT NULL,
    kind         text NOT NULL CHECK (length(kind) BETWEEN 1 AND 50),
    from_state   text NOT NULL DEFAULT '',
    to_state     text NOT NULL DEFAULT '',
    actor_id     uuid NOT NULL,
    note         text NOT NULL DEFAULT '' CHECK (length(note) <= 8000),
    details      jsonb NOT NULL DEFAULT '{}',
    created_at   timestamptz NOT NULL,
    CONSTRAINT work_item_event_item_ws_fkey FOREIGN KEY (item_id, workspace_id) REFERENCES work_item (id, workspace_id),
    CONSTRAINT work_item_event_actor_ws_fkey FOREIGN KEY (actor_id, workspace_id) REFERENCES actor (id, workspace_id)
);
CREATE INDEX work_item_event_item_idx ON work_item_event (item_id, created_at, id);
CREATE TRIGGER work_item_event_append_only BEFORE UPDATE OR DELETE ON work_item_event
    FOR EACH ROW EXECUTE FUNCTION colony_append_only();

ALTER TABLE work_plan_run ENABLE ROW LEVEL SECURITY;
ALTER TABLE work_plan_run FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON work_plan_run USING (workspace_id = colony_ws() OR colony_system())
    WITH CHECK (workspace_id = colony_ws() OR colony_system());
ALTER TABLE work_item ENABLE ROW LEVEL SECURITY;
ALTER TABLE work_item FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON work_item USING (workspace_id = colony_ws() OR colony_system())
    WITH CHECK (workspace_id = colony_ws() OR colony_system());
ALTER TABLE work_item_event ENABLE ROW LEVEL SECURITY;
ALTER TABLE work_item_event FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON work_item_event USING (workspace_id = colony_ws() OR colony_system())
    WITH CHECK (workspace_id = colony_ws() OR colony_system());

-- +goose Down
DROP TRIGGER IF EXISTS work_item_event_append_only ON work_item_event;
DROP TABLE IF EXISTS work_item_event;
DROP TABLE IF EXISTS work_item;
DROP TABLE IF EXISTS work_plan_run;
ALTER TABLE focus_plan DROP CONSTRAINT focus_plan_paused_from_check;
ALTER TABLE focus_plan ADD CONSTRAINT focus_plan_paused_from_check CHECK (paused_from IN ('draft', 'ready'));
ALTER TABLE focus_plan DROP CONSTRAINT focus_plan_state_check;
ALTER TABLE focus_plan ADD CONSTRAINT focus_plan_state_check CHECK (state IN ('draft', 'ready', 'paused', 'cancelled'));
